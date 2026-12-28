package cache_test

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brickbay/bricks-go/pkg/cache"
)

type fakeClock struct {
	mu          sync.Mutex
	now         time.Time
	calls       int
	shouldPanic bool
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Unix(0, 0)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.shouldPanic {
		panic("clock boom")
	}
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *fakeClock) Calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func (c *fakeClock) SetPanic(v bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.shouldPanic = v
}

func mustNew(t *testing.T, policy cache.Policy) *cache.Cache {
	t.Helper()
	c, err := cache.New(policy)
	if err != nil {
		t.Fatalf("New returned %v, want nil", err)
	}
	return c
}

func TestZeroPolicyUnboundedNoExpiry(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{Clock: clock})
	for _, key := range []string{"a", "b", "c"} {
		c.Set(key, key+"-value")
	}
	if got := c.Len(); got != 3 {
		t.Fatalf("Len = %d, want 3", got)
	}
	clock.Advance(24 * time.Hour)
	if got, ok := c.Get("b"); !ok || got != "b-value" {
		t.Fatalf("Get(b) = %q, %v, want b-value, true", got, ok)
	}
	if got := clock.Calls(); got != 0 {
		t.Fatalf("clock calls = %d, want 0 with unbounded zero TTL", got)
	}
}

func TestNewInvalidPolicy(t *testing.T) {
	tests := []struct {
		name  string
		field string
		build func(*cache.Policy)
	}{
		{"negative capacity", "capacity", func(p *cache.Policy) { p.Capacity = -1 }},
		{"negative ttl", "ttl", func(p *cache.Policy) { p.TTL = -time.Nanosecond }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			clock := newFakeClock()
			var policy cache.Policy
			test.build(&policy)
			policy.Clock = clock
			c, err := cache.New(policy)
			if c != nil {
				t.Fatalf("New returned cache %v, want nil", c)
			}
			if !errors.Is(err, cache.ErrInvalidPolicy) {
				t.Fatalf("New error = %v, want wrapping ErrInvalidPolicy", err)
			}
			if !strings.Contains(err.Error(), test.field) {
				t.Fatalf("New error %q does not name field %q", err.Error(), test.field)
			}
			if clock.Calls() != 0 {
				t.Fatalf("clock calls = %d, want 0", clock.Calls())
			}
		})
	}
}

func TestValidationChecksFieldsInOrder(t *testing.T) {
	_, err := cache.New(cache.Policy{
		Capacity: -1,
		TTL:      -time.Second,
	})
	if !errors.Is(err, cache.ErrInvalidPolicy) {
		t.Fatalf("New error = %v, want wrapping ErrInvalidPolicy", err)
	}
	if !strings.Contains(err.Error(), "capacity") {
		t.Fatalf("New error %q does not report capacity first", err.Error())
	}
	if strings.Contains(err.Error(), "ttl") {
		t.Fatalf("New error %q reports more than the first rejected field", err.Error())
	}
}

func TestNewDoesNotCallClockAndCachesShareNoState(t *testing.T) {
	clock := newFakeClock()
	policy := cache.Policy{Capacity: 1, TTL: time.Minute, Clock: clock}
	first := mustNew(t, policy)
	second := mustNew(t, policy)
	if clock.Calls() != 0 {
		t.Fatalf("clock calls after New = %d, want 0", clock.Calls())
	}
	first.Set("a", "1")
	if got, ok := second.Get("a"); ok || got != "" {
		t.Fatalf("second cache saw first cache entry: %q, %v", got, ok)
	}
}

func TestZeroTTLOperationsDoNotConsultClock(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{Capacity: 2, TTL: 0, Clock: clock})
	c.Set("a", "1")
	if got, ok := c.Get("a"); !ok || got != "1" {
		t.Fatalf("Get(a) = %q, %v, want 1, true", got, ok)
	}
	if got, ok := c.Get("missing"); ok || got != "" {
		t.Fatalf("Get(missing) = %q, %v, want empty, false", got, ok)
	}
	if !c.Delete("a") {
		t.Fatalf("Delete(a) = false, want true")
	}
	if c.Delete("a") {
		t.Fatalf("Delete(a) second = true, want false")
	}
	if got := c.Len(); got != 0 {
		t.Fatalf("Len = %d, want 0", got)
	}
	if got := clock.Calls(); got != 0 {
		t.Fatalf("clock calls = %d, want 0 when ttl is 0", got)
	}
}

func TestGetMissDoesNotConsultClock(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{TTL: time.Second, Clock: clock})
	if got, ok := c.Get("missing"); ok || got != "" {
		t.Fatalf("Get(missing) = %q, %v, want empty, false", got, ok)
	}
	if got := clock.Calls(); got != 0 {
		t.Fatalf("clock calls = %d, want 0 on a miss", got)
	}
}

