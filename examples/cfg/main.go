package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/brickbay/bricks-go/pkg/cfg"
	"github.com/brickbay/bricks-go/pkg/cli"
)

type inputs struct {
	Config string `cli:"config" kind:"path" usage:"config file (.json or .yaml)"`
	Port   string `cli:"port" usage:"listen port"`
}

type Config struct {
	Server struct {
		Host string `cfg:"host" default:"localhost"`
		Port int    `cfg:"port" default:"8080"`
	} `cfg:"server"`
	Limit   int           `cfg:"limit" default:"10"`
	Tags    []string      `cfg:"tags" default:"base,common"`
	Debug   bool          `cfg:"debug" default:"false"`
	Timeout time.Duration `cfg:"timeout" default:"30s"`
}

func (c Config) Validate() error {
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return fmt.Errorf("port %d is outside 1..65535", c.Server.Port)
	}
	if c.Limit < 1 {
		return fmt.Errorf("limit %d must be at least 1", c.Limit)
	}
	if c.Timeout < time.Second {
		return fmt.Errorf("timeout %s must be at least 1s", c.Timeout)
	}
	return nil
}

func loadFile(path string) (map[string]string, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml":
		return cfg.LoadYAMLFile(path)
	default:
		return cfg.LoadJSONFile(path)
	}
}

func main() {
	var in inputs
	os.Exit(cli.Main(cli.App{
		Name:    "serve",
		Summary: "show how layered configuration resolves",
		Version: "1.0.0",
		Inputs:  &in,
		Run: func(ctx context.Context, a cli.Args) error {
			file := map[string]string{}
			if in.Config != "" {
				var err error
				file, err = loadFile(in.Config)
				if err != nil {
					return err
				}
			}
			flags := a.Set()
			delete(flags, "config")
			conf := cfg.New(
				cfg.File(file),
				cfg.Env(os.Environ(), cfg.EnvPrefix("SERVE_")),
				cfg.Named("flags", cfg.Scope([]string{"server"}, flags)),
			)
			var c Config
			if err := conf.Bind(&c); err != nil {
				return cli.Usagef("%v", err)
			}
			for _, key := range conf.Keys() {
				v, _ := conf.Lookup(key)
				fmt.Printf("%-12s %s (from %s)\n", key, v.Value, v.Source)
			}
			fmt.Printf("\nlistening on %s:%d (limit %d, tags %v, debug %t, timeout %s)\n",
				c.Server.Host, c.Server.Port, c.Limit, c.Tags, c.Debug, c.Timeout)
			return nil
		},
	}))
}
