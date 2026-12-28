package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/app"
	"github.com/brickbay/bricks-go/pkg/cli"
)

type inputs struct {
	Interval time.Duration `cli:"interval" default:"100ms" usage:"tick interval" validate:"min=10ms"`
	Runs     int           `cli:"runs" default:"3" usage:"number of ticks before exiting (0 runs until a signal)" validate:"min=0"`
	Name     string        `cli:"name" default:"ticker" usage:"component name"`
	Timeout  time.Duration `cli:"timeout" default:"5s" usage:"drain budget" validate:"min=100ms"`
}

func main() {
	var in inputs
	cliApp := cli.App{
		Name:    "worker",
		Summary: "run one supervised component until it finishes or a signal arrives",
		Version: "1.0.0",
		Inputs:  &in,
		Run: func(ctx context.Context, a cli.Args) error {
			sup := app.NewSupervisor()
			err := sup.Start(ctx, app.Request{
				Timeout: in.Timeout,
				Clock:   app.SystemClock{},
				Hooks: []app.Hook{
					func(context.Context) error {
						fmt.Println("hook: starting", in.Name)
						return nil
					},
				},
				Components: []app.Component{{
					Name: in.Name,
					Run: func(ctx context.Context) error {
						ticker := time.NewTicker(in.Interval)
						defer ticker.Stop()
						for n := 1; ; n++ {
							select {
							case <-ctx.Done():
								fmt.Println("component: canceled")
								return nil
							case <-ticker.C:
								fmt.Printf("component: tick %d\n", n)
								if in.Runs > 0 && n >= in.Runs {
									return nil
								}
							}
						}
					},
					Stop: func(ctx context.Context) error {
						if ctx.Err() != nil {
							fmt.Println("component: stop phase got a canceled context")
						}
						fmt.Println("component: stop phase ran")
						return nil
					},
				}},
			})
			if err != nil {
				return err
			}
			fmt.Println("supervisor: state", sup.Status().State.String())
			return nil
		},
	}
	ctx, stop := app.SignalContext(context.Background())
	defer stop.Stop()
	os.Exit(cliApp.Execute(ctx, os.Args[1:]))
}
