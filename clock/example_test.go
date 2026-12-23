package clock_test

import (
	"context"
	"testing"
	"time"

	"github.com/lucian-augusto/doppel/assert"
	"github.com/lucian-augusto/doppel/clock"
)

// The examples in this package need a test's t, so they are compiled but not
// run. In a test, use the test function's t.

// Inside clock.Test, the time package is fake: sleeps and timers take no real
// time, and the clock moves when every goroutine is waiting on it.
func ExampleTest() {
	var t *testing.T // your test's t

	clock.Test(t, func(t *testing.T) {
		start := time.Now()
		time.Sleep(time.Hour) // returns at once
		assert.Equal(t, time.Since(start), time.Hour)
	})
}

// Advance moves the fake time on, firing the timers it passes.
func ExampleAdvance() {
	var t *testing.T // your test's t

	clock.Test(t, func(t *testing.T) {
		timer := time.NewTimer(time.Minute)
		clock.Advance(t, time.Minute)
		select {
		case <-timer.C:
		default:
			t.Fatal("the timer didn't fire")
		}
	})
}

// For code that can't run in a bubble, such as code doing real network I/O,
// inject a clock.Clock: clock.Real() in production, a Fake in tests.
func ExampleNewFake() {
	var t *testing.T // your test's t
	f := clock.NewFake(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))

	var c clock.Clock = f // what the code under test takes
	woke := make(chan time.Time)
	go func() {
		c.Sleep(time.Hour)
		woke <- c.Now()
	}()

	f.BlockUntil(1) // the goroutine is sleeping
	f.Advance(time.Hour)
	assert.Equal(t, <-woke, time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC))
}

// A Fake's contexts expire on Advance. Their Deadline method answers in real
// time, as the net package reads it; Fake.Deadline gives the fake one.
func ExampleFake_WithTimeout() {
	var t *testing.T // your test's t
	f := clock.NewFake(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))

	ctx, cancel := f.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	f.Advance(5 * time.Second)
	assert.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
}