func TestTTLBoundaryExpiresEntry(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{TTL: 10 * time.Second, Clock: clock})
	c.Set("a", "1")
	if got := clock.Calls(); got != 1 {
		t.Fatalf("clock calls after Set = %d, want 1", got)
	}
	clock.Advance(9 * time.Second)
	if got, ok := c.Get("a"); !ok || got != "1" {
		t.Fatalf("Get(a) at t0+9s = %q, %v, want 1, true", got, ok)
	}
	clock.Advance(time.Second)
	if got, ok := c.Get("a"); ok || got != "" {
		t.Fatalf("Get(a) at t0+10s = %q, %v, want empty, false", got, ok)
	}
	if got := c.Len(); got != 0 {
		t.Fatalf("Len after expiry = %d, want 0", got)
	}
}

func TestSetRefreshesTTLAndRecency(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{Capacity: 2, TTL: 10 * time.Second, Clock: clock})
	c.Set("a", "1")
	c.Set("b", "2")
	clock.Advance(6 * time.Second)
	c.Set("a", "updated")
	clock.Advance(4 * time.Second)
	if got, ok := c.Get("a"); !ok || got != "updated" {
		t.Fatalf("Get(a) = %q, %v, want updated, true", got, ok)
	}
	if got, ok := c.Get("b"); ok || got != "" {
		t.Fatalf("Get(b) = %q, %v, want empty, false (expired)", got, ok)
	}
}

func TestLRUEviction(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{Capacity: 2, Clock: clock})
	c.Set("a", "1")
	c.Set("b", "2")
	if got, ok := c.Get("a"); !ok || got != "1" {
		t.Fatalf("Get(a) = %q, %v, want 1, true", got, ok)
	}
	c.Set("c", "3")
	if got, ok := c.Get("b"); ok || got != "" {
		t.Fatalf("Get(b) = %q, %v, want empty, false (evicted)", got, ok)
	}
	if got, ok := c.Get("a"); !ok || got != "1" {
		t.Fatalf("Get(a) = %q, %v, want 1, true", got, ok)
	}
	if got, ok := c.Get("c"); !ok || got != "3" {
		t.Fatalf("Get(c) = %q, %v, want 3, true", got, ok)
	}
	if got := c.Len(); got != 2 {
		t.Fatalf("Len = %d, want 2", got)
	}
	if got := clock.Calls(); got != 0 {
		t.Fatalf("clock calls = %d, want 0 when ttl is 0", got)
	}
}

func TestExpiredEntriesPurgedBeforeEviction(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{Capacity: 2, TTL: 10 * time.Second, Clock: clock})
	c.Set("a", "1")
	clock.Advance(5 * time.Second)
	c.Set("b", "2")
	clock.Advance(4 * time.Second)
	if got, ok := c.Get("a"); !ok || got != "1" {
		t.Fatalf("Get(a) at t0+9s = %q, %v, want 1, true", got, ok)
	}
	clock.Advance(time.Second)
	c.Set("c", "3")
	if got, ok := c.Get("a"); ok || got != "" {
		t.Fatalf("Get(a) at t0+10s = %q, %v, want empty, false (expired)", got, ok)
	}
	if got, ok := c.Get("b"); !ok || got != "2" {
		t.Fatalf("Get(b) = %q, %v, want 2, true (live entry kept)", got, ok)
	}
	if got, ok := c.Get("c"); !ok || got != "3" {
		t.Fatalf("Get(c) = %q, %v, want 3, true", got, ok)
	}
	if got := c.Len(); got != 2 {
		t.Fatalf("Len = %d, want 2", got)
	}
}

func TestDeleteLiveAndExpired(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{TTL: 10 * time.Second, Clock: clock})
	if c.Delete("missing") {
		t.Fatalf("Delete(missing) = true, want false")
	}
	if got := clock.Calls(); got != 0 {
		t.Fatalf("clock calls after missing Delete = %d, want 0", got)
	}
	c.Set("a", "1")
	if !c.Delete("a") {
		t.Fatalf("Delete(a) = false, want true")
	}
	if got, ok := c.Get("a"); ok || got != "" {
		t.Fatalf("Get(a) after Delete = %q, %v, want empty, false", got, ok)
	}
	c.Set("b", "2")
	clock.Advance(10 * time.Second)
	callsBefore := clock.Calls()
	if c.Delete("b") {
		t.Fatalf("Delete(expired b) = true, want false")
	}
	if got := clock.Calls() - callsBefore; got != 1 {
		t.Fatalf("clock calls for expired Delete = %d, want 1", got)
	}
	if got := c.Len(); got != 0 {
		t.Fatalf("Len after expired Delete = %d, want 0", got)
	}
}

func TestLenPurgesExpiredEntries(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{TTL: 10 * time.Second, Clock: clock})
	if got := c.Len(); got != 0 {
		t.Fatalf("Len on empty cache = %d, want 0", got)
	}
	if got := clock.Calls(); got != 1 {
		t.Fatalf("clock calls from Len on empty cache = %d, want 1", got)
	}
	c.Set("a", "1")
	clock.Advance(5 * time.Second)
	c.Set("b", "2")
	clock.Advance(5 * time.Second)
	if got := c.Len(); got != 1 {
		t.Fatalf("Len at t0+10s = %d, want 1", got)
	}
	if got, ok := c.Get("b"); !ok || got != "2" {
		t.Fatalf("Get(b) = %q, %v, want 2, true", got, ok)
	}
}

