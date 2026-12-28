package cfg_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/cfg"
)

type portValue int

type tagList []string

type testSettings struct {
	Host    string        `cfg:"host" default:"localhost"`
	Port    portValue     `cfg:"port"`
	Wait    time.Duration `cfg:"wait" default:"30s"`
	Debug   bool          `cfg:"debug" default:"false"`
	Tags    tagList       `cfg:"tags" default:"base,common"`
	Skipped string        `cfg:"-"`
	Plain   string
}

func (s *testSettings) Validate() error {
	if s.Port < 1 || s.Port > 65535 {
		return errors.New("port outside 1..65535")
	}
	return nil
}

func TestBindAppliesValuesAndDefaults(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{"port": "7000", "plain": "x"}))
	var s testSettings
	if err := conf.Bind(&s); err != nil {
		t.Fatalf("Bind() error = %v", err)
	}
	if s.Host != "localhost" {
		t.Errorf("Host = %q, want localhost", s.Host)
	}
	if s.Port != 7000 {
		t.Errorf("Port = %d, want 7000", s.Port)
	}
	if time.Duration(s.Wait) != 30*time.Second {
		t.Errorf("Wait = %v, want 30s", time.Duration(s.Wait))
	}
	if s.Debug {
		t.Error("Debug = true, want false")
	}
	if !reflect.DeepEqual([]string(s.Tags), []string{"base", "common"}) {
		t.Errorf("Tags = %v, want [base common]", s.Tags)
	}
	if s.Skipped != "" {
		t.Errorf("Skipped = %q, want untouched empty", s.Skipped)
	}
	if s.Plain != "x" {
		t.Errorf("Plain = %q, want x from lowercased field name", s.Plain)
	}
}

func TestBindMissingKeyWithoutDefault(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{}))
	var s testSettings
	err := conf.Bind(&s)
	if !errors.Is(err, cfg.ErrMissing) {
		t.Fatalf("Bind() error = %v, want ErrMissing", err)
	}
	if w := `cfg: missing key "port"`; err == nil || err.Error() != w {
		t.Errorf("Bind() error = %q, want %q", err, w)
	}
}

func TestBindInvalidValueMessage(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{"port": "abc"}))
	var s testSettings
	err := conf.Bind(&s)
	if err == nil || err.Error() != `cfg: key "port": invalid int "abc"` {
		t.Errorf("Bind() error = %v, want invalid int message", err)
	}
}

func TestBindRunsValidate(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{"port": "99999", "plain": "x"}))
	var s testSettings
	err := conf.Bind(&s)
	if err == nil || err.Error() != "port outside 1..65535" {
		t.Errorf("Bind() error = %v, want Validate error unchanged", err)
	}

	good := cfg.New(cfg.Flags(map[string]string{"port": "65535", "plain": "x"}))
	var ok testSettings
	if err := good.Bind(&ok); err != nil {
		t.Errorf("Bind() error = %v, want nil", err)
	}
}

type noValidateSettings struct {
	Port portValue `cfg:"port" default:"8080"`
}

func TestBindWithoutValidateMethod(t *testing.T) {
	conf := cfg.New()
	var s noValidateSettings
	if err := conf.Bind(&s); err != nil {
		t.Errorf("Bind() error = %v, want nil with defaults", err)
	}
	if s.Port != 8080 {
		t.Errorf("Port = %d, want 8080", s.Port)
	}
}

