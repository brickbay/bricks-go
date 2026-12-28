package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/brickbay/bricks-go/pkg/cache"
	"github.com/brickbay/bricks-go/pkg/cli"
)

type inputs struct {
	Capacity int           `cli:"capacity" default:"2" usage:"maximum entries; 0 for unbounded"`
	TTL      time.Duration `cli:"ttl" default:"10s" usage:"entry lifetime; 0 means no expiry"`
}

type manualClock struct {
	now time.Time
}

func (c *manualClock) Now() time.Time { return c.now }

func (c *manualClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func main() {
	var in inputs
	os.Exit(cli.Main(cli.App{
		Name:    "cachedemo",
		Summary: "store, refresh, evict, and expire entries with a manual clock",
		Version: "1.0.0",
		Inputs:  &in,
		Run: func(_ context.Context, _ cli.Args) error {
			clock := &manualClock{now: time.Unix(0, 0)}
			c, err := cache.New(cache.Policy{
				Capacity: in.Capacity,
				TTL:      in.TTL,
				Clock:    clock,
			})
			if err != nil {
				return err
			}
			c.Set("alpha", "1")
			c.Set("beta", "2")
			fmt.Printf("stored alpha, beta; len = %d\n", c.Len())
			if value, ok := c.Get("alpha"); ok {
				fmt.Printf("get alpha = %s; alpha is now most recently used\n", value)
			}
			c.Set("gamma", "3")
			fmt.Printf("stored gamma; len = %d\n", c.Len())
			if value, ok := c.Get("beta"); ok {
				fmt.Printf("get beta = %s\n", value)
			} else {
				fmt.Println("get beta = miss; beta was evicted as least recently used")
			}
			clock.Advance(in.TTL)
			if value, ok := c.Get("gamma"); ok {
				fmt.Printf("get gamma = %s\n", value)
			} else {
				fmt.Println("get gamma = miss; gamma expired")
			}
			fmt.Printf("len = %d\n", c.Len())
			return nil
		},
	}))
}
