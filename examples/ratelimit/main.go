package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/cli"
	"github.com/brickbay/bricks-go/pkg/ratelimit"
)

type inputs struct {
	Limit    int           `cli:"limit" default:"2" usage:"tokens added per refill interval" validate:"min=1"`
	Interval time.Duration `cli:"interval" default:"1s" usage:"span between refill batches" validate:"min=1ms"`
	Burst    int           `cli:"burst" default:"3" usage:"maximum bucket size" validate:"min=1"`
	Calls    int           `cli:"calls" default:"8" usage:"calls to admit through the limiter" validate:"min=1"`
}

type manualClock struct {
	now time.Time
}

func (c *manualClock) Now() time.Time { return c.now }

func (c *manualClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func main() {
	var in inputs
	os.Exit(cli.Main(cli.App{
		Name:    "ratelimitdemo",
		Summary: "admit calls through a token bucket with a manual clock",
		Version: "1.0.0",
		Inputs:  &in,
		Run: func(ctx context.Context, a cli.Args) error {
			clock := &manualClock{now: time.Unix(0, 0)}
			limiter, err := ratelimit.New(ratelimit.Policy{
				Limit:    in.Limit,
				Interval: in.Interval,
				Burst:    in.Burst,
				Clock:    clock,
				Wait: func(ctx context.Context, delay time.Duration) error {
					if err := ctx.Err(); err != nil {
						return err
					}
					fmt.Printf("         wait %s\n", delay)
					clock.Advance(delay)
					return nil
				},
			})
			if err != nil {
				return err
			}
			for n := 1; n <= in.Calls; n++ {
				if err := limiter.Wait(ctx); err != nil {
					return fmt.Errorf("call %d: %w", n, err)
				}
				fmt.Printf("call %d: admitted\n", n)
			}
			return nil
		},
	}))
}
