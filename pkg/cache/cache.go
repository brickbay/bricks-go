// Package cache provides a small, explicit in-memory key/value cache for Go
// apps.
//
// A Cache stores string values under string keys with an optional fixed TTL
// and an optional capacity. Entries expire lazily when observed at or after
// their expiry time, reads and writes mark entries as most recently used, and
// inserting a new key at capacity removes expired entries before evicting the
// least recently used entry. The clock is injected, so expiry is deterministic
// in tests.
//
// It uses only the standard library, imports no other brick, and never reads
// the process environment, files, or flags. The accepted behavior is specified
// in ascii/cache/cache.ascii.
package cache

import (
	"container/list"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/brickbay/bricks-go/internal/clock"
)

// Clock supplies the current time for expiry checks. SystemClock is the
// production implementation; tests can inject a fixed clock so entries expire
// without sleeping.
type Clock = clock.Clock

// SystemClock is the real-time Clock backed by time.Now.
type SystemClock = clock.SystemClock

// Policy describes how many entries a Cache holds and how long each entry
// lives.
//
// A zero Policy is valid: zero Capacity means unbounded, zero TTL means
// entries never expire, and a nil Clock uses SystemClock.
type Policy struct {
	// Capacity is the maximum number of entries the cache stores. Zero
	// means unbounded. Negative values are rejected by New.
	Capacity int

	// TTL is how long each entry stays live after it is written. Zero
	// means entries never expire. Negative values are rejected by New.
	TTL time.Duration

	// Clock supplies the current time. A nil Clock uses SystemClock.
	Clock Clock
}

// ErrInvalidPolicy is wrapped by every policy validation error returned by
// New. Use errors.Is to tell an invalid policy apart from a cache miss.
var ErrInvalidPolicy = errors.New("cache: invalid policy")

// Cache is a concurrency-safe in-memory key/value cache with its own clock,
// entries, and recency order. Create one with New.
type Cache struct {
	mu sync.Mutex

	capacity int
	ttl      time.Duration
	clock    Clock

	entries map[string]*list.Element
	order   *list.List
}

type entry struct {
	key       string
	value     string
	expiresAt time.Time
}

// New validates policy and returns an empty cache. An invalid policy returns
// nil and an error wrapping ErrInvalidPolicy that names the offending field
// and rule. New does not call the clock, and caches constructed from one
// Policy value share no state.
func New(policy Policy) (*Cache, error) {
	if err := validate(policy); err != nil {
		return nil, err
	}
	clockSource := policy.Clock
	if clockSource == nil {
		clockSource = SystemClock{}
	}
	return &Cache{
		capacity: policy.Capacity,
		ttl:      policy.TTL,
		clock:    clockSource,
		entries:  make(map[string]*list.Element),
		order:    list.New(),
	}, nil
}

// invalid returns a policy error naming the field and the rejected rule.
func invalid(field, rule string) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalidPolicy, field, rule)
}

// validate rejects an invalid policy field by field, in declaration order.
// Zero fields are valid defaults; the clock is never inspected.
func validate(p Policy) error {
	if p.Capacity < 0 {
		return invalid("capacity", "must not be negative")
	}
	if p.TTL < 0 {
		return invalid("ttl", "must not be negative")
	}
	return nil
}

// Get returns the value stored under key and reports whether a live entry was
// found. An expired entry is removed and reported as a miss. A live hit marks
// the entry as most recently used.
func (c *Cache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	elem, ok := c.entries[key]
	if !ok {
		return "", false
	}
	if c.ttl > 0 {
		now := c.clock.Now()
		e := elem.Value.(*entry)
		if !now.Before(e.expiresAt) {
			c.removeLocked(elem)
			return "", false
		}
	}
	c.order.MoveToFront(elem)
	return elem.Value.(*entry).value, true
}

// Set stores value under key, replacing any existing entry, and marks the
// entry as most recently used. When TTL is positive, the expiry is refreshed.
// Inserting a new key at capacity removes expired entries first, then evicts
// the least recently used entry if the cache is still full.
func (c *Cache) Set(key, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var now time.Time
	if c.ttl > 0 {
		now = c.clock.Now()
	}
	if elem, ok := c.entries[key]; ok {
		e := elem.Value.(*entry)
		e.value = value
		if c.ttl > 0 {
			e.expiresAt = now.Add(c.ttl)
		}
		c.order.MoveToFront(elem)
		return
	}
	if c.capacity > 0 && c.order.Len() >= c.capacity {
		if c.ttl > 0 {
			c.removeExpiredLocked(now)
		}
		if c.order.Len() >= c.capacity {
			c.evictOldestLocked()
		}
	}
	e := &entry{key: key, value: value}
	if c.ttl > 0 {
		e.expiresAt = now.Add(c.ttl)
	}
	c.entries[key] = c.order.PushFront(e)
}

// Delete removes key and reports whether a live entry was removed. An expired
// entry is removed and reported as not found.
func (c *Cache) Delete(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	elem, ok := c.entries[key]
	if !ok {
		return false
	}
	if c.ttl > 0 {
		now := c.clock.Now()
		e := elem.Value.(*entry)
		if !now.Before(e.expiresAt) {
			c.removeLocked(elem)
			return false
		}
	}
	c.removeLocked(elem)
	return true
}

// Len returns the number of live entries, removing expired entries first.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ttl > 0 {
		c.removeExpiredLocked(c.clock.Now())
	}
	return len(c.entries)
}

// removeLocked removes one list element and its map entry.
func (c *Cache) removeLocked(elem *list.Element) {
	e := elem.Value.(*entry)
	c.order.Remove(elem)
	delete(c.entries, e.key)
}

// removeExpiredLocked removes every entry whose expiry is at or before now.
func (c *Cache) removeExpiredLocked(now time.Time) {
	for elem := c.order.Back(); elem != nil; {
		prev := elem.Prev()
		if !now.Before(elem.Value.(*entry).expiresAt) {
			c.removeLocked(elem)
		}
		elem = prev
	}
}

// evictOldestLocked removes the least recently used entry.
func (c *Cache) evictOldestLocked() {
	if elem := c.order.Back(); elem != nil {
		c.removeLocked(elem)
	}
}
