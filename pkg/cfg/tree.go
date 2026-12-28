package cfg

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Tree flattens a nested tree of Go values into a named Layer of flat dotted
// keys. Nested maps become dotted keys walked in sorted order, scalars become
// strings, arrays of scalars are comma-joined, and nil values are omitted. It
// fails with an error when name is empty, when a value type is unsupported,
// or when a flattened key collides with another key or an object path.
func Tree(name string, values map[string]any) (Layer, error) {
	if name == "" {
		return Layer{}, fmt.Errorf("cfg: layer name must not be empty")
	}
	out := make(map[string]string)
	if err := flattenMap(out, values, "", "tree"); err != nil {
		return Layer{}, err
	}
	return Layer{Name: name, Values: out}, nil
}

func flattenMap(out map[string]string, values map[string]any, prefix, src string) error {
	if values == nil {
		return nil
	}
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		full := key
		if prefix != "" {
			full = prefix + "." + key
		}
		if err := flattenValue(out, full, values[key], src); err != nil {
			return err
		}
	}
	return nil
}

func flattenValue(out map[string]string, key string, value any, src string) error {
	if value == nil {
		return nil
	}
	switch x := value.(type) {
	case map[string]any:
		return flattenMap(out, x, key, src)
	case map[string]string:
		m := make(map[string]any, len(x))
		for k, v := range x {
			m[k] = v
		}
		return flattenMap(out, m, key, src)
	case []any:
		return flattenArray(out, key, x, src)
	default:
		if rv := reflect.ValueOf(value); rv.Kind() == reflect.Slice {
			return flattenArrayValue(out, key, rv, src)
		}
		return flattenScalar(out, key, value, src)
	}
}

func flattenArray(out map[string]string, key string, items []any, src string) error {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if item == nil {
			parts = append(parts, "")
			continue
		}
		if rv := reflect.ValueOf(item); rv.Kind() == reflect.Map || rv.Kind() == reflect.Slice {
			return fmt.Errorf("cfg: %s: key %q: %s must contain only scalars", src, key, scalarCollectionNoun(src))
		}
		text, _, err := scalarString(item)
		if err != nil {
			return fmt.Errorf("cfg: %s: key %q: unsupported value type %T", src, key, item)
		}
		parts = append(parts, text)
	}
	return insertLeaf(out, key, strings.Join(parts, ","), src)
}

func flattenArrayValue(out map[string]string, key string, rv reflect.Value, src string) error {
	parts := make([]string, 0, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		item := rv.Index(i)
		if item.Kind() == reflect.Pointer || item.Kind() == reflect.Map || item.Kind() == reflect.Slice ||
			item.Kind() == reflect.Struct {
			return fmt.Errorf("cfg: %s: key %q: %s must contain only scalars", src, key, scalarCollectionNoun(src))
		}
		text, _, err := scalarString(item.Interface())
		if err != nil {
			return fmt.Errorf("cfg: %s: key %q: unsupported value type %T", src, key, item.Interface())
		}
		parts = append(parts, text)
	}
	return insertLeaf(out, key, strings.Join(parts, ","), src)
}

func flattenScalar(out map[string]string, key string, value any, src string) error {
	text, ok, err := scalarString(value)
	if err != nil || !ok {
		return fmt.Errorf("cfg: %s: key %q: unsupported value type %T", src, key, value)
	}
	return insertLeaf(out, key, text, src)
}

// scalarString converts a scalar tree value to its string form. It reports
// false for values it does not support.
func scalarString(value any) (string, bool, error) {
	switch x := value.(type) {
	case string:
		return x, true, nil
	case bool:
		return fmt.Sprintf("%t", x), true, nil
	case time.Time:
		return x.Format(time.RFC3339Nano), true, nil
	case time.Duration:
		return x.String(), true, nil
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fmt.Sprintf("%d", rv.Int()), true, nil
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return fmt.Sprintf("%d", rv.Uint()), true, nil
	case reflect.Float32:
		return strconvFormatFloat(rv.Float(), 32), true, nil
	case reflect.Float64:
		return strconvFormatFloat(rv.Float(), 64), true, nil
	default:
		return "", false, nil
	}
}

func insertLeaf(out map[string]string, key, value, src string) error {
	conflict := ""
	for existing := range out {
		switch {
		case existing == key:
			if conflict == "" || existing < conflict {
				conflict = existing
			}
		case strings.HasPrefix(key, existing+"."):
			if conflict == "" || existing < conflict {
				conflict = existing
			}
		case strings.HasPrefix(existing, key+"."):
			if conflict == "" || key < conflict {
				conflict = key
			}
		}
	}
	if conflict != "" {
		return fmt.Errorf("cfg: %s: key %q is defined more than once", src, conflict)
	}
	out[key] = value
	return nil
}

func strconvFormatFloat(f float64, bits int) string {
	return strconv.FormatFloat(f, 'g', -1, bits)
}

func scalarCollectionNoun(src string) string {
	if src == "yaml" {
		return "sequences"
	}
	return "arrays"
}
