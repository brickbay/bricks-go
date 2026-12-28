// Package config provides layered, flat string configuration for Go apps.
//
// It merges named sources of flat key/value pairs with deterministic
// precedence, records which layer supplied each key, and exposes typed
// accessors with explicit errors. It deliberately does not read the process
// environment or files on its own: pass maps produced by Env, ParseJSON,
// ParseEnvFile, or a CLI's set-flag view into New so precedence stays in one
// place.
package cfg

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrMissing is wrapped by typed accessors when a key is absent from every
// layer.
var ErrMissing = errors.New("missing key")

// Layer is one named source of flat string values. Layers are passed to New
// from lowest to highest precedence.
type Layer struct {
	Name   string
	Values map[string]string
}

// Value is a resolved configuration value and the name of the layer that
// supplied it.
type Value struct {
	Value  string
	Source string
}

// Config is an immutable, merged view of configuration layers. It is safe for
// concurrent reads after construction.
type Config struct {
	values map[string]Value
}

// Defaults returns a layer named "defaults".
func Defaults(values map[string]string) Layer { return Named("defaults", values) }

// File returns a layer named "file".
func File(values map[string]string) Layer { return Named("file", values) }

// Flags returns a layer named "flags".
func Flags(values map[string]string) Layer { return Named("flags", values) }

// Named returns a layer with the given name and values.
func Named(name string, values map[string]string) Layer {
	return Layer{Name: name, Values: values}
}

// New merges layers in order from lowest to highest precedence and returns an
// immutable cfg. A key present in a higher layer wins even when its value
// is empty. New panics when a layer has an empty name, because layer names are
// app wiring rather than user input.
func New(layers ...Layer) *Config {
	resolved := make(map[string]Value)
	for _, layer := range layers {
		if layer.Name == "" {
			panic("cfg: layer name must not be empty")
		}
		for key, value := range layer.Values {
			resolved[key] = Value{Value: value, Source: layer.Name}
		}
	}
	return &Config{values: resolved}
}

// Merge merges raw maps with later maps taking precedence. Presence in a later
// map wins even for empty values, and the result is always a fresh non-nil
// map that does not alias any input.
func Merge(layers ...map[string]string) map[string]string {
	out := make(map[string]string)
	for _, layer := range layers {
		for key, value := range layer {
			out[key] = value
		}
	}
	return out
}

// Key joins a command path and a key name with single dots. It does not mutate
// path.
func Key(path []string, name string) string {
	parts := make([]string, 0, len(path)+1)
	parts = append(parts, path...)
	parts = append(parts, name)
	return strings.Join(parts, ".")
}

// Scope returns a copy of values with every key prefixed by path using Key. It
// does not mutate values, and an empty input yields a non-nil empty map. Use
// it to turn a subcommand's unqualified set-flag view into scoped config keys.
func Scope(path []string, values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[Key(path, key)] = value
	}
	return out
}

// Lookup reports the winning value for key and the layer that supplied it.
// It reports false when no layer contains key, including when the winning
// value is empty.
func (c *Config) Lookup(key string) (Value, bool) {
	v, ok := c.values[key]
	return v, ok
}

// String returns the raw value for key.
func (c *Config) String(key string) (string, error) {
	v, ok := c.Lookup(key)
	if !ok {
		return "", missingError(key)
	}
	return v.Value, nil
}

// Int returns key parsed as a base-10 signed integer that fits a Go int.
func (c *Config) Int(key string) (int, error) {
	raw, err := c.String(key)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("cfg: key %q: invalid int %q", key, raw)
	}
	return n, nil
}

// Bool returns key parsed as a boolean. It accepts the values accepted by
// strconv.ParseBool.
func (c *Config) Bool(key string) (bool, error) {
	raw, err := c.String(key)
	if err != nil {
		return false, err
	}
	b, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("cfg: key %q: invalid bool %q", key, raw)
	}
	return b, nil
}

// Duration returns key parsed as a duration. It accepts the values accepted by
// time.ParseDuration.
func (c *Config) Duration(key string) (time.Duration, error) {
	raw, err := c.String(key)
	if err != nil {
		return 0, err
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("cfg: key %q: invalid duration %q", key, raw)
	}
	return d, nil
}

// List returns key split on commas without trimming items. An empty value
// yields an empty list.
func (c *Config) List(key string) ([]string, error) {
	raw, err := c.String(key)
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return []string{}, nil
	}
	return strings.Split(raw, ","), nil
}

// Keys returns every key present in any layer, including overridden keys,
// sorted in ascending UTF-8 byte order.
func (c *Config) Keys() []string {
	keys := make([]string, 0, len(c.values))
	for key := range c.values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Map returns a fresh copy of the merged values.
func (c *Config) Map() map[string]string {
	out := make(map[string]string, len(c.values))
	for key, v := range c.values {
		out[key] = v.Value
	}
	return out
}

func missingError(key string) error {
	return fmt.Errorf("cfg: %w %q", ErrMissing, key)
}