func TestBindInvalidTypedValues(t *testing.T) {
	cases := []struct {
		name   string
		values map[string]string
		want   string
	}{
		{"bool", map[string]string{"debug": "maybe"}, `cfg: key "debug": invalid bool "maybe"`},
		{"duration", map[string]string{"wait": "5x"}, `cfg: key "wait": invalid duration "5x"`},
		{"int", map[string]string{"port": "1.5"}, `cfg: key "port": invalid int "1.5"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conf := cfg.New(cfg.Flags(tc.values))
			var err error
			switch tc.name {
			case "bool":
				var one struct {
					Debug bool `cfg:"debug"`
				}
				err = conf.Bind(&one)
			case "duration":
				var one struct {
					Wait time.Duration `cfg:"wait"`
				}
				err = conf.Bind(&one)
			case "int":
				var one struct {
					Port portValue `cfg:"port"`
				}
				err = conf.Bind(&one)
			}
			if err == nil || err.Error() != tc.want {
				t.Errorf("Bind(%s) error = %v, want %q", tc.name, err, tc.want)
			}
		})
	}
}

func TestBindEmptyListValue(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{"tags": ""}))
	var s struct {
		Tags tagList `cfg:"tags"`
	}
	if err := conf.Bind(&s); err != nil {
		t.Fatalf("Bind() error = %v", err)
	}
	if len(s.Tags) != 0 {
		t.Errorf("Tags = %v, want empty", s.Tags)
	}
}

func TestBindPanics(t *testing.T) {
	cases := []struct {
		name   string
		target any
		want   string
	}{
		{
			"unsupported field kind",
			&struct {
				F float64 `cfg:"f"`
			}{},
			"unsupported field kind for F",
		},
		{
			"nil target",
			nil,
			"pointer to a struct",
		},
		{
			"non-struct target",
			new(string),
			"pointer to a struct",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatal("Bind did not panic")
				}
				if msg, ok := r.(string); !ok || !strings.Contains(msg, tc.want) {
					t.Errorf("panic = %v, want containing %q", r, tc.want)
				}
			}()
			cfg.New().Bind(tc.target)
		})
	}
}

func TestBindDoesNotMutateConfig(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{"port": "7000", "plain": "x"}))
	var s testSettings
	if err := conf.Bind(&s); err != nil {
		t.Fatalf("Bind() error = %v", err)
	}
	if got := conf.Map()["port"]; got != "7000" {
		t.Errorf("Map() = %q, want config unchanged", got)
	}
}

type serverConfig struct {
	Host string `cfg:"host" default:"localhost"`
	Port int    `cfg:"port"`
}

func (s serverConfig) Validate() error {
	if s.Port < 1 || s.Port > 65535 {
		return errors.New("server port outside 1..65535")
	}
	return nil
}

type nestedConfig struct {
	Server    serverConfig  `cfg:"server"`
	Secondary *serverConfig `cfg:"secondary"`
	Ignored   struct {
		X string `cfg:"x"`
	} `cfg:"-"`
}

func (n nestedConfig) Validate() error {
	if n.Server.Port == n.Secondary.Port {
		return errors.New("primary and secondary ports must differ")
	}
	return nil
}

func TestBindNestedStructs(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{
		"server.port":    "7000",
		"secondary.port": "8000",
	}))
	var n nestedConfig
	if err := conf.Bind(&n); err != nil {
		t.Fatalf("Bind() error = %v", err)
	}
	if n.Server.Host != "localhost" || n.Server.Port != 7000 {
		t.Errorf("Server = %+v, want localhost:7000", n.Server)
	}
	if n.Secondary == nil {
		t.Fatal("Secondary = nil, want allocated pointer")
	}
	if n.Secondary.Host != "localhost" || n.Secondary.Port != 8000 {
		t.Errorf("Secondary = %+v, want localhost:8000", n.Secondary)
	}
	if n.Ignored.X != "" {
		t.Errorf("Ignored.X = %q, want skipped", n.Ignored.X)
	}
}

func TestBindNestedImplicitPrefix(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{"server.port": "7000"}))
	var target struct {
		Server struct {
			Port int `cfg:"port"`
		}
	}
	if err := conf.Bind(&target); err != nil {
		t.Fatalf("Bind() error = %v", err)
	}
	if target.Server.Port != 7000 {
		t.Errorf("Server.Port = %d, want 7000 from implicit lowercased prefix", target.Server.Port)
	}
}

func TestBindNestedMissingKey(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{"secondary.port": "8000"}))
	var n nestedConfig
	err := conf.Bind(&n)
	if !errors.Is(err, cfg.ErrMissing) {
		t.Fatalf("Bind() error = %v, want ErrMissing", err)
	}
	if w := `cfg: missing key "server.port"`; err == nil || err.Error() != w {
		t.Errorf("Bind() error = %q, want %q", err, w)
	}
}

func TestBindNestedValidateRuns(t *testing.T) {
	conf := cfg.New(cfg.Flags(map[string]string{
		"server.port":    "99999",
		"secondary.port": "8000",
	}))
	var n nestedConfig
	err := conf.Bind(&n)
	if err == nil || err.Error() != "server port outside 1..65535" {
		t.Errorf("Bind() error = %v, want nested Validate error", err)
	}

	conf = cfg.New(cfg.Flags(map[string]string{
		"server.port":    "8000",
		"secondary.port": "8000",
	}))
	n = nestedConfig{}
	err = conf.Bind(&n)
	if err == nil || err.Error() != "primary and secondary ports must differ" {
		t.Errorf("Bind() error = %v, want outer Validate error", err)
	}
}

func TestBindTimeStructPanics(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("Bind with time.Time field did not panic")
		}
		if msg, ok := r.(string); !ok || !strings.Contains(msg, "unsupported field kind") {
			t.Errorf("panic = %v, want unsupported field kind", r)
		}
	}()
	var target struct {
		When time.Time `cfg:"when"`
	}
	cfg.New().Bind(&target)
}
