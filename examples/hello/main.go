package main

import (
	"context"
	"fmt"
	"os"

	"github.com/brickbay/bricks-go/pkg/cli"
)

type inputs struct {
	Name   cli.Name `cli:"name" short:"n" default:"world" usage:"name to greet"`
	Config string   `cli:"config" kind:"path" usage:"config file"`
}

func main() {
	var in inputs
	os.Exit(cli.Main(cli.App{
		Name:     "hello",
		Summary:  "greet someone",
		Version:  "1.0.0",
		Operands: "NAME",
		Inputs:   &in,
		Run: func(ctx context.Context, a cli.Args) error {
			name := string(in.Name)
			if operands := a.Positional(); len(operands) > 0 {
				name = operands[0]
			}
			fmt.Printf("Hello, %s!\n", name)
			return nil
		},
	}))
}
