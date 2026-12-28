package cfg_test

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/cfg"
)

func TestPrecedenceOrder(t *testing.T) {
	conf := cfg.New(
		cfg.Defaults(map[string]string{"port": "8080", "host": "localhost"}),
		cfg.File(map[string]string{"port": "9000"}),
		cfg.Env([]string{"APP_PORT="}, cfg.EnvPrefix("APP_")),
		cfg.Flags(map[string]string{}),
	)

	v, ok := conf.Lookup("port")
	if !ok {
		t.Fatal("Lookup(port) reported missing, want found")
	}
	if v.Value != "" || v.Source != "env" {
		t.Errorf("Lookup(port) = %+v, want {Value:\"\" Source:\"env\"}", v)
	}

	v, ok = conf.Lookup("host")
	if !ok {
		t.Fatal("Lookup(host) reported missing, want found")
	}
	if v.Value != "localhost" || v.Source != "defaults" {
		t.Errorf("Lookup(host) = %+v, want {Value:\"localhost\" Source:\"defaults\"}", v)
	}

	if _, ok := conf.Lookup("missing"); ok {
		t.Error("Lookup(missing) reported found, want missing")
	}
	if _, err := conf.Int("port"); err == nil {
		t.Error("Int(port) succeeded on empty value, want invalid int error")
	}
}

func TestExplicitEmptyFlagWins(t *testing.T) {
	conf := cfg.New(
		cfg.File(map[string]string{"output": "out.txt"}),
		cfg.Flags(map[string]string{"output": ""}),
	)
	v, ok := conf.Lookup("output")
	if !ok {
		t.Fatal("Lookup(output) reported missing")
	}
	if v.Value != "" || v.Source != "flags" {
		t.Errorf("Lookup(output) = %+v, want empty from flags", v)
	}
}

func TestLayerConstructorsNameLayers(t *testing.T) {
	cases := []struct {
		name string
		val  string
		src  string
	}{
		{"defaults", "a", "defaults"},
		{"file", "a", "file"},
		{"flags", "a", "flags"},
		{"env", "a", "env"},
	}
	layers := map[string]cfg.Layer{
		"defaults": cfg.Defaults(map[string]string{"a": "a"}),
		"file":     cfg.File(map[string]string{"a": "a"}),
		"flags":    cfg.Flags(map[string]string{"a": "a"}),
		"env":      cfg.Env([]string{"a=a"}),
	}
	for _, tc := range cases {
		conf := cfg.New(layers[tc.name])
		v, ok := conf.Lookup("a")
		if !ok || v.Source != tc.src || v.Value != tc.val {
			t.Errorf("%s layer: Lookup(a) = %+v, %v; want source %q", tc.name, v, ok, tc.src)
		}
	}
}

func TestNewIsImmutable(t *testing.T) {
	values := map[string]string{"port": "8080"}
	layers := []cfg.Layer{cfg.File(values)}
	conf := cfg.New(layers...)

	values["port"] = "9999"
	layers[0] = cfg.File(map[string]string{"port": "1111"})
	got, err := conf.Int("port")
	if err != nil || got != 8080 {
		t.Errorf("Int(port) after input mutation = %d, %v; want 8080", got, err)
	}

	m := conf.Map()
	m["port"] = "7777"
	got, err = conf.Int("port")
	if err != nil || got != 8080 {
		t.Errorf("Int(port) after Map mutation = %d, %v; want 8080", got, err)
	}
}

func TestNewPanicsOnEmptyLayerName(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("New with empty layer name did not panic")
		}
		if msg, ok := r.(string); !ok || !strings.Contains(msg, "layer name must not be empty") {
			t.Errorf("panic = %v, want layer name message", r)
		}
	}()
	cfg.New(cfg.Layer{Values: map[string]string{"a": "b"}})
}

func TestNewZeroLayers(t *testing.T) {
	conf := cfg.New()
	if got := conf.Keys(); len(got) != 0 {
		t.Errorf("Keys() = %v, want empty", got)
	}
	if _, ok := conf.Lookup("a"); ok {
		t.Error("Lookup(a) found in empty config")
	}
	if _, err := conf.String("a"); !errors.Is(err, cfg.ErrMissing) {
		t.Errorf("String(a) error = %v, want ErrMissing", err)
	}
}

