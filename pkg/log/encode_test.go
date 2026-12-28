package log_test

import (
	"bytes"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/log"
)

const textPrefix = "time=2026-01-02T03:04:05.123Z level=info msg="
const jsonPrefix = `{"time":"2026-01-02T03:04:05.123Z","level":"info","msg":`

func textLine(t *testing.T, msg string, fields ...log.Field) string {
	t.Helper()
	var buf bytes.Buffer
	loggerOn(&buf, log.Options{}).Info(msg, fields...)
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Fatalf("text line %q does not end in LF", buf.String())
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func jsonLine(t *testing.T, msg string, fields ...log.Field) string {
	t.Helper()
	var buf bytes.Buffer
	loggerOn(&buf, log.Options{Format: log.JSON}).Info(msg, fields...)
	if !strings.HasSuffix(buf.String(), "\n") {
		t.Fatalf("JSON line %q does not end in LF", buf.String())
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func TestTextRecordShape(t *testing.T) {
	got := textLine(t, "hello world",
		log.String("user", "ada"),
		log.Int("count", 3),
		log.Bool("ok", true),
	)
	want := textPrefix + `"hello world" user=ada count=3 ok=true`
	if got != want {
		t.Errorf("text line =\n%s\nwant\n%s", got, want)
	}
}

func TestJSONRecordShape(t *testing.T) {
	got := jsonLine(t, "hello",
		log.String("user", "ada"),
		log.Int("count", 3),
		log.Bool("ok", true),
	)
	want := jsonPrefix + `"hello","user":"ada","count":3,"ok":true}`
	if got != want {
		t.Errorf("JSON line =\n%s\nwant\n%s", got, want)
	}
}

func TestEmptyMessage(t *testing.T) {
	if got, want := textLine(t, ""), textPrefix+`""`; got != want {
		t.Errorf("text line = %q, want %q", got, want)
	}
	if got, want := jsonLine(t, ""), jsonPrefix+`""}`; got != want {
		t.Errorf("JSON line = %q, want %q", got, want)
	}
}

func TestTextQuoting(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  string
		val  string
		want string
	}{
		{"bare", "k", "ada", "k=ada"},
		{"empty", "k", "", `k=""`},
		{"space", "k", "hello world", `k="hello world"`},
		{"equals", "k", "a=b", `k="a=b"`},
		{"double quote", "k", `a"b`, `k="a\"b"`},
		{"backslash", "k", `a\b`, `k="a\\b"`},
		{"tab", "k", "a\tb", `k="a\tb"`},
		{"newline", "k", "a\nb", `k="a\nb"`},
		{"del", "k", "a\x7fb", `k="a\x7fb"`},
		{"unicode printable", "k", "héllo", "k=héllo"},
		{"quoted key", "a b", "v", `"a b"=v`},
	} {
		got := textLine(t, "m", log.String(tc.key, tc.val))
		want := textPrefix + "m " + tc.want
		if got != want {
			t.Errorf("%s: line = %q, want %q", tc.name, got, want)
		}
	}
}

func TestJSONEscaping(t *testing.T) {
	for _, tc := range []struct {
		name string
		val  string
		want string
	}{
		{"quote", `a"b`, `"a\"b"`},
		{"backslash", `a\b`, `"a\\b"`},
		{"controls", "a\bb\fc\nd\re\tf", `"a\bb\fc\nd\re\tf"`},
		{"low control", "a\x01b", `"a\u0001b"`},
		{"del is valid JSON", "a\x7fb", "\"a\x7fb\""},
		{"html stays raw", "<tag>&", `"<tag>&"`},
		{"invalid utf8", "a\xffb", `"a` + "\ufffd" + `b"`},
	} {
		got := jsonLine(t, "m", log.String("k", tc.val))
		want := jsonPrefix + `"m","k":` + tc.want + `}`
		if got != want {
			t.Errorf("%s: line = %s, want %s", tc.name, got, want)
		}
	}
}

func TestValueKinds(t *testing.T) {
	instant := time.Date(2026, 1, 2, 8, 34, 5, 123_000_000, time.FixedZone("IST", 5*3600+30*60))
	for _, tc := range []struct {
		name     string
		field    log.Field
		wantText string
		wantJSON string
	}{
		{"nil", log.Any("v", nil), "null", "null"},
		{"string", log.String("v", "x"), "x", `"x"`},
		{"bytes", log.Any("v", []byte("hi")), "hi", `"hi"`},
		{"bool", log.Bool("v", false), "false", "false"},
		{"int", log.Int("v", -3), "-3", "-3"},
		{"int64", log.Any("v", int64(9007199254740993)), "9007199254740993", "9007199254740993"},
		{"uint64", log.Any("v", uint64(math.MaxUint64)), "18446744073709551615", "18446744073709551615"},
		{"float", log.Float64("v", 1.5), "1.5", "1.5"},
		{"float32", log.Any("v", float32(0.5)), "0.5", "0.5"},
		{"nan text", log.Float64("v", math.NaN()), "NaN", "null"},
		{"inf text", log.Float64("v", math.Inf(1)), "+Inf", "null"},
		{"negative inf json", log.Float64("v", math.Inf(-1)), "-Inf", "null"},
		{"duration zero", log.Duration("v", 0), "0s", `"0s"`},
		{"duration fraction", log.Duration("v", 1500*time.Millisecond), "1.5s", `"1.5s"`},
		{"duration negative", log.Duration("v", -250*time.Millisecond), "-0.25s", `"-0.25s"`},
		{"duration minute", log.Duration("v", 90*time.Second), "90s", `"90s"`},
		{"duration hour", log.Duration("v", time.Hour), "3600s", `"3600s"`},
		{"duration nanos", log.Duration("v", time.Nanosecond), "0.000000001s", `"0.000000001s"`},
		{"instant", log.Time("v", instant), "2026-01-02T03:04:05.123Z", `"2026-01-02T03:04:05.123Z"`},
		{"error", log.Any("v", errors.New("boom")), "boom", `"boom"`},
		{"nil error field", log.Err(nil), "null", "null"},
		{"nested struct", log.Any("v", struct {
			Name string
			Age  int
		}{"ada", 3}), `"{ada 3}"`, `{"Name":"ada","Age":3}`},
		{"nested slice", log.Any("v", []int{1, 2}), `"[1 2]"`, `[1,2]`},
		{"nested unmarshalable", log.Any("v", complex(1, 2)), "(1+2i)", `"(1+2i)"`},
		{"nested html raw", log.Any("v", map[string]string{"k": "<v>"}), "map[k:<v>]", `{"k":"<v>"}`},
	} {
		gotText := textLine(t, "m", tc.field)
		wantText := textPrefix + "m " + tc.field.Key + "=" + tc.wantText
		if gotText != wantText {
			t.Errorf("%s: text = %q, want %q", tc.name, gotText, wantText)
		}
		gotJSON := jsonLine(t, "m", tc.field)
		wantJSON := jsonPrefix + `"m","` + tc.field.Key + `":` + tc.wantJSON + `}`
		if gotJSON != wantJSON {
			t.Errorf("%s: JSON = %s, want %s", tc.name, gotJSON, wantJSON)
		}
	}
}

func TestErrUsesErrorKey(t *testing.T) {
	got := textLine(t, "failed", log.Err(errors.New("boom")))
	want := textPrefix + "failed error=boom"
	if got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

func TestMultilineValueStaysOnOneLine(t *testing.T) {
	got := textLine(t, "m", log.String("stack", "line1\nline2"))
	want := textPrefix + `m stack="line1\nline2"`
	if got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if strings.Contains(got, "\n") {
		t.Errorf("text line contains a raw newline: %q", got)
	}

	gotJSON := jsonLine(t, "m", log.String("stack", "line1\nline2"))
	if strings.Contains(gotJSON, "\n") {
		t.Errorf("JSON line contains a raw newline: %q", gotJSON)
	}
}

func TestRepeatedKeysBothAppearInTextAndJSON(t *testing.T) {
	gotText := textLine(t, "m", log.String("k", "1"), log.String("k", "2"))
	wantText := textPrefix + "m k=1 k=2"
	if gotText != wantText {
		t.Errorf("text = %q, want %q", gotText, wantText)
	}

	gotJSON := jsonLine(t, "m", log.String("k", "1"), log.String("k", "2"))
	wantJSON := jsonPrefix + `"m","k":"1","k":"2"}`
	if gotJSON != wantJSON {
		t.Errorf("JSON = %s, want %s", gotJSON, wantJSON)
	}
}

func TestTextAndJSONOmitEmptyKey(t *testing.T) {
	if got, want := textLine(t, "m", log.String("", "v")), textPrefix+"m"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
	if got, want := jsonLine(t, "m", log.String("", "v")), jsonPrefix+`"m"}`; got != want {
		t.Errorf("JSON = %q, want %q", got, want)
	}
}
