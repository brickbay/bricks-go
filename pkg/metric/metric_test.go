package metric_test

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/brickbay/bricks-go/pkg/metric"
)

func mustRegistry(t *testing.T) *metric.Registry {
	t.Helper()
	return metric.New()
}

func mustAdd(t *testing.T, r *metric.Registry, name string, delta int64, labels ...metric.Label) {
	t.Helper()
	if err := r.Add(name, delta, labels...); err != nil {
		t.Fatalf("Add(%q, %d, %+v) failed: %v", name, delta, labels, err)
	}
}

func mustSet(t *testing.T, r *metric.Registry, name string, value int64, labels ...metric.Label) {
	t.Helper()
	if err := r.Set(name, value, labels...); err != nil {
		t.Fatalf("Set(%q, %d, %+v) failed: %v", name, value, labels, err)
	}
}

func assertInvalidMetric(t *testing.T, err error, field, rule string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with field %q rule %q, got nil", field, rule)
	}
	if !errors.Is(err, metric.ErrInvalidMetric) {
		t.Errorf("error %v does not wrap ErrInvalidMetric", err)
	}
	if !strings.Contains(err.Error(), field) {
		t.Errorf("error %q does not name field %q", err.Error(), field)
	}
	if !strings.Contains(err.Error(), rule) {
		t.Errorf("error %q does not name rule %q", err.Error(), rule)
	}
}

func TestNewReturnsIndependentRegistries(t *testing.T) {
	first := metric.New()
	second := metric.New()
	if first == nil || second == nil {
		t.Fatal("New returned nil registry")
	}

	mustAdd(t, first, "hits", 1)
	if got := second.Snapshot().Samples; len(got) != 0 {
		t.Fatalf("second registry has %d samples after writing only to first", len(got))
	}
	if got := len(first.Snapshot().Samples); got != 1 {
		t.Fatalf("first registry has %d samples, want 1", got)
	}
}

func TestAddInputValidation(t *testing.T) {
	cases := []struct {
		name   string
		nameIn string
		delta  int64
		labels []metric.Label
		field  string
		rule   string
	}{
		{
			name:   "empty name",
			nameIn: "",
			delta:  1,
			field:  "name",
			rule:   "must not be empty",
		},
		{
			name:   "empty label name",
			nameIn: "hits",
			delta:  1,
			labels: []metric.Label{{Name: "", Value: "a"}},
			field:  "labels",
			rule:   "label name must not be empty",
		},
		{
			name:   "duplicate label name",
			nameIn: "hits",
			delta:  1,
			labels: []metric.Label{{Name: "zone", Value: "a"}, {Name: "zone", Value: "b"}},
			field:  "labels",
			rule:   "label names must be unique",
		},
		{
			name:   "zero delta",
			nameIn: "hits",
			delta:  0,
			field:  "delta",
			rule:   "must be positive",
		},
		{
			name:   "negative delta",
			nameIn: "hits",
			delta:  -1,
			field:  "delta",
			rule:   "must be positive",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := mustRegistry(t)
			err := r.Add(tc.nameIn, tc.delta, tc.labels...)
			assertInvalidMetric(t, err, tc.field, tc.rule)
			if got := r.Snapshot().Samples; len(got) != 0 {
				t.Fatalf("rejected Add changed state: %+v", got)
			}
		})
	}
}

func TestAddInputCheckOrder(t *testing.T) {
	r := mustRegistry(t)

	err := r.Add("", 0, metric.Label{Name: "", Value: "a"})
	assertInvalidMetric(t, err, "name", "must not be empty")

	err = r.Add("hits", 0, metric.Label{Name: "", Value: "a"})
	assertInvalidMetric(t, err, "labels", "label name must not be empty")

	err = r.Add("hits", 0, metric.Label{Name: "zone", Value: "a"}, metric.Label{Name: "zone", Value: "b"})
	assertInvalidMetric(t, err, "labels", "label names must be unique")

	err = r.Add("hits", 0)
	assertInvalidMetric(t, err, "delta", "must be positive")
}

