package log

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Field is one key and value attached to a record. Values are normalized when
// the record is encoded, so a Field is a plain carrier and is safe to reuse
// across loggers and goroutines.
//
// Use the constructors, or Any for a value whose kind is decided at runtime.
// A key equal to another key or to a record key is not special: the field is
// rendered again in call order. An empty key omits the field from the line.
type Field struct {
	Key   string
	Value any
}

// String returns a field carrying text.
func String(key, value string) Field { return Field{Key: key, Value: value} }

// Int returns a field carrying a whole number.
func Int(key string, value int) Field { return Field{Key: key, Value: value} }

// Bool returns a field carrying a truth value.
func Bool(key string, value bool) Field { return Field{Key: key, Value: value} }

// Float64 returns a field carrying a fractional number.
func Float64(key string, value float64) Field { return Field{Key: key, Value: value} }

// Duration returns a field carrying a span of time, rendered as decimal
// seconds such as "1.5s".
func Duration(key string, value time.Duration) Field { return Field{Key: key, Value: value} }

// Time returns a field carrying an instant, rendered in UTC.
func Time(key string, value time.Time) Field { return Field{Key: key, Value: value} }

// Err returns a field under the key "error" carrying err. A nil err is
// rendered as null.
func Err(err error) Field { return Field{Key: "error", Value: err} }

// Any returns a field carrying value with its runtime kind.
func Any(key string, value any) Field { return Field{Key: key, Value: value} }

// valueKind is the closed set of forms a field value can take.
type valueKind int

const (
	kindNull valueKind = iota
	kindStr
	kindBool
	kindInt
	kindDec
	kindSpan
	kindInstant
	kindFault
	kindNested
)

// normalizedValue is the contract's Field: one kind plus the text and JSON
// forms the encoders use.
type normalizedValue struct {
	kind valueKind
	text string
	json string
}

// timeLayout renders an instant in UTC with exactly three fractional digits.
const timeLayout = "2006-01-02T15:04:05.000Z07:00"

func normalize(value any) normalizedValue {
	switch v := value.(type) {
	case nil:
		return normalizedValue{kind: kindNull, text: "null", json: "null"}
	case string:
		return normalizedValue{kind: kindStr, text: v, json: quoteJSON(v)}
	case []byte:
		s := string(v)
		return normalizedValue{kind: kindStr, text: s, json: quoteJSON(s)}
	case bool:
		return normalizedValue{kind: kindBool, text: strconv.FormatBool(v), json: strconv.FormatBool(v)}
	case int:
		return intField(strconv.FormatInt(int64(v), 10))
	case int8:
		return intField(strconv.FormatInt(int64(v), 10))
	case int16:
		return intField(strconv.FormatInt(int64(v), 10))
	case int32:
		return intField(strconv.FormatInt(int64(v), 10))
	case int64:
		return intField(strconv.FormatInt(v, 10))
	case uint:
		return intField(strconv.FormatUint(uint64(v), 10))
	case uint8:
		return intField(strconv.FormatUint(uint64(v), 10))
	case uint16:
		return intField(strconv.FormatUint(uint64(v), 10))
	case uint32:
		return intField(strconv.FormatUint(uint64(v), 10))
	case uint64:
		return intField(strconv.FormatUint(v, 10))
	case uintptr:
		return intField(strconv.FormatUint(uint64(v), 10))
	case float32:
		return decimalField(float64(v), 32)
	case float64:
		return decimalField(v, 64)
	case time.Duration:
		s := formatSpan(v)
		return normalizedValue{kind: kindSpan, text: s, json: quoteJSON(s)}
	case time.Time:
		s := v.UTC().Format(timeLayout)
		return normalizedValue{kind: kindInstant, text: s, json: quoteJSON(s)}
	case error:
		return normalizedValue{kind: kindFault, text: v.Error(), json: quoteJSON(v.Error())}
	default:
		text := fmt.Sprint(v)
		return normalizedValue{kind: kindNested, text: text, json: nestedJSON(v, text)}
	}
}

func intField(text string) normalizedValue {
	return normalizedValue{kind: kindInt, text: text, json: text}
}

func decimalField(f float64, bits int) normalizedValue {
	text := strconv.FormatFloat(f, 'g', -1, bits)
	if math.IsNaN(f) || math.IsInf(f, 0) {
		// JSON has no non-finite numbers, so the value degrades to null.
		return normalizedValue{kind: kindDec, text: text, json: "null"}
	}
	return normalizedValue{kind: kindDec, text: text, json: text}
}

func nestedJSON(value any, text string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return quoteJSON(text)
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// formatSpan renders a duration as an exact decimal count of seconds. Nanosecond
// resolution keeps the text free of exponents and of rounding.
func formatSpan(d time.Duration) string {
	const nanosPerSecond = uint64(time.Second)
	negative := d < 0
	nanos := uint64(d)
	if negative {
		nanos = ^nanos + 1
	}
	whole := nanos / nanosPerSecond
	frac := nanos % nanosPerSecond
	if frac == 0 {
		if negative {
			return fmt.Sprintf("-%ds", whole)
		}
		return fmt.Sprintf("%ds", whole)
	}
	tail := strings.TrimRight(fmt.Sprintf("%09d", frac), "0")
	if negative {
		return fmt.Sprintf("-%d.%ss", whole, tail)
	}
	return fmt.Sprintf("%d.%ss", whole, tail)
}

// quoteJSON returns value as a JSON string. It escapes the double quote, the
// reverse solidus, and every control character below 0x20, and replaces an
// ill-formed Unicode byte with the replacement character.
func quoteJSON(value string) string {
	var b strings.Builder
	b.Grow(len(value) + 2)
	b.WriteByte('"')
	for i := 0; i < len(value); {
		c := value[i]
		if c < utf8.RuneSelf {
			switch c {
			case '"':
				b.WriteString(`\"`)
			case '\\':
				b.WriteString(`\\`)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				if c < 0x20 {
					b.WriteString(`\u`)
					b.WriteString(hex4(c))
				} else {
					b.WriteByte(c)
				}
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(value[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteString("\ufffd")
			i++
			continue
		}
		b.WriteString(value[i : i+size])
		i += size
	}
	b.WriteByte('"')
	return b.String()
}

func hex4(c byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{'0', '0', digits[c>>4], digits[c&0xf]})
}