func TestMerge(t *testing.T) {
	a := map[string]string{"port": "1", "host": "a"}
	b := map[string]string{"port": "", "name": "b"}
	merged := cfg.Merge(a, nil, map[string]string{}, b)

	want := map[string]string{"port": "", "host": "a", "name": "b"}
	if !reflect.DeepEqual(merged, want) {
		t.Errorf("Merge() = %v, want %v", merged, want)
	}
	merged["port"] = "changed"
	if a["port"] != "1" || b["port"] != "" {
		t.Error("Merge result aliases an input map")
	}

	if got := cfg.Merge(); got == nil || len(got) != 0 {
		t.Errorf("Merge() = %v, want non-nil empty map", got)
	}
}

func TestLookupAndString(t *testing.T) {
	conf := cfg.New(cfg.File(map[string]string{"name": "Ada", "empty": ""}))

	got, err := conf.String("name")
	if err != nil || got != "Ada" {
		t.Errorf("String(name) = %q, %v; want Ada", got, err)
	}
	got, err = conf.String("empty")
	if err != nil || got != "" {
		t.Errorf("String(empty) = %q, %v; want empty string", got, err)
	}
	_, err = conf.String("missing")
	if !errors.Is(err, cfg.ErrMissing) {
		t.Errorf("String(missing) error = %v, want ErrMissing", err)
	}
	if w := `cfg: missing key "missing"`; err == nil || err.Error() != w {
		t.Errorf("String(missing) error = %q, want %q", err, w)
	}
}

func TestInt(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{
		"ok":       "8080",
		"neg":      "-3",
		"plus":     "+4",
		"zero":     "0",
		"bad":      "abc",
		"float":    "1.5",
		"overflow": "999999999999999999999999999999",
	}))
	cases := []struct {
		key  string
		want int
		err  string
	}{
		{"ok", 8080, ""},
		{"neg", -3, ""},
		{"plus", 4, ""},
		{"zero", 0, ""},
		{"bad", 0, `cfg: key "bad": invalid int "abc"`},
		{"float", 0, `cfg: key "float": invalid int "1.5"`},
		{"overflow", 0, `cfg: key "overflow": invalid int "999999999999999999999999999999"`},
	}
	for _, tc := range cases {
		got, err := conf.Int(tc.key)
		if tc.err == "" {
			if err != nil || got != tc.want {
				t.Errorf("Int(%q) = %d, %v; want %d", tc.key, got, err, tc.want)
			}
			continue
		}
		if err == nil || err.Error() != tc.err {
			t.Errorf("Int(%q) error = %v, want %q", tc.key, err, tc.err)
		}
	}
	if _, err := conf.Int("missing"); !errors.Is(err, cfg.ErrMissing) {
		t.Errorf("Int(missing) error = %v, want ErrMissing", err)
	}
}

func TestBool(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{
		"one":   "1",
		"t":     "t",
		"true":  "TRUE",
		"false": "false",
		"zero":  "0",
		"f":     "F",
		"bad":   "maybe",
		"yes":   "yes",
	}))
	cases := []struct {
		key  string
		want bool
		err  string
	}{
		{"one", true, ""},
		{"t", true, ""},
		{"true", true, ""},
		{"false", false, ""},
		{"zero", false, ""},
		{"f", false, ""},
		{"bad", false, `cfg: key "bad": invalid bool "maybe"`},
		{"yes", false, `cfg: key "yes": invalid bool "yes"`},
	}
	for _, tc := range cases {
		got, err := conf.Bool(tc.key)
		if tc.err == "" {
			if err != nil || got != tc.want {
				t.Errorf("Bool(%q) = %v, %v; want %v", tc.key, got, err, tc.want)
			}
			continue
		}
		if err == nil || err.Error() != tc.err {
			t.Errorf("Bool(%q) error = %v, want %q", tc.key, err, tc.err)
		}
	}
	if _, err := conf.Bool("missing"); !errors.Is(err, cfg.ErrMissing) {
		t.Errorf("Bool(missing) error = %v, want ErrMissing", err)
	}
}

