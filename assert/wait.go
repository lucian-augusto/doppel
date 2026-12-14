package assert

import (
	"fmt"
	"testing"
	"time"
)

// pollInterval is how often Eventually and Never check their condition.
const pollInterval = 10 * time.Millisecond

// Eventually checks that cond becomes true within timeout, for something that
// happens in the background, such as a goroutine handling a message. It calls
// cond right away, and then every 10 milliseconds until it returns true or
// timeout has passed:
//
//	go worker.Handle(msg)
//	assert.Eventually(t, func() bool { return store.Has(msg.ID) }, time.Second)
//
// It waits with the time package, so inside clock.Test, while the background
// work waits on timers, sleeps or channels, no real time passes: the clock
// jumps from one check to the next, and the test runs instantly. Real I/O,
// such as a network call, still takes real time.
// cond runs on the test's goroutine, and should not block.
func Eventually(t testing.TB, cond func() bool, timeout time.Duration) {
	t.Helper()
	start := time.Now()
	for checks := 1; ; checks++ {
		if cond() {
			return
		}
		elapsed := time.Since(start)
		if elapsed >= timeout {
			fail(t, "Eventually", fmt.Sprintf("actual false at %d %s over %s, expected true within %s",
				checks, plural(checks, "check", "checks"), elapsed, timeout))
			return
		}
		time.Sleep(min(pollInterval, timeout-elapsed))
	}
}

// Never checks that cond stays false for duration, for something that must
// not happen, such as a message sent after it was cancelled. It calls cond
// right away, then every 10 milliseconds, and a last time once duration has
// passed; it fails at the first check that returns true:
//
//	worker.Cancel(msg.ID)
//	assert.Never(t, func() bool { return store.Has(msg.ID) }, time.Second)
//
// Never takes the whole duration when it passes: use clock.Test to make that
// instant, as with Eventually, when the background work waits on timers,
// sleeps or channels rather than real I/O.
func Never(t testing.TB, cond func() bool, duration time.Duration) {
	t.Helper()
	start := time.Now()
	for checks := 1; ; checks++ {
		if cond() {
			fail(t, "Never", fmt.Sprintf("actual true at check %d, after %s, expected false for %s",
				checks, time.Since(start), duration))
			return
		}
		elapsed := time.Since(start)
		if elapsed >= duration {
			return
		}
		time.Sleep(min(pollInterval, duration-elapsed))
	}
}
