package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/brickbay/bricks-go/pkg/cli"
	"github.com/brickbay/bricks-go/pkg/metric"
)

type inputs struct {
	Route string `cli:"route" default:"/orders" usage:"route label value"`
	Count int    `cli:"count" default:"3" usage:"requests to record" validate:"min=1"`
}

func main() {
	var in inputs
	os.Exit(cli.Main(cli.App{
		Name:    "metricdemo",
		Summary: "record labeled counters and gauges and print a sorted snapshot",
		Version: "1.0.0",
		Inputs:  &in,
		Run: func(_ context.Context, _ cli.Args) error {
			registry := metric.New()
			if err := registry.Add("requests_total", int64(in.Count), metric.Label{Name: "route", Value: in.Route}); err != nil {
				return err
			}
			if err := registry.Set("queue_depth", 7, metric.Label{Name: "worker", Value: "w1"}); err != nil {
				return err
			}
			if err := registry.Set("requests_total", 9); err != nil {
				fmt.Printf("set rejected: %v\n", err)
			}
			snapshot := registry.Snapshot()
			for _, sample := range snapshot.Samples {
				fmt.Printf("%-8s %-15s %s = %d\n", sample.Kind, sample.Name, formatLabels(sample.Labels), sample.Value)
			}
			return nil
		},
	}))
}

func formatLabels(labels []metric.Label) string {
	if len(labels) == 0 {
		return "{}"
	}
	parts := make([]string, len(labels))
	for i, label := range labels {
		parts[i] = label.Name + "=" + label.Value
	}
	return "{" + strings.Join(parts, ",") + "}"
}
