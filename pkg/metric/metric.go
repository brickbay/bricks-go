// Package metric provides a small, explicit in-memory metric registry for Go
// apps.
//
// A Registry stores named counters and gauges, optionally labeled, and returns
// deterministic snapshots sorted by metric name and label values. Metric
// attributes are supplied with each Add or Set call; the registry takes no
// configuration. Counters only grow by positive deltas within the signed
// 64-bit range; gauges hold any signed 64-bit value. All state is guarded by
// one lock, so concurrent recording and snapshots are safe.
//
// It uses only the standard library, imports no other brick, and never reads
// the process environment, files, or flags. The accepted behavior is
// specified in ascii/metric/metric.ascii.
package metric

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Kind distinguishes monotonic counters from settable gauges.
type Kind string

const (
	// KindCounter is a metric whose value only grows through positive
	// Add deltas.
	KindCounter Kind = "counter"
	// KindGauge is a metric whose value is set directly.
	KindGauge Kind = "gauge"
)

// String returns the kind name.
func (k Kind) String() string { return string(k) }

// ErrInvalidMetric is wrapped by every recording error returned by Add or
// Set. Use errors.Is to tell a rejected recording apart from a valid one.
var ErrInvalidMetric = errors.New("metric: invalid metric")

// Label is one name/value dimension of a metric series. Label names must be
// non-empty and unique within a call; labels may be passed in any order.
type Label struct {
	Name  string
	Value string
}

// Sample is one metric attribute set captured at snapshot time.
type Sample struct {
	// Name is the metric name.
	Name string

	// Kind is the metric kind, established by the first successful
	// recording.
	Kind Kind

	// Labels are the series labels sorted ascending by label name. The
	// slice shares no backing array with registry state.
	Labels []Label

	// Value is the series value at snapshot time.
	Value int64
}

// Snapshot is an immutable view of every recorded series at one point.
type Snapshot struct {
	// Samples holds every recorded series sorted ascending by metric
	// name, then by label values in label-name order. The slice shares no
	// backing array with registry state.
	Samples []Sample
}

// Registry is a concurrency-safe collection of named counters and gauges.
// Create one with New.
type Registry struct {
	mu      sync.Mutex
	metrics map[string]*metricDef
}

type metricDef struct {
	kind       Kind
	labelNames []string
	series     map[string]*series
}

type series struct {
	values []string
	value  int64
}

// New returns an empty registry. New takes no configuration, clock, callback,
// or other external dependency, and registries created by separate calls
// share no state.
func New() *Registry {
	return &Registry{metrics: make(map[string]*metricDef)}
}

func invalidMetric(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidMetric, field, rule)
}