func TestSetInputValidation(t *testing.T) {
	cases := []struct {
		name   string
		nameIn string
		labels []metric.Label
		field  string
		rule   string
	}{
		{
			name:   "empty name",
			nameIn: "",
			field:  "name",
			rule:   "must not be empty",
		},
		{
			name:   "empty label name",
			nameIn: "depth",
			labels: []metric.Label{{Name: "", Value: "a"}},
			field:  "labels",
			rule:   "label name must not be empty",
		},
		{
			name:   "duplicate label name",
			nameIn: "depth",
			labels: []metric.Label{{Name: "worker", Value: "a"}, {Name: "worker", Value: "b"}},
			field:  "labels",
			rule:   "label names must be unique",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := mustRegistry(t)
			err := r.Set(tc.nameIn, 1, tc.labels...)
			assertInvalidMetric(t, err, tc.field, tc.rule)
			if got := r.Snapshot().Samples; len(got) != 0 {
				t.Fatalf("rejected Set changed state: %+v", got)
			}
		})
	}

	r := mustRegistry(t)
	mustSet(t, r, "depth", 0)
	mustSet(t, r, "depth", -5)
	mustSet(t, r, "depth", math.MinInt64)
	mustSet(t, r, "depth", math.MaxInt64)
	snapshot := r.Snapshot()
	if len(snapshot.Samples) != 1 || snapshot.Samples[0].Value != math.MaxInt64 {
		t.Fatalf("unexpected gauge snapshot: %+v", snapshot.Samples)
	}
}

func TestKindsAndSchemas(t *testing.T) {
	r := mustRegistry(t)

	mustAdd(t, r, "requests", 2)
	err := r.Set("requests", 9)
	assertInvalidMetric(t, err, "kind", "must be gauge")
	mustAdd(t, r, "requests", 3)

	mustSet(t, r, "workers", 4)
	err = r.Add("workers", 1)
	assertInvalidMetric(t, err, "kind", "must be counter")
	mustSet(t, r, "workers", 6)

	snapshot := r.Snapshot()
	if len(snapshot.Samples) != 2 {
		t.Fatalf("got %d samples, want 2: %+v", len(snapshot.Samples), snapshot.Samples)
	}
	if snapshot.Samples[0].Name != "requests" || snapshot.Samples[0].Value != 5 {
		t.Errorf("requests sample = %+v, want value 5", snapshot.Samples[0])
	}
	if snapshot.Samples[1].Name != "workers" || snapshot.Samples[1].Value != 6 {
		t.Errorf("workers sample = %+v, want value 6", snapshot.Samples[1])
	}
}

func TestLabelOrderAndSchemaMismatch(t *testing.T) {
	r := mustRegistry(t)
	mustAdd(t, r, "hits", 1, metric.Label{Name: "zone", Value: "a"}, metric.Label{Name: "path", Value: "/x"})
	mustAdd(t, r, "hits", 1, metric.Label{Name: "path", Value: "/x"}, metric.Label{Name: "zone", Value: "a"})

	snapshot := r.Snapshot()
	if len(snapshot.Samples) != 1 {
		t.Fatalf("got %d samples, want 1: %+v", len(snapshot.Samples), snapshot.Samples)
	}
	sample := snapshot.Samples[0]
	if sample.Value != 2 {
		t.Errorf("value = %d, want 2", sample.Value)
	}
	wantLabels := []metric.Label{{Name: "path", Value: "/x"}, {Name: "zone", Value: "a"}}
	if !reflect.DeepEqual(sample.Labels, wantLabels) {
		t.Errorf("labels = %+v, want %+v", sample.Labels, wantLabels)
	}

	before := r.Snapshot()
	err := r.Add("hits", 1, metric.Label{Name: "region", Value: "eu"})
	assertInvalidMetric(t, err, "labels", "must match the metric label names")
	err = r.Set("hits", 5)
	assertInvalidMetric(t, err, "kind", "must be gauge")
	err = r.Add("hits", 1, metric.Label{Name: "zone", Value: "a"})
	assertInvalidMetric(t, err, "labels", "must match the metric label names")
	if after := r.Snapshot(); !reflect.DeepEqual(before, after) {
		t.Errorf("rejected calls changed state: before %+v after %+v", before, after)
	}

	g := mustRegistry(t)
	mustSet(t, g, "workers", 1, metric.Label{Name: "zone", Value: "a"})
	err = g.Set("workers", 2, metric.Label{Name: "region", Value: "eu"})
	assertInvalidMetric(t, err, "labels", "must match the metric label names")
}