func TestDuration(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{
		"ok":   "1m30s",
		"zero": "0s",
		"bad":  "5x",
	}))
	got, err := conf.Duration("ok")
	if err != nil || got != 90*time.Second {
		t.Errorf("Duration(ok) = %v, %v; want 1m30s", got, err)
	}
	got, err = conf.Duration("zero")
	if err != nil || got != 0 {
		t.Errorf("Duration(zero) = %v, %v; want 0", got, err)
	}
	if _, err := conf.Duration("bad"); err == nil || err.Error() != `cfg: key "bad": invalid duration "5x"` {
		t.Errorf("Duration(bad) error = %v", err)
	}
	if _, err := conf.Duration("missing"); !errors.Is(err, cfg.ErrMissing) {
		t.Errorf("Duration(missing) error = %v, want ErrMissing", err)
	}
}

func TestList(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{
		"tags":  "a,b",
		"empty": "",
		"gaps":  "a,, b",
	}))
	cases := []struct {
		key  string
		want []string
	}{
		{"tags", []string{"a", "b"}},
		{"empty", []string{}},
		{"gaps", []string{"a", "", " b"}},
	}
	for _, tc := range cases {
		got, err := conf.List(tc.key)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("List(%q) = %#v, %v; want %#v", tc.key, got, err, tc.want)
		}
	}
	if _, err := conf.List("missing"); !errors.Is(err, cfg.ErrMissing) {
		t.Errorf("List(missing) error = %v, want ErrMissing", err)
	}
}

func TestKeysAndMap(t *testing.T) {
	conf := cfg.New(
		cfg.File(map[string]string{"b": "1", "a": "2"}),
		cfg.Flags(map[string]string{"a": "3", "c": "4"}),
	)
	wantKeys := []string{"a", "b", "c"}
	if got := conf.Keys(); !reflect.DeepEqual(got, wantKeys) {
		t.Errorf("Keys() = %v, want %v", got, wantKeys)
	}
	wantMap := map[string]string{"a": "3", "b": "1", "c": "4"}
	if got := conf.Map(); !reflect.DeepEqual(got, wantMap) {
		t.Errorf("Map() = %v, want %v", got, wantMap)
	}
}

func TestKey(t *testing.T) {
	path := []string{"task", "add"}
	got := cfg.Key(path, "port")
	if got != "task.add.port" {
		t.Errorf("Key() = %q, want task.add.port", got)
	}
	if !reflect.DeepEqual(path, []string{"task", "add"}) {
		t.Errorf("Key mutated path: %v", path)
	}
	if got := cfg.Key(nil, "port"); got != "port" {
		t.Errorf("Key(nil, port) = %q, want port", got)
	}
}

func TestScope(t *testing.T) {
	values := map[string]string{"port": "9000", "verbose": "true"}
	got := cfg.Scope([]string{"task", "add"}, values)
	want := map[string]string{"task.add.port": "9000", "task.add.verbose": "true"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Scope() = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(values, map[string]string{"port": "9000", "verbose": "true"}) {
		t.Errorf("Scope mutated input: %v", values)
	}
	got["task.add.port"] = "1"
	if values["port"] != "9000" {
		t.Error("Scope result aliases input values")
	}
	if empty := cfg.Scope([]string{"task"}, nil); empty == nil || len(empty) != 0 {
		t.Errorf("Scope(nil) = %v, want non-nil empty map", empty)
	}
}

func TestConcurrentReads(t *testing.T) {
	conf := cfg.New(
		cfg.File(map[string]string{"port": "8080", "timeout": "2s"}),
		cfg.Flags(map[string]string{"port": "9000"}),
	)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				v, ok := conf.Lookup("port")
				if !ok || v.Value != "9000" || v.Source != "flags" {
					t.Errorf("Lookup(port) = %+v, %v", v, ok)
				}
				if n, err := conf.Int("port"); err != nil || n != 9000 {
					t.Errorf("Int(port) = %d, %v", n, err)
				}
				_ = conf.Keys()
				_ = conf.Map()
			}
		}()
	}
	wg.Wait()
}
