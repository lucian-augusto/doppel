package backoff

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lucian-augusto/doppel/clock"
	"github.com/lucian-augusto/doppel/match"
)

var anyCtx = match.Any[context.Context]()

// Inside clock.Test, time.After, time.Sleep and context deadlines are fake:
// these tests "wait" for seconds but finish instantly, with exact timings.

func TestRetry_BacksOffExponentially(t *testing.T) {
	clock.Test(t, func(t *testing.T) {
		f := NewMockFetcher(t)
		f.When().FetchMatching(anyCtx, match.Equal("/data")).Return(nil, ErrTemporary).Times(3)
		f.When().FetchMatching(anyCtx, match.Equal("/data")).Return([]byte("ok"), nil).Once()

		start := time.Now()
		body, err := Retry(t.Context(), f, "/data", 5)
		if err != nil || string(body) != "ok" {
			t.Fatalf("Retry = %q, %v", body, err)
		}
		if elapsed := time.Since(start); elapsed != 7*time.Second { // 1s + 2s + 4s
			t.Errorf("took %s, want exactly 7s", elapsed)
		}
	})
}

func TestRetry_GivesUpAfterMaxAttempts(t *testing.T) {
	clock.Test(t, func(t *testing.T) {
		f := NewMockFetcher(t)
		f.When().FetchMatching(anyCtx, match.Any[string]()).Return(nil, ErrTemporary).Times(4)

		start := time.Now()
		_, err := Retry(t.Context(), f, "/data", 4)
		if !errors.Is(err, ErrTemporary) {
			t.Fatalf("err = %v, want ErrTemporary", err)
		}
		if elapsed := time.Since(start); elapsed != 7*time.Second { // no wait after the last try
			t.Errorf("took %s, want 7s", elapsed)
		}
	})
}

func TestRetry_StopsWhenContextEnds(t *testing.T) {
	clock.Test(t, func(t *testing.T) {
		f := NewMockFetcher(t)
		f.When().FetchMatching(anyCtx, match.Any[string]()).Return(nil, ErrTemporary).AnyTimes()

		ctx, cancel := context.WithTimeout(t.Context(), 2500*time.Millisecond)
		defer cancel()
		_, err := Retry(ctx, f, "/data", 10)

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want DeadlineExceeded", err)
		}
		f.Verify().FetchMatching(anyCtx, match.Any[string]()).Times(2) // at 0s and 1s; the 3s retry never came
	})
}

// Delay simulates a slow dependency. The generated mock knows Fetch's first
// parameter is a context, so the delay ends when that context does.
func TestFetchWithTimeout_SlowServer(t *testing.T) {
	clock.Test(t, func(t *testing.T) {
		f := NewMockFetcher(t)
		f.When().FetchMatching(anyCtx, match.Equal("/slow")).Return([]byte("late"), nil).Delay(30 * time.Second)

		start := time.Now()
		_, err := FetchWithTimeout(t.Context(), f, "/slow", 5*time.Second)
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("err = %v, want DeadlineExceeded", err)
		}
		if elapsed := time.Since(start); elapsed != 5*time.Second {
			t.Errorf("gave up after %s, want 5s", elapsed)
		}
	})
}

func TestReportName_AcrossLeapDayMidnight(t *testing.T) {
	clock.Test(t, func(t *testing.T) {
		clock.Set(t, time.Date(2028, 2, 29, 23, 59, 59, 0, time.UTC))
		if got := ReportName(); got != "report-2028-02-29.csv" {
			t.Errorf("before midnight: %s", got)
		}
		clock.Advance(t, time.Second)
		if got := ReportName(); got != "report-2028-03-01.csv" {
			t.Errorf("after midnight: %s", got)
		}
	})
}

// The cache takes a clock.Clock, so a Fake drives it without a bubble.
func TestCache_ExpiresEntries(t *testing.T) {
	fc := clock.NewFake(t, time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC))
	c := NewCache(fc, time.Minute)
	c.Put("user:1", "Ana")

	fc.Advance(59 * time.Second)
	if v, ok := c.Get("user:1"); !ok || v != "Ana" {
		t.Errorf("after 59s: %q, %v; want a hit", v, ok)
	}
	fc.Advance(time.Second)
	if _, ok := c.Get("user:1"); ok {
		t.Error("after 60s: still cached")
	}
}
