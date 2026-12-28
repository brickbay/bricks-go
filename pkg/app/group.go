package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Group runs tasks concurrently under one context. When a task returns an
// error the group cancels its context and Wait reports the first error that
// arrived. Cancellation from the parent is expected and reports no error.
type Group struct {
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	drained bool
	nextID  int
	running map[int]string
	wg      sync.WaitGroup

	errMu sync.Mutex
	err   *AppError
}

// NewGroup creates a group whose tasks see a child of parent. parent must be
// non-nil, as for context.WithCancel.
func NewGroup(parent context.Context) *Group {
	ctx, cancel := context.WithCancel(parent)
	return &Group{
		ctx:     ctx,
		cancel:  cancel,
		running: make(map[int]string),
	}
}

// Go spawns task on its own goroutine. Calling Go after Wait has been called
// is an app wiring error and panics naming the task.
func (g *Group) Go(task Task) {
	g.mu.Lock()
	if g.drained {
		g.mu.Unlock()
		panic(fmt.Sprintf("app: Go(%s) called after Wait", taskLabel(task.Name)))
	}
	id := g.nextID
	g.nextID++
	g.running[id] = task.Name
	g.wg.Add(1)
	g.mu.Unlock()

	go func() {
		defer g.wg.Done()
		defer func() {
			g.mu.Lock()
			delete(g.running, id)
			g.mu.Unlock()
		}()
		if err := task.Run(g.ctx); err != nil {
			g.fail(task.Name, err)
		}
	}()
}

// Wait blocks until every spawned task has returned and reports the first
// task error, if any. Cancellation of the group context from the parent is
// not reported as an error.
func (g *Group) Wait() error {
	g.mu.Lock()
	g.drained = true
	g.mu.Unlock()

	g.wg.Wait()

	g.errMu.Lock()
	defer g.errMu.Unlock()
	if g.err == nil {
		return nil
	}
	e := *g.err
	return &e
}

func (g *Group) fail(name string, err error) {
	if g.ctx.Err() != nil {
		return
	}
	g.errMu.Lock()
	if g.err == nil {
		g.err = &AppError{Kind: ErrComponent, Task: name, Message: err.Error()}
	}
	g.errMu.Unlock()
	g.cancel()
}

func (g *Group) remaining() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	names := make([]string, 0, len(g.running))
	for _, name := range g.running {
		names = append(names, taskLabel(name))
	}
	sort.Strings(names)
	return names
}

func taskLabel(name string) string {
	if name == "" {
		return "(unnamed)"
	}
	return name
}

func joinTasks(names []string) string {
	return strings.Join(names, ", ")
}
