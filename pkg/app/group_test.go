package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSignalContextParentCanceled(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	cancel()

	ctx, stop := SignalContext(parent)
	defer stop.Stop()
	select {
	case <-ctx.Done():
	default:
		t.Fatal("child context is not canceled when parent is canceled")
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("ctx.Err() = %v, want context.Canceled", ctx.Err())
	}
}

func TestSignalContextStopCancelsAndIsIdempotent(t *testing.T) {
	ctx, stop := SignalContext(context.Background())
	stop.Stop()
	stop.Stop()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("stopping the signal context must cancel the child")
	}
}

func TestSignalContextPropagatesValues(t *testing.T) {
	type key struct{}
	parent := context.WithValue(context.Background(), key{}, "value")

	ctx, stop := SignalContext(parent)
	defer stop.Stop()
	if got := ctx.Value(key{}); got != "value" {
		t.Fatalf("ctx.Value = %v, want value", got)
	}
}

func TestGroupWaitReturnsNilWhenTasksSucceed(t *testing.T) {
	g := NewGroup(context.Background())
	var wg sync.WaitGroup
	wg.Add(2)
	g.Go(Task{Name: "a", Run: func(ctx context.Context) error {
		defer wg.Done()
		return nil
	}})
	g.Go(Task{Name: "b", Run: func(ctx context.Context) error {
		defer wg.Done()
		return nil
	}})
	if err := g.Wait(); err != nil {
		t.Fatalf("Wait() = %v, want nil", err)
	}
	wg.Wait()
}

func TestGroupTaskErrorCancelsSiblingsAndReportsFirst(t *testing.T) {
	g := NewGroup(context.Background())
	boom := errors.New("boom")
	started := make(chan struct{})
	canceled := make(chan struct{})

	g.Go(Task{Name: "slow", Run: func(ctx context.Context) error {
		close(started)
		<-ctx.Done()
		close(canceled)
		return ctx.Err()
	}})
	g.Go(Task{Name: "fast", Run: func(ctx context.Context) error {
		<-started
		return boom
	}})

	err := g.Wait()
	var ae *AppError
	if !errors.As(err, &ae) {
		t.Fatalf("Wait() = %v, want *AppError", err)
	}
	if ae.Kind != ErrComponent {
		t.Fatalf("Kind = %v, want ErrComponent", ae.Kind)
	}
	if ae.Task != "fast" {
		t.Fatalf("Task = %q, want fast", ae.Task)
	}
	if ae.Message != "boom" {
		t.Fatalf("Message = %q, want boom", ae.Message)
	}
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("sibling task was not canceled after task error")
	}
}

func TestGroupExternalCancelReportsNoError(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	g := NewGroup(parent)
	running := make(chan struct{})
	finished := make(chan struct{})

	g.Go(Task{Name: "worker", Run: func(ctx context.Context) error {
		close(running)
		<-ctx.Done()
		close(finished)
		return ctx.Err()
	}})

	<-running
	cancel()

	if err := g.Wait(); err != nil {
		t.Fatalf("Wait() = %v, want nil for external cancellation", err)
	}
	select {
	case <-finished:
	default:
		t.Fatal("Wait returned before the task finished")
	}
}

func TestGroupExternalCancelIgnoresTaskErrors(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	g := NewGroup(parent)
	running := make(chan struct{})

	g.Go(Task{Name: "worker", Run: func(ctx context.Context) error {
		close(running)
		<-ctx.Done()
		return errors.New("shutdown noise")
	}})

	<-running
	cancel()

	if err := g.Wait(); err != nil {
		t.Fatalf("Wait() = %v, want nil for external cancellation", err)
	}
}

func TestGroupGoAfterWaitPanics(t *testing.T) {
	g := NewGroup(context.Background())
	g.Wait()

	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("Go after Wait did not panic")
		}
		msg, ok := r.(string)
		if !ok || !strings.Contains(msg, "late") {
			t.Fatalf("panic = %v, want message naming the task", r)
		}
	}()
	g.Go(Task{Name: "late", Run: func(ctx context.Context) error { return nil }})
}

func TestGroupConcurrentGoIsSafe(t *testing.T) {
	g := NewGroup(context.Background())
	const n = 20
	var spawners sync.WaitGroup
	for i := 0; i < n; i++ {
		spawners.Add(1)
		go func() {
			defer spawners.Done()
			g.Go(Task{Name: "task", Run: func(ctx context.Context) error { return nil }})
		}()
	}
	spawners.Wait()
	if err := g.Wait(); err != nil {
		t.Fatalf("Wait() = %v, want nil", err)
	}
}
