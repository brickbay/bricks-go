package main

import (
	"bytes"
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/app"
	"github.com/brickbay/bricks-go/pkg/cache"
	"github.com/brickbay/bricks-go/pkg/cfg"
	"github.com/brickbay/bricks-go/pkg/circuit"
	"github.com/brickbay/bricks-go/pkg/cli"
	"github.com/brickbay/bricks-go/pkg/health"
	"github.com/brickbay/bricks-go/pkg/log"
	"github.com/brickbay/bricks-go/pkg/metric"
	"github.com/brickbay/bricks-go/pkg/ratelimit"
	"github.com/brickbay/bricks-go/pkg/retry"
)

type manualClock struct {
	now time.Time
}

func (c *manualClock) Now() time.Time { return c.now }

func (c *manualClock) Advance(d time.Duration) { c.now = c.now.Add(d) }

func testRegistry(t *testing.T) *metric.Registry {
	t.Helper()
	return metric.New()
}

func sampleValue(t *testing.T, snapshot metric.Snapshot, name string, labels ...metric.Label) int64 {
	t.Helper()
	want := append([]metric.Label(nil), labels...)
	sort.Slice(want, func(i, j int) bool { return want[i].Name < want[j].Name })
	for _, sample := range snapshot.Samples {
		if sample.Name != name || len(sample.Labels) != len(want) {
			continue
		}
		match := true
		for i := range want {
			if sample.Labels[i] != want[i] {
				match = false
				break
			}
		}
		if match {
			return sample.Value
		}
	}
	t.Fatalf("sample %s%+v not found in %+v", name, want, snapshot.Samples)
	return 0
}

type measuredChecker struct {
	name    string
	next    health.Checker
	metrics *metric.Registry
}

func (c measuredChecker) Check(ctx context.Context) error {
	err := c.next.Check(ctx)
	label := metric.Label{Name: "check", Value: c.name}
	if addErr := c.metrics.Add("health_checks_total", 1, label); addErr != nil {
		return addErr
	}
	if err != nil {
		if addErr := c.metrics.Add("health_check_failures_total", 1, label); addErr != nil {
			return addErr
		}
	}
	return err
}

func TestMetricIntegratesWithHealth(t *testing.T) {
	metrics := testRegistry(t)
	checks, err := health.New(health.Policy{})
	if err != nil {
		t.Fatalf("health.New failed: %v", err)
	}
	if err := checks.Register("storage", measuredChecker{
		name:    "storage",
		next:    health.CheckFunc(func(context.Context) error { return nil }),
		metrics: metrics,
	}); err != nil {
		t.Fatalf("Register storage failed: %v", err)
	}
	if err := checks.Register("upstream", measuredChecker{
		name:    "upstream",
		next:    health.CheckFunc(func(context.Context) error { return errors.New("down") }),
		metrics: metrics,
	}); err != nil {
		t.Fatalf("Register upstream failed: %v", err)
	}
	report := checks.Check(context.Background())
	if report.Status != health.StatusUnhealthy {
		t.Fatalf("status = %s, want unhealthy", report.Status)
	}
	snapshot := metrics.Snapshot()
	if got := sampleValue(t, snapshot, "health_checks_total", metric.Label{Name: "check", Value: "storage"}); got != 1 {
		t.Errorf("storage checks = %d, want 1", got)
	}
	if got := sampleValue(t, snapshot, "health_checks_total", metric.Label{Name: "check", Value: "upstream"}); got != 1 {
		t.Errorf("upstream checks = %d, want 1", got)
	}
	if got := sampleValue(t, snapshot, "health_check_failures_total", metric.Label{Name: "check", Value: "upstream"}); got != 1 {
		t.Errorf("upstream failures = %d, want 1", got)
	}
}
func TestMetricIntegratesWithRetry(t *testing.T) {
	metrics := testRegistry(t)
	transient := errors.New("temporary")
	attempts := 0
	err := retry.Do(context.Background(), retry.Policy{MaxAttempts: 3}, func(context.Context) error {
		attempts++
		var failure error
		if attempts < 3 {
			failure = transient
		}
		if addErr := metrics.Add("retry_attempts_total", 1); addErr != nil {
			return addErr
		}
		if failure != nil {
			if addErr := metrics.Add("retry_failures_total", 1); addErr != nil {
				return addErr
			}
		}
		return failure
	})
	if err != nil {
		t.Fatalf("retry.Do failed: %v", err)
	}
	snapshot := metrics.Snapshot()
	if got := sampleValue(t, snapshot, "retry_attempts_total"); got != 3 {
		t.Errorf("attempts = %d, want 3", got)
	}
	if got := sampleValue(t, snapshot, "retry_failures_total"); got != 2 {
		t.Errorf("failures = %d, want 2", got)
	}
}

func TestMetricIntegratesWithCircuit(t *testing.T) {
	metrics := testRegistry(t)
	breaker, err := circuit.New(circuit.Policy{
		FailureThreshold: 1,
		OpenTimeout:      time.Minute,
		Clock:            &manualClock{now: time.Unix(0, 0)},
	})
	if err != nil {
		t.Fatalf("circuit.New failed: %v", err)
	}
	call := func(operation func() error) error {
		err := breaker.Do(operation)
		if addErr := metrics.Add("circuit_calls_total", 1); addErr != nil {
			return addErr
		}
		if errors.Is(err, circuit.ErrOpen) {
			if addErr := metrics.Add("circuit_rejections_total", 1); addErr != nil {
				return addErr
			}
		}
		return err
	}
	if err := call(func() error { return errors.New("boom") }); err == nil {
		t.Fatal("first call succeeded, want failure")
	}
	if err := call(func() error { return nil }); !errors.Is(err, circuit.ErrOpen) {
		t.Fatalf("second call error = %v, want ErrOpen", err)
	}
	snapshot := metrics.Snapshot()
	if got := sampleValue(t, snapshot, "circuit_calls_total"); got != 2 {
		t.Errorf("calls = %d, want 2", got)
	}
	if got := sampleValue(t, snapshot, "circuit_rejections_total"); got != 1 {
		t.Errorf("rejections = %d, want 1", got)
	}
}