func TestKindConflictCheckedBeforeSchemaConflict(t *testing.T) {
	r := mustRegistry(t)
	mustSet(t, r, "workers", 1, metric.Label{Name: "zone", Value: "a"})

	err := r.Add("workers", 1, metric.Label{Name: "region", Value: "eu"})
	assertInvalidMetric(t, err, "kind", "must be counter")

	err = r.Set("workers", 2, metric.Label{Name: "region", Value: "eu"})
	assertInvalidMetric(t, err, "labels", "must match the metric label names")
}

func TestManySeriesAllowed(t *testing.T) {
	r := mustRegistry(t)
	for i := 0; i < 20; i++ {
		mustAdd(t, r, "hits", 1, metric.Label{Name: "zone", Value: string(rune('a' + i))})
	}
	if got := len(r.Snapshot().Samples); got != 20 {
		t.Fatalf("got %d samples, want 20", got)
	}
}

func TestCounterOverflow(t *testing.T) {
	r := mustRegistry(t)
	mustAdd(t, r, "bytes", math.MaxInt64)

	err := r.Add("bytes", 1)
	assertInvalidMetric(t, err, "delta", "would overflow")
	snapshot := r.Snapshot()
	if snapshot.Samples[0].Value != math.MaxInt64 {
		t.Fatalf("value = %d, want MaxInt64", snapshot.Samples[0].Value)
	}

	exact := mustRegistry(t)
	mustAdd(t, exact, "bytes", math.MaxInt64-1)
	mustAdd(t, exact, "bytes", 1)
	err = exact.Add("bytes", 1)
	assertInvalidMetric(t, err, "delta", "would overflow")
	if got := exact.Snapshot().Samples[0].Value; got != math.MaxInt64 {
		t.Fatalf("value = %d, want MaxInt64", got)
	}
}

func TestSnapshotOrdering(t *testing.T) {
	r := mustRegistry(t)

	mustAdd(t, r, "b", 1, metric.Label{Name: "zone", Value: "z"})
	mustAdd(t, r, "b", 1, metric.Label{Name: "zone", Value: "a"})
	mustSet(t, r, "a", -3)
	mustSet(t, r, "g", 2, metric.Label{Name: "path", Value: "/x"}, metric.Label{Name: "zone", Value: "a"})
	mustSet(t, r, "g", 7, metric.Label{Name: "path", Value: "/x"}, metric.Label{Name: "zone", Value: "b"})

	first := r.Snapshot()
	want := []metric.Sample{
		{Name: "a", Kind: metric.KindGauge, Labels: []metric.Label{}, Value: -3},
		{Name: "b", Kind: metric.KindCounter, Labels: []metric.Label{{Name: "zone", Value: "a"}}, Value: 1},
		{Name: "b", Kind: metric.KindCounter, Labels: []metric.Label{{Name: "zone", Value: "z"}}, Value: 1},
		{
			Name: "g",
			Kind: metric.KindGauge,
			Labels: []metric.Label{
				{Name: "path", Value: "/x"},
				{Name: "zone", Value: "a"},
			},
			Value: 2,
		},
		{
			Name: "g",
			Kind: metric.KindGauge,
			Labels: []metric.Label{
				{Name: "path", Value: "/x"},
				{Name: "zone", Value: "b"},
			},
			Value: 7,
		},
	}
	if !reflect.DeepEqual(first.Samples, want) {
		t.Fatalf("samples = %+v, want %+v", first.Samples, want)
	}

	second := r.Snapshot()
	if !reflect.DeepEqual(second, first) {
		t.Fatalf("second snapshot = %+v, want %+v", second, first)
	}
}

