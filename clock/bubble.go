package clock

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// bubbles holds the *testing.T of every running clock.Test, so the helpers
// below can refuse to run outside one: there, time.Sleep is real and
// Set(2030) would sleep for years.
var bubbles sync.Map // testing.TB -> struct{}

// Test runs f in a synctest bubble where time is fake. It starts at
// 2000-01-01 00:00:00 UTC; use Set to move to another date. f must not call
// t.Run or t.Parallel (a synctest restriction), and every goroutine it
// starts must exit before it returns.
func Test(t *testing.T, f func(t *testing.T)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		bubbles.Store(t, struct{}{})
		defer bubbles.Delete(t)
		f(t)
	})
}

func mustBeInBubble(t testing.TB, fn string) bool {
	t.Helper()
	if _, ok := bubbles.Load(t); !ok {
		t.Fatalf("clock.%s: must be called inside clock.Test, with the t it provides", fn)
		return false
	}
	return true
}

// Set moves the fake time forward to at, firing every timer due on the way,
// then waits for the goroutines they woke to settle. Time cannot go
// backwards.
func Set(t testing.TB, at time.Time) {
	t.Helper()
	if !mustBeInBubble(t, "Set") {
		return
	}
	now := time.Now()
	if at.Before(now) {
		t.Fatalf("clock.Set: %s is before the current fake time %s; time cannot go backwards",
			at.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
		return
	}
	time.Sleep(at.Sub(now))
	synctest.Wait()
}

// Advance moves the fake time forward by d, firing every timer due on the
// way, then waits for the goroutines they woke to settle.
func Advance(t testing.TB, d time.Duration) {
	t.Helper()
	if !mustBeInBubble(t, "Advance") {
		return
	}
	if d < 0 {
		t.Fatalf("clock.Advance(%s): time cannot go backwards", d)
		return
	}
	time.Sleep(d)
	synctest.Wait()
}

// Wait blocks until every other goroutine in the test is blocked, without
// moving time. Use it to let background work started by the code under
// test finish before checking its results.
func Wait(t testing.TB) {
	t.Helper()
	if mustBeInBubble(t, "Wait") {
		synctest.Wait()
	}
}