// Add records a positive delta for the Counter named name.
//
// Inputs are checked in order name, labels, delta. A rejected call returns
// an error wrapping ErrInvalidMetric naming the field and rule and changes
// no state. A name first seen through Add becomes a Counter whose label
// schema is the sorted label names; later calls must use a Counter kind and
// the same label name set. An addition that would exceed the signed 64-bit
// maximum is rejected. Add is safe for concurrent use.
func (r *Registry) Add(name string, delta int64, labels ...Label) error {
	if name == "" {
		return invalidMetric("name", "must not be empty")
	}
	labelNames, values, err := normalizeLabels(labels)
	if err != nil {
		return err
	}
	if delta <= 0 {
		return invalidMetric("delta", "must be positive")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	def, exists := r.metrics[name]
	var current *series
	if exists {
		if def.kind != KindCounter {
			return invalidMetric("kind", "must be counter")
		}
		if !sameNames(def.labelNames, labelNames) {
			return invalidMetric("labels", "must match the metric label names")
		}
		current = def.series[seriesKey(values)]
	}
	var value int64
	if current != nil {
		value = current.value
	}
	if value > math.MaxInt64-delta {
		return invalidMetric("delta", "would overflow")
	}
	if !exists {
		def = &metricDef{
			kind:       KindCounter,
			labelNames: append([]string(nil), labelNames...),
			series:     make(map[string]*series),
		}
		r.metrics[name] = def
	}
	if current == nil {
		def.series[seriesKey(values)] = &series{
			values: append([]string(nil), values...),
			value:  delta,
		}
		return nil
	}
	current.value = value + delta
	return nil
}

// Set stores value for the Gauge named name.
//
// Inputs are checked in order name, labels. A rejected call returns an error
// wrapping ErrInvalidMetric naming the field and rule and changes no state.
// A name first seen through Set becomes a Gauge whose label schema is the
// sorted label names; later calls must use a Gauge kind and the same label
// name set. Any signed 64-bit value is accepted. Set is safe for concurrent
// use.
func (r *Registry) Set(name string, value int64, labels ...Label) error {
	if name == "" {
		return invalidMetric("name", "must not be empty")
	}
	labelNames, values, err := normalizeLabels(labels)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	def, exists := r.metrics[name]
	var current *series
	if exists {
		if def.kind != KindGauge {
			return invalidMetric("kind", "must be gauge")
		}
		if !sameNames(def.labelNames, labelNames) {
			return invalidMetric("labels", "must match the metric label names")
		}
		current = def.series[seriesKey(values)]
	}
	if !exists {
		def = &metricDef{
			kind:       KindGauge,
			labelNames: append([]string(nil), labelNames...),
			series:     make(map[string]*series),
		}
		r.metrics[name] = def
	}
	if current == nil {
		def.series[seriesKey(values)] = &series{
			values: append([]string(nil), values...),
			value:  value,
		}
		return nil
	}
	current.value = value
	return nil
}

// Snapshot returns every recorded series sorted by metric name and label
// values.
//
// Snapshot takes no configuration or timestamp from the caller; a publisher
// can attach its own timestamp if needed. Returned samples and label slices
// share no backing array with registry state or later snapshots. Snapshot is
// safe for concurrent use with Add and Set.
func (r *Registry) Snapshot() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()

	names := make([]string, 0, len(r.metrics))
	for name := range r.metrics {
		names = append(names, name)
	}
	sort.Strings(names)

	samples := make([]Sample, 0)
	for _, name := range names {
		def := r.metrics[name]
		entries := make([]*series, 0, len(def.series))
		for _, entry := range def.series {
			entries = append(entries, entry)
		}
		sort.Slice(entries, func(i, j int) bool {
			return compareValues(entries[i].values, entries[j].values) < 0
		})
		for _, entry := range entries {
			labels := make([]Label, len(def.labelNames))
			for i, labelName := range def.labelNames {
				labels[i] = Label{Name: labelName, Value: entry.values[i]}
			}
			samples = append(samples, Sample{
				Name:   name,
				Kind:   def.kind,
				Labels: labels,
				Value:  entry.value,
			})
		}
	}
	return Snapshot{Samples: samples}
}

func normalizeLabels(labels []Label) ([]string, []string, error) {
	if len(labels) == 0 {
		return nil, nil, nil
	}
	pairs := make([]Label, len(labels))
	copy(pairs, labels)
	for _, label := range pairs {
		if label.Name == "" {
			return nil, nil, invalidMetric("labels", "label name must not be empty")
		}
	}
	seen := make(map[string]struct{}, len(pairs))
	for _, label := range pairs {
		if _, duplicate := seen[label.Name]; duplicate {
			return nil, nil, invalidMetric("labels", "label names must be unique")
		}
		seen[label.Name] = struct{}{}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].Name < pairs[j].Name })
	names := make([]string, len(pairs))
	values := make([]string, len(pairs))
	for i, pair := range pairs {
		names[i] = pair.Name
		values[i] = pair.Value
	}
	return names, values, nil
}

func sameNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func seriesKey(values []string) string {
	var key strings.Builder
	for _, value := range values {
		key.WriteString(strconv.Itoa(len(value)))
		key.WriteByte(':')
		key.WriteString(value)
	}
	return key.String()
}

func compareValues(a, b []string) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	default:
		return 0
	}
}
