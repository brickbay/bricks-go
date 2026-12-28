package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/cli"
)

type rootInputs struct {
	Store string `cli:"store" kind:"path" default:"tasks.json" usage:"task store"`
}

type addInputs struct {
	Tags cli.UniqueStrings    `cli:"tag" usage:"tag to apply"`
	Due  cli.PositiveDuration `cli:"due" usage:"time until due"`
}

type listInputs struct {
	Limit cli.PositiveInt `cli:"limit" default:"20" usage:"max rows"`
	All   bool            `cli:"all" usage:"include done tasks"`
}

func main() {
	var root rootInputs
	var add addInputs
	var list listInputs

	os.Exit(cli.Main(cli.App{
		Name:       "task",
		Summary:    "track tasks",
		Version:    "1.0.0",
		Completion: true,
		Inputs:     &root,
		Commands: []cli.Command{
			{
				Name:     "add",
				Summary:  "add a task",
				Operands: "TITLE",
				Inputs:   &add,
				Run: func(ctx context.Context, a cli.Args) error {
					titles := a.Positional()
					if len(titles) == 0 {
						return cli.Usagef("TITLE is required")
					}
					fmt.Printf("added %q to %s (tags %v, due in %s)\n",
						titles[0], root.Store, add.Tags, time.Duration(add.Due))
					return nil
				},
			},
			{
				Name:    "list",
				Summary: "list tasks",
				Inputs:  &list,
				Run: func(ctx context.Context, a cli.Args) error {
					fmt.Printf("listing at most %d tasks from %s (all=%t)\n",
						list.Limit, root.Store, list.All)
					return nil
				},
			},
			{
				Name:    "remote",
				Summary: "manage remotes",
				Commands: []cli.Command{
					{
						Name:     "add",
						Summary:  "add a remote",
						Operands: "URL",
						Run: func(ctx context.Context, a cli.Args) error {
							urls := a.Positional()
							if len(urls) == 0 {
								return cli.Usagef("URL is required")
							}
							fmt.Printf("remote %s added\n", urls[0])
							return nil
						},
					},
					{
						Name:     "remove",
						Summary:  "remove a remote",
						Operands: "NAME",
						Run: func(ctx context.Context, a cli.Args) error {
							names := a.Positional()
							if len(names) == 0 {
								return cli.Usagef("NAME is required")
							}
							fmt.Printf("remote %s removed\n", names[0])
							return nil
						},
					},
				},
			},
		},
	}))
}