func TestMetricIntegratesWithRatelimit(t *testing.T) {
	metrics := testRegistry(t)
	limiter, err := ratelimit.New(ratelimit.Policy{
		Limit:    1,
		Interval: time.Minute,
		Burst:    1,
		Clock:    &manualClock{now: time.Unix(0, 0)},
	})
	if err != nil {
		t.Fatalf("ratelimit.New failed: %v", err)
	}
	record := func() bool {
		allowed := limiter.Allow()
		if allowed {
			_ = metrics.Add("ratelimit_allowed_total", 1)
		} else {
			_ = metrics.Add("ratelimit_denied_total", 1)
		}
		return allowed
	}
	if !record() {
		t.Fatal("first Allow denied, want allowed")
	}
	if record() {
		t.Fatal("second Allow admitted, want denied")
	}
	snapshot := metrics.Snapshot()
	if got := sampleValue(t, snapshot, "ratelimit_allowed_total"); got != 1 {
		t.Errorf("allowed = %d, want 1", got)
	}
	if got := sampleValue(t, snapshot, "ratelimit_denied_total"); got != 1 {
		t.Errorf("denied = %d, want 1", got)
	}
}

func TestMetricIntegratesWithCache(t *testing.T) {
	metrics := testRegistry(t)
	c, err := cache.New(cache.Policy{})
	if err != nil {
		t.Fatalf("cache.New failed: %v", err)
	}
	get := func(key string) (string, bool) {
		value, found := c.Get(key)
		_ = metrics.Add("cache_gets_total", 1)
		if found {
			_ = metrics.Add("cache_hits_total", 1)
		} else {
			_ = metrics.Add("cache_misses_total", 1)
		}
		return value, found
	}
	c.Set("alpha", "1")
	if value, found := get("alpha"); !found || value != "1" {
		t.Fatalf("get alpha = %q, %v, want 1, true", value, found)
	}
	if _, found := get("beta"); found {
		t.Fatal("get beta found, want miss")
	}
	snapshot := metrics.Snapshot()
	if got := sampleValue(t, snapshot, "cache_gets_total"); got != 2 {
		t.Errorf("gets = %d, want 2", got)
	}
	if got := sampleValue(t, snapshot, "cache_hits_total"); got != 1 {
		t.Errorf("hits = %d, want 1", got)
	}
	if got := sampleValue(t, snapshot, "cache_misses_total"); got != 1 {
		t.Errorf("misses = %d, want 1", got)
	}
}

func TestMetricIntegratesWithCfg(t *testing.T) {
	conf := cfg.New(cfg.Defaults(map[string]string{
		"metric.queue_depth": "7",
	}))
	depth, err := conf.Int("metric.queue_depth")
	if err != nil {
		t.Fatalf("cfg.Int failed: %v", err)
	}
	metrics := testRegistry(t)
	if err := metrics.Set("queue_depth", int64(depth)); err != nil {
		t.Fatalf("Set failed: %v", err)
	}
	if got := sampleValue(t, metrics.Snapshot(), "queue_depth"); got != 7 {
		t.Fatalf("queue_depth = %d, want 7 from cfg", got)
	}
}

func TestMetricIntegratesWithLog(t *testing.T) {
	metrics := testRegistry(t)
	if err := metrics.Add("hits", 3); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	var output bytes.Buffer
	logger := log.New(log.Options{Output: &output})
	snapshot := metrics.Snapshot()
	logger.Info("metrics", log.Int("hits", int(snapshot.Samples[0].Value)))
	if got := output.String(); !strings.Contains(got, "hits=3") {
		t.Fatalf("log output = %q, want hits=3", got)
	}
}

func TestMetricIntegratesWithApp(t *testing.T) {
	metrics := testRegistry(t)
	group := app.NewGroup(context.Background())
	group.Go(app.Task{Name: "worker", Run: func(context.Context) error {
		if err := metrics.Add("tasks_total", 1); err != nil {
			return err
		}
		metrics.Set("running", 0)
		return nil
	}})
	if err := group.Wait(); err != nil {
		t.Fatalf("group.Wait failed: %v", err)
	}
	snapshot := metrics.Snapshot()
	if got := sampleValue(t, snapshot, "tasks_total"); got != 1 {
		t.Errorf("tasks_total = %d, want 1", got)
	}
	if got := sampleValue(t, snapshot, "running"); got != 0 {
		t.Errorf("running = %d, want 0", got)
	}
}

func TestMetricIntegratesWithCli(t *testing.T) {
	var in struct {
		Name string `cli:"name" default:"hits"`
	}
	var snapshot metric.Snapshot
	var stderr bytes.Buffer
	app := cli.App{
		Name:   "metricdemo",
		Inputs: &in,
		Stderr: &stderr,
		Run: func(context.Context, cli.Args) error {
			metrics := metric.New()
			if err := metrics.Add(in.Name, 1); err != nil {
				return err
			}
			snapshot = metrics.Snapshot()
			return nil
		},
	}
	if code := app.Execute(context.Background(), []string{"--name", "requests"}); code != 0 {
		t.Fatalf("Execute exit code = %d, stderr = %q", code, stderr.String())
	}
	if got := sampleValue(t, snapshot, "requests"); got != 1 {
		t.Fatalf("requests = %d, want 1 from cli name", got)
	}
}
