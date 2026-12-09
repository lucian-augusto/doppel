// Package backoff is an example of time-dependent code tested with doppel's
// clock package: retries with backoff, timeouts, dates and an expiring cache.
package backoff

//go:generate go run github.com/lucian-augusto/doppel/cmd/doppel gen

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/lucian-augusto/doppel/clock"
)

// Fetcher downloads the resource at a URL.
//
//doppel:mock
type Fetcher interface {
	Fetch(ctx context.Context, url string) ([]byte, error)
}

// ErrTemporary is a failure worth retrying.
var ErrTemporary = errors.New("temporary failure")

// Retry fetches url, retrying temporary failures after 1s, 2s, 4s, ... for
// at most attempts tries, and gives up early if ctx ends.
func Retry(ctx context.Context, f Fetcher, url string, attempts int) ([]byte, error) {
	wait := time.Second
	var err error
	for i := range attempts {
		var body []byte
		body, err = f.Fetch(ctx, url)
		if !errors.Is(err, ErrTemporary) {
			return body, err
		}
		if i == attempts-1 {
			break
		}
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		wait *= 2
	}
	return nil, fmt.Errorf("after %d attempts: %w", attempts, err)
}

// FetchWithTimeout gives up on a fetch after timeout.
func FetchWithTimeout(ctx context.Context, f Fetcher, url string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return f.Fetch(ctx, url)
}

// ReportName names today's report file (UTC).
func ReportName() string {
	return "report-" + time.Now().UTC().Format("2006-01-02") + ".csv"
}

// Cache keeps values for a fixed time. It takes a clock.Clock, the
// alternative to clock.Test for code that can't run in a synctest bubble.
type Cache struct {
	clock clock.Clock
	ttl   time.Duration

	mu    sync.Mutex
	items map[string]item
}

type item struct {
	value   string
	expires time.Time
}

// NewCache returns a Cache whose entries expire after ttl, as read from c.
func NewCache(c clock.Clock, ttl time.Duration) *Cache {
	return &Cache{clock: c, ttl: ttl, items: map[string]item{}}
}

// Put stores value under key.
func (c *Cache) Put(key, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items[key] = item{value: value, expires: c.clock.Now().Add(c.ttl)}
}

// Get returns the value under key, unless it is missing or expired.
func (c *Cache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[key]
	if !ok || !c.clock.Now().Before(it.expires) {
		return "", false
	}
	return it.value, true
}
