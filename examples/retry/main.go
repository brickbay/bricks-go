package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/brickbay/bricks-go/pkg/cli"
	"github.com/brickbay/bricks-go/pkg/retry"
)

type inputs struct {
	Failures   int           `cli:"failures" default:"2" usage:"failures before the attempt succeeds" validate:"min=0"`
	Attempts   int           `cli:"attempts" default:"4" usage:"maximum number of attempts" validate:"min=1"`
	Initial    time.Duration `cli:"initial" default:"100ms" usage:"delay after the first failure" validate:"min=0s"`
	Max        time.Duration `cli:"max" default:"1s" usage:"cap on the delay (0 for uncapped)" validate:"min=0s"`
	Multiplier string        `cli:"multiplier" default:"2" usage:"delay growth factor, or 0 for no growth"`
	Jitter     string        `cli:"jitter" default:"0" usage:"jitter fraction between 0 and 1"`
}

func main() {
	var in inputs
	os.Exit(cli.Main(cli.App{
		Name:    "retrydemo",
		Summary: "retry a flaky attempt with exponential backoff",
		Version: "1.0.0",
		Inputs:  &in,
		Run: func(ctx context.Context, a cli.Args) error {
			multiplier, err := strconv.ParseFloat(in.Multiplier, 64)
			if err != nil {
				return cli.Usagef("invalid multiplier %q: %v", in.Multiplier, err)
			}
			jitter, err := strconv.ParseFloat(in.Jitter, 64)
			if err != nil {
				return cli.Usagef("invalid jitter %q: %v", in.Jitter, err)
			}
			policy := retry.Policy{
				MaxAttempts: in.Attempts,
				Initial:     in.Initial,
				Max:         in.Max,
				Multiplier:  multiplier,
				Jitter:      jitter,
				Wait: func(ctx context.Context, delay time.Duration) error {
					fmt.Printf("wait %s before the next attempt\n", delay)
					return ctx.Err()
				},
			}
			attempts := 0
			transient := errors.New("temporary upstream error")
			err = retry.Do(ctx, policy, func(ctx context.Context) error {
				attempts++
				if attempts <= in.Failures {
					fmt.Printf("attempt %d: failed: %v\n", attempts, transient)
					return transient
				}
				fmt.Printf("attempt %d: succeeded\n", attempts)
				return nil
			})
			if err != nil {
				return fmt.Errorf("gave up: %w", err)
			}
			fmt.Printf("done after %d attempts\n", attempts)
			return nil
		},
	}))
}
