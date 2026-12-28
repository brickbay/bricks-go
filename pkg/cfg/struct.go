package cfg

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Bind populates target, a pointer to a struct, from the configuration.
//
// Every exported field is read from the key named by its `cfg` tag, or from
// the lowercased field name when the tag is omitted. A field tagged `cfg:"-"`
// is skipped. Struct fields and pointers to structs are bound recursively and
// use their name as a dotted key prefix, so a Server field tagged
// `cfg:"server"` reads server.host, server.port, and so on.
//
// Leaf field kinds are string, bool, int, time.Duration, and []string,
// including named types with those underlying kinds. When a key is absent
// from every layer, the field's `default` tag is applied; a field with
// neither a value nor a default fails with an error wrapping ErrMissing.
//
// A struct that implements Validate() error is validated after its own fields
// bind, nested structs first, and the error is returned unchanged. Unsupported
// field kinds panic, because field kinds are app wiring rather than user
// input.
func (c *Config) Bind(target any) error {
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		panic("cfg: bind target must be a non-nil pointer to a struct")
	}
	if err := c.bindStruct(v.Elem(), ""); err != nil {
		return err
	}
	if validator, ok := target.(Validator); ok {
		return validator.Validate()
	}
	return nil
}

// Validator is implemented by bind targets that check the bound values.
type Validator interface {
	Validate() error
}

func (c *Config) bindStruct(s reflect.Value, prefix string) error {
	t := s.Type()
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}
		tag := field.Tag.Get("cfg")
		if tag == "-" {
			continue
		}
		name := tag
		if name == "" {
			name = strings.ToLower(field.Name)
		}
		key := name
		if prefix != "" {
			key = prefix + "." + name
		}
		fv := s.Field(i)
		if isNestedStruct(fv) {
			if fv.Kind() == reflect.Pointer {
				if fv.IsNil() {
					fv.Set(reflect.New(fv.Type().Elem()))
				}
				fv = fv.Elem()
			}
			if err := c.bindStruct(fv, key); err != nil {
				return err
			}
			if validator, ok := fv.Addr().Interface().(Validator); ok {
				if err := validator.Validate(); err != nil {
					return err
				}
			}
			continue
		}
		if err := c.bindField(key, field.Tag.Get("default"), fv, field.Name); err != nil {
			return err
		}
	}
	return nil
}

func isNestedStruct(fv reflect.Value) bool {
	t := fv.Type()
	if t == timeType {
		return false
	}
	if t.Kind() == reflect.Struct {
		return true
	}
	return t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.Struct && t.Elem() != timeType
}

func (c *Config) bindField(key, def string, fv reflect.Value, name string) error {
	checkFieldKind(name, fv)

	value, ok := c.Lookup(key)
	if !ok && def != "" {
		value, ok = Value{Value: def, Source: "default"}, true
	}
	if !ok {
		return missingError(key)
	}
	raw := value.Value

	if fv.Kind() == reflect.String {
		fv.SetString(raw)
		return nil
	}
	if fv.Kind() == reflect.Slice {
		items := []string{}
		if raw != "" {
			items = strings.Split(raw, ",")
		}
		fv.Set(reflect.ValueOf(items))
		return nil
	}
	if fv.Type() == durationType {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return fmt.Errorf("cfg: key %q: invalid duration %q", key, raw)
		}
		fv.SetInt(int64(d))
		return nil
	}

	switch fv.Kind() {
	case reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("cfg: key %q: invalid bool %q", key, raw)
		}
		fv.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(raw, 10, fv.Type().Bits())
		if err != nil {
			return fmt.Errorf("cfg: key %q: invalid int %q", key, raw)
		}
		fv.SetInt(n)
	default:
		return unsupportedFieldError(name, fv)
	}
	return nil
}

var (
	durationType = reflect.TypeOf(time.Duration(0))
	timeType     = reflect.TypeOf(time.Time{})
)

// checkFieldKind rejects unsupported field kinds before any value is read, so
// a wiring problem is reported even when the key is missing.
func checkFieldKind(name string, fv reflect.Value) {
	switch fv.Kind() {
	case reflect.String, reflect.Bool, reflect.Slice,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if fv.Kind() == reflect.Slice && fv.Type().Elem().Kind() != reflect.String {
			panic(fmt.Sprintf("cfg: unsupported field kind for %s: %s", name, fv.Type()))
		}
	default:
		panic(fmt.Sprintf("cfg: unsupported field kind for %s: %s", name, fv.Type()))
	}
}

func unsupportedFieldError(name string, fv reflect.Value) error {
	panic(fmt.Sprintf("cfg: unsupported field kind for %s: %s", name, fv.Type()))
}