func TestSnapshotEmptyAndCopyIsolation(t *testing.T) {
	r := mustRegistry(t)
	empty := r.Snapshot()
	if len(empty.Samples) != 0 {
		t.Fatalf("empty registry snapshot has %d samples", len(empty.Samples))
	}

	mustAdd(t, r, "hits", 1, metric.Label{Name: "zone", Value: "a"})
	before := r.Snapshot()
	before.Samples[0].Labels[0].Value = "mutated"
	before.Samples[0].Value = 99
	before.Samples[0].Name = "mutated"
	before.Samples = append(before.Samples, metric.Sample{Name: "extra"})

	after := r.Snapshot()
	want := []metric.Sample{{
		Name:   "hits",
		Kind:   metric.KindCounter,
		Labels: []metric.Label{{Name: "zone", Value: "a"}},
		Value:  1,
	}}
	if !reflect.DeepEqual(after.Samples, want) {
		t.Fatalf("snapshot mutation leaked into registry: %+v", after.Samples)
	}
}

func TestConcurrentRecordingAndSnapshots(t *testing.T) {
	r := mustRegistry(t)
	const (
		goroutines = 16
		increments = 200
	)
	var wg sync.WaitGroup
	errs := make(chan error, goroutines*3)
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			label := metric.Label{Name: "worker", Value: string(rune('a' + id))}
			for i := 0; i < increments; i++ {
				if err := r.Add("work", 1, label); err != nil {
					errs <- err
					return
				}
				if err := r.Set("depth", int64(i), label); err != nil {
					errs <- err
					return
				}
			}
		}(g)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < increments; i++ {
				_ = r.Snapshot()
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent recording failed: %v", err)
	}

	snapshot := r.Snapshot()
	total := int64(0)
	count := 0
	for _, sample := range snapshot.Samples {
		if sample.Name == "work" {
			count++
			if sample.Value != increments {
				t.Errorf("work sample %+v value = %d, want %d", sample, sample.Value, increments)
			}
			total += sample.Value
		}
	}
	if count != goroutines {
		t.Fatalf("got %d work series, want %d", count, goroutines)
	}
	if total != goroutines*increments {
		t.Fatalf("total increments = %d, want %d", total, goroutines*increments)
	}
}

func TestConcurrentCounterSameSeries(t *testing.T) {
	r := mustRegistry(t)
	const (
		goroutines = 24
		increments = 25
	)
	var wg sync.WaitGroup
	errs := make(chan error, goroutines*increments)
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < increments; i++ {
				if err := r.Add("hits", 1); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Add failed: %v", err)
	}
	snapshot := r.Snapshot()
	if len(snapshot.Samples) != 1 {
		t.Fatalf("got %d samples, want 1: %+v", len(snapshot.Samples), snapshot.Samples)
	}
	if got, want := snapshot.Samples[0].Value, int64(goroutines*increments); got != want {
		t.Fatalf("hits = %d, want %d", got, want)
	}
}

func TestConcurrentKindConflict(t *testing.T) {
	for iteration := 0; iteration < 100; iteration++ {
		r := mustRegistry(t)
		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			faults  []error
			success int
		)
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			err := r.Add("workers", 1)
			mu.Lock()
			if err != nil {
				faults = append(faults, err)
			} else {
				success++
			}
			mu.Unlock()
		}()
		go func() {
			defer wg.Done()
			<-start
			err := r.Set("workers", 1)
			mu.Lock()
			if err != nil {
				faults = append(faults, err)
			} else {
				success++
			}
			mu.Unlock()
		}()
		close(start)
		wg.Wait()
		if success != 1 {
			t.Fatalf("iteration %d: %d successful recordings, want 1", iteration, success)
		}
		if len(faults) != 1 {
			t.Fatalf("iteration %d: %d faults, want 1", iteration, len(faults))
		}
		assertInvalidMetric(t, faults[0], "kind", "must be ")
		snapshot := r.Snapshot()
		if len(snapshot.Samples) != 1 || snapshot.Samples[0].Value != 1 {
			t.Fatalf("iteration %d: snapshot = %+v, want one sample with value 1", iteration, snapshot.Samples)
		}
	}
}
