package cfg

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// ParseJSON parses a JSON object into flat string values. Nested objects are
// flattened with dots, numbers keep their literal text, booleans become
// "true" or "false", arrays of scalars are comma-joined, empty arrays become
// the empty string, and null values are omitted. It returns an error when the
// root is not an object, when flattened keys collide, when an array holds
// objects or nested arrays, or when the input is not a single valid JSON
// object.
func ParseJSON(data []byte) (map[string]string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("cfg: json: %w", err)
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != '{' {
		return nil, fmt.Errorf("cfg: json: root value must be an object")
	}
	out := make(map[string]string)
	if err := parseJSONObject(dec, out, ""); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("cfg: json: unexpected trailing content")
		}
		return nil, fmt.Errorf("cfg: json: %w", err)
	}
	return out, nil
}

// LoadJSONFile reads the file at path and parses it with ParseJSON.
func LoadJSONFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cfg: read %s: %w", path, err)
	}
	return ParseJSON(data)
}

func parseJSONObject(dec *json.Decoder, out map[string]string, prefix string) error {
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("cfg: json: %w", err)
		}
		name, ok := tok.(string)
		if !ok {
			return fmt.Errorf("cfg: json: expected object key")
		}
		key := name
		if prefix != "" {
			key = prefix + "." + name
		}
		value, err := dec.Token()
		if err != nil {
			return fmt.Errorf("cfg: json: %w", err)
		}
		switch v := value.(type) {
		case json.Delim:
			switch v {
			case '{':
				if err := parseJSONObject(dec, out, key); err != nil {
					return err
				}
			case '[':
				if err := parseJSONArray(dec, out, key); err != nil {
					return err
				}
			default:
				return fmt.Errorf("cfg: json: key %q: unexpected %q", key, v)
			}
		case string:
			if err := insertJSONLeaf(out, key, v); err != nil {
				return err
			}
		case bool:
			if err := insertJSONLeaf(out, key, strconv.FormatBool(v)); err != nil {
				return err
			}
		case json.Number:
			if err := insertJSONLeaf(out, key, v.String()); err != nil {
				return err
			}
		case nil:
		}
	}
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("cfg: json: %w", err)
	}
	return nil
}

func parseJSONArray(dec *json.Decoder, out map[string]string, key string) error {
	parts := make([]string, 0)
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("cfg: json: %w", err)
		}
		switch v := tok.(type) {
		case json.Delim:
			return fmt.Errorf("cfg: json: key %q: arrays must contain only scalars", key)
		case string:
			parts = append(parts, v)
		case bool:
			parts = append(parts, strconv.FormatBool(v))
		case json.Number:
			parts = append(parts, v.String())
		case nil:
			parts = append(parts, "")
		}
	}
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("cfg: json: %w", err)
	}
	return insertLeaf(out, key, strings.Join(parts, ","), "json")
}

func insertJSONLeaf(out map[string]string, key, value string) error {
	return insertLeaf(out, key, value, "json")
}