func TestClockConsultationCounts(t *testing.T) {
	tests := []struct {
		name string
		ttl  time.Duration
		run  func(t *testing.T, c *cache.Cache, clock *fakeClock)
		want int
	}{
		{
			name: "set with ttl",
			ttl:  time.Minute,
			run:  func(_ *testing.T, c *cache.Cache, _ *fakeClock) { c.Set("a", "1") },
			want: 1,
		},
		{
			name: "set without ttl",
			ttl:  0,
			run:  func(_ *testing.T, c *cache.Cache, _ *fakeClock) { c.Set("a", "1") },
			want: 0,
		},
		{
			name: "get hit with ttl",
			ttl:  time.Minute,
			run: func(_ *testing.T, c *cache.Cache, _ *fakeClock) {
				c.Set("a", "1")
				c.Get("a")
			},
			want: 2,
		},
		{
			name: "get miss with ttl",
			ttl:  time.Minute,
			run:  func(_ *testing.T, c *cache.Cache, _ *fakeClock) { c.Get("missing") },
			want: 0,
		},
		{
			name: "delete hit with ttl",
			ttl:  time.Minute,
			run: func(_ *testing.T, c *cache.Cache, _ *fakeClock) {
				c.Set("a", "1")
				c.Delete("a")
			},
			want: 2,
		},
		{
			name: "delete miss with ttl",
			ttl:  time.Minute,
			run:  func(_ *testing.T, c *cache.Cache, _ *fakeClock) { c.Delete("missing") },
			want: 0,
		},
		{
			name: "len with ttl",
			ttl:  time.Minute,
			run:  func(_ *testing.T, c *cache.Cache, _ *fakeClock) { c.Len() },
			want: 1,
		},
		{
			name: "len without ttl",
			ttl:  0,
			run:  func(_ *testing.T, c *cache.Cache, _ *fakeClock) { c.Len() },
			want: 0,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			clock := newFakeClock()
			c := mustNew(t, cache.Policy{TTL: test.ttl, Clock: clock})
			test.run(t, c, clock)
			if got := clock.Calls(); got != test.want {
				t.Fatalf("clock calls = %d, want %d", got, test.want)
			}
		})
	}
}

func mustPanic(t *testing.T, name string, f func()) {
	t.Helper()
	defer func() {
		if got := recover(); got == nil {
			t.Fatalf("%s did not panic", name)
		} else if got != "clock boom" {
			t.Fatalf("%s panic = %v, want clock boom", name, got)
		}
	}()
	f()
}

func TestClockPanicPropagatesAndLeavesCacheUsable(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{Capacity: 2, TTL: time.Minute, Clock: clock})
	c.Set("a", "1")
	clock.SetPanic(true)
	mustPanic(t, "Get", func() { c.Get("a") })
	mustPanic(t, "Set", func() { c.Set("b", "2") })
	mustPanic(t, "Delete", func() { c.Delete("a") })
	mustPanic(t, "Len", func() { c.Len() })
	clock.SetPanic(false)
	if got, ok := c.Get("a"); !ok || got != "1" {
		t.Fatalf("Get(a) after clock panics = %q, %v, want 1, true", got, ok)
	}
	if got, ok := c.Get("b"); ok || got != "" {
		t.Fatalf("Get(b) after clock panic = %q, %v, want empty, false", got, ok)
	}
	if got := c.Len(); got != 1 {
		t.Fatalf("Len after clock panics = %d, want 1", got)
	}
}

func TestClockPanicLeavesRecencyUnchanged(t *testing.T) {
	clock := newFakeClock()
	c := mustNew(t, cache.Policy{Capacity: 2, TTL: time.Minute, Clock: clock})
	c.Set("a", "1")
	c.Set("b", "2")
	clock.SetPanic(true)
	mustPanic(t, "Get", func() { c.Get("a") })
	clock.SetPanic(false)
	c.Set("c", "3")
	if got, ok := c.Get("a"); ok || got != "" {
		t.Fatalf("Get(a) after panic = %q, %v, want empty, false (still LRU)", got, ok)
	}
	if got, ok := c.Get("b"); !ok || got != "2" {
		t.Fatalf("Get(b) = %q, %v, want 2, true", got, ok)
	}
	if got, ok := c.Get("c"); !ok || got != "3" {
		t.Fatalf("Get(c) = %q, %v, want 3, true", got, ok)
	}
}

func TestConcurrentAccess(t *testing.T) {
	c := mustNew(t, cache.Policy{Capacity: 50})
	var exceeded atomic.Bool
	var wg sync.WaitGroup
	for worker := 0; worker < 20; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				key := string(rune('a' + (worker+i)%26))
				c.Set(key, key)
				if got := c.Len(); got > 50 {
					exceeded.Store(true)
				}
				c.Get(key)
				if i%3 == 0 {
					c.Delete(key)
				}
			}
		}(worker)
	}
	wg.Wait()
	if exceeded.Load() {
		t.Fatalf("Len exceeded capacity 50 during concurrent access")
	}
	if got := c.Len(); got > 50 {
		t.Fatalf("Len = %d, want at most 50", got)
	}
}
