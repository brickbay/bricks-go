package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/circuit"
	"github.com/brickbay/bricks-go/pkg/cli"
)

type inputs struct {
	Failures  int           `cli:"failures" default:"2" usage:"operations that fail before the operation succeeds" validate:"min=0"`
	Threshold int           `cli:"threshold" default:"2" usage:"consecutive failures that open the breaker" validate:"min=1"`
	Timeout   time.Duration `cli:"timeout" default:"10s" usage:"cooldown before a half-open probe" validate:"min=0s"`
	Calls     int           `cli:"calls" default:"6" usage:"calls to run through the breaker" validate:"min=1"`
}

type manualClock struct {
	now time.Time
}

func (c *manualClock) Now() time.Time { return c.now }

func (c *manualClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func main() {
	var in inputs
	os.Exit(cli.Main(cli.App{
		Name:    "circuitdemo",
		Summary: "run calls through a circuit breaker with a manual clock",
		Version: "1.0.0",
		Inputs:  &in,
		Run: func(ctx context.Context, a cli.Args) error {
			clock := &manualClock{now: time.Unix(0, 0)}
			breaker, err := circuit.New(circuit.Policy{
				FailureThreshold: in.Threshold,
				OpenTimeout:      in.Timeout,
				Clock:            clock,
			})
			if err != nil {
				return err
			}
			transient := errors.New("temporary upstream error")
			operations := 0
			for n := 1; n <= in.Calls; n++ {
				err := breaker.Do(func() error {
					operations++
					if operations <= in.Failures {
						return transient
					}
					return nil
				})
				switch {
				case errors.Is(err, circuit.ErrOpen):
					fmt.Printf("call %d: rejected (breaker open)\n", n)
				case err != nil:
					fmt.Printf("call %d: failed: %v\n", n, err)
				default:
					fmt.Printf("call %d: succeeded\n", n)
				}
				fmt.Printf("         state: %s\n", breaker.State())
				clock.Advance(in.Timeout / 2)
			}
			return nil
		},
	}))
}
