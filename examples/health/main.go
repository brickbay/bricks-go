package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/cli"
	"github.com/brickbay/bricks-go/pkg/health"
)

type inputs struct {
	Timeout time.Duration `cli:"timeout" default:"50ms" usage:"per-check timeout; 0 disables"`
	TTL     time.Duration `cli:"ttl" default:"0s" usage:"report cache lifetime; 0 disables"`
}

func main() {
	var in inputs
	os.Exit(cli.Main(cli.App{
		Name:    "healthdemo",
		Summary: "run named health checks with an aggregate status and a timeout",
		Version: "1.0.0",
		Inputs:  &in,
		Run: func(ctx context.Context, _ cli.Args) error {
			r, err := health.New(health.Policy{
				Timeout: in.Timeout,
				TTL:     in.TTL,
			})
			if err != nil {
				return err
			}
			mustRegister(r, "storage", func(ctx context.Context) error { return nil })
			mustRegister(r, "upstream", func(ctx context.Context) error {
				return errors.New("connection refused")
			})
			mustRegister(r, "leader", func(ctx context.Context) error {
				panic("lock lost")
			})
			report := r.Check(ctx)
			fmt.Printf("status: %s\n", report.Status)
			for _, result := range report.Checks {
				if result.Err != nil {
					fmt.Printf("%-8s %s: %v\n", result.Name, result.Status, result.Err)
					continue
				}
				fmt.Printf("%-8s %s\n", result.Name, result.Status)
			}
			return nil
		},
	}))
}

func mustRegister(r *health.Registry, name string, check health.CheckFunc) {
	if err := r.Register(name, check); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
