package cfg_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/brickbay/bricks-go/pkg/cfg"
)

func TestEnvMapping(t *testing.T) {
	got := cfg.Env([]string{
		"APP_SERVER_PORT=8080",
		"APP_=ignored",
		"PATH=/usr/bin",
		"app_lower=case",
		"APP_EMPTY=",
		"BROKEN",
	}, cfg.EnvPrefix("APP_")).Values
	want := map[string]string{"server.port": "8080", "empty": ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Env() = %v, want %v", got, want)
	}
}

func TestEnvNoPrefix(t *testing.T) {
	got := cfg.Env([]string{"LOG_LEVEL=debug", "PORT=1", "APP_PORT=2"}).Values
	want := map[string]string{"log.level": "debug", "port": "1", "app.port": "2"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Env() = %v, want %v", got, want)
	}
}

func TestEnvDuplicateLaterWins(t *testing.T) {
	got := cfg.Env([]string{"APP_PORT=1", "APP_PORT=2"}, cfg.EnvPrefix("APP_")).Values
	if got["port"] != "2" {
		t.Errorf("port = %q, want 2", got["port"])
	}
}

func TestEnvPrefixIsCaseSensitive(t *testing.T) {
	got := cfg.Env([]string{"app_port=1", "APP_PORT=2"}, cfg.EnvPrefix("APP_")).Values
	if _, ok := got["port"]; !ok || len(got) != 1 {
		t.Errorf("Env() = %v, want only APP_PORT mapped", got)
	}
}

func TestEnvLayerName(t *testing.T) {
	conf := cfg.New(cfg.Env([]string{"a=1"}))
	v, ok := conf.Lookup("a")
	if !ok || v.Source != "env" {
		t.Errorf("Lookup(a) = %+v, %v; want source env", v, ok)
	}
}

func TestParseJSON(t *testing.T) {
	data := []byte(`{
		"server": {"port": 8080, "debug": true, "ratio": 1.50, "exp": 1e3},
		"tags": ["a", "b"],
		"empty_list": [],
		"mixed": [1, true, "x", null],
		"none": null,
		"text": "hello",
		"nested": {"a": {"b": "c"}}
	}`)
	got, err := cfg.ParseJSON(data)
	if err != nil {
		t.Fatalf("ParseJSON() error = %v", err)
	}
	want := map[string]string{
		"server.port":  "8080",
		"server.debug": "true",
		"server.ratio": "1.50",
		"server.exp":   "1e3",
		"tags":         "a,b",
		"empty_list":   "",
		"mixed":        "1,true,x,",
		"text":         "hello",
		"nested.a.b":   "c",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseJSON() = %v, want %v", got, want)
	}
}

func TestParseJSONErrors(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"array root", `[1]`, "root value must be an object"},
		{"string root", `"x"`, "root value must be an object"},
		{"empty input", ``, "cfg: json:"},
		{"invalid json", `{"a":}`, "cfg: json:"},
		{"trailing content", `{} {}`, "unexpected trailing content"},
		{"trailing garbage", `{}x`, "cfg: json:"},
		{"flat collision", `{"server.port": "1", "server": {"port": "2"}}`, `key "server.port" is defined more than once`},
		{"prefix collision", `{"a": {"b": "1"}, "a.b.c": "2"}`, `key "a.b" is defined more than once`},
		{"duplicate key", `{"a": "1", "a": "2"}`, `key "a" is defined more than once`},
		{"nested array", `{"a": [[1]]}`, `key "a": arrays must contain only scalars`},
		{"object in array", `{"a": [{"b": 1}]}`, `key "a": arrays must contain only scalars`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cfg.ParseJSON([]byte(tc.data))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("ParseJSON(%s) error = %v, want containing %q", tc.data, err, tc.want)
			}
		})
	}
}

func TestParseJSONEmptyObject(t *testing.T) {
	got, err := cfg.ParseJSON([]byte(`{}`))
	if err != nil || len(got) != 0 {
		t.Errorf("ParseJSON({}) = %v, %v; want empty map", got, err)
	}
}

func TestLoadJSONFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	if err := os.WriteFile(path, []byte(`{"port": 9000}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := cfg.LoadJSONFile(path)
	if err != nil || !reflect.DeepEqual(got, map[string]string{"port": "9000"}) {
		t.Errorf("LoadJSONFile() = %v, %v", got, err)
	}

	missing := filepath.Join(dir, "missing.json")
	_, err = cfg.LoadJSONFile(missing)
	if err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("LoadJSONFile(missing) error = %v, want path in error", err)
	}
}

func TestParseEnvFile(t *testing.T) {
	data := []byte("# comment\n\n  # spaced comment\nexport port=8080\nname=\"Ada Lovelace\"\nmsg='raw\\nvalue'\nempty=\nquoted_empty=\"\"\ninline=value # trailing comment\nhash=value#notcomment\nspaces=  padded value  \ndouble=\"a\\tb\\nc\\\"d\\\\e\\q\"\nsingle_trailing='x' # ok\ncomment_only=   # just a comment\n")
	got, err := cfg.ParseEnvFile(data)
	if err != nil {
		t.Fatalf("ParseEnvFile() error = %v", err)
	}
	want := map[string]string{
		"port":            "8080",
		"name":            "Ada Lovelace",
		"msg":             `raw\nvalue`,
		"empty":           "",
		"quoted_empty":    "",
		"inline":          "value",
		"hash":            "value#notcomment",
		"spaces":          "padded value",
		"double":          "a\tb\nc\"d\\e\\q",
		"single_trailing": "x",
		"comment_only":    "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseEnvFile() = %#v, want %#v", got, want)
	}
}

func TestParseEnvFileCRLFAndDuplicates(t *testing.T) {
	got, err := cfg.ParseEnvFile([]byte("a=1\r\na=2\r\n"))
	if err != nil {
		t.Fatalf("ParseEnvFile() error = %v", err)
	}
	if got["a"] != "2" {
		t.Errorf("a = %q, want 2", got["a"])
	}
}

func TestParseEnvFileErrors(t *testing.T) {
	cases := []struct {
		name string
		data string
		want string
	}{
		{"missing equals", "a=1\nbroken\n", "line 2: missing \"=\""},
		{"empty key", "a=1\n = 2\n", "line 2: empty key"},
		{"unterminated double quote", "a=\"open\n", "line 1: unterminated quoted value"},
		{"unterminated single quote", "a='open\n", "line 1: unterminated quoted value"},
		{"text after quoted value", "a=\"x\" y\n", "line 1: unexpected text after quoted value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cfg.ParseEnvFile([]byte(tc.data))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("ParseEnvFile(%q) error = %v, want containing %q", tc.data, err, tc.want)
			}
		})
	}
}
