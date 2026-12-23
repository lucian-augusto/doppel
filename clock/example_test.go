package clock_test

import (
	"context"
	"testing"
	"time"

	"github.com/lucian-augusto/doppel/assert"
	"github.com/lucian-augusto/doppel/clock"
)

// The examples in this package are test code: each one's body is a test
// function, which needs a test's t. They are compiled but not run, and Run on
// pkg.go.dev prints nothing.

// Inside clock.Test, the time package is fake: sleeps and timers take no real
// time, and the clock moves when every goroutine is waiting on it.
func ExampleTest() {
	TestSleep := func(t *testing.T) {
		clock.Test(t, func(t *testing.T) {
			start := time.Now()
			time.Sleep(time.Hour) // returns at once
			assert.Equal(t, time.Since(start), time.Hour)
		})
	}
	_ = TestSleep
}

// Advance moves the fake time on, firing the timers it passes.
func ExampleAdvance() {
	TestTimer := func(t *testing.T) {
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
	_ = TestTimer
}

// For code that can't run in a bubble, such as code doing real network I/O,
// inject a clock.Clock: clock.Real() in production, a Fake in tests.
func ExampleNewFake() {
	TestWorker := func(t *testing.T) {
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
	_ = TestWorker
}

// A Fake's contexts expire on Advance. Their Deadline method answers in real
// time, as the net package reads it; Fake.Deadline gives the fake one.
func ExampleFake_WithTimeout() {
	TestTimeout := func(t *testing.T) {
		f := clock.NewFake(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))

		ctx, cancel := f.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		f.Advance(5 * time.Second)
		assert.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
	}
	_ = TestTimeout
}
