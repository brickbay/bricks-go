package main

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/cli"
	"github.com/brickbay/bricks-go/pkg/log"
)

type inputs struct {
	Level  string `cli:"level" default:"info" usage:"log level: debug, info, warn, or error"`
	Format string `cli:"format" default:"text" usage:"output format: text or json"`
	Count  int    `cli:"count" default:"1" usage:"number of records to emit" validate:"min=1"`
}

func main() {
	var in inputs
	os.Exit(cli.Main(cli.App{
		Name:    "logdemo",
		Summary: "emit leveled structured records with the log brick",
		Version: "1.0.0",
		Inputs:  &in,
		Run: func(ctx context.Context, a cli.Args) error {
			level, err := log.ParseLevel(in.Level)
			if err != nil {
				return cli.Usagef("%v", err)
			}
			format, err := log.ParseFormat(in.Format)
			if err != nil {
				return cli.Usagef("%v", err)
			}
			logger := log.New(log.Options{Level: level, Format: format, Output: os.Stdout})
			worker := logger.With(log.String("component", "worker"))
			for n := 0; n < in.Count; n++ {
				logger.Debug("debug record", log.Int("n", n))
				worker.Info("info record",
					log.String("user", "ada"),
					log.Duration("elapsed", 1500*time.Millisecond),
				)
				worker.Warn("warn record", log.Float64("ratio", 0.25))
				logger.Error("error record", log.Err(errors.New("boom")))
			}
			return logger.Err()
		},
	}))
}
