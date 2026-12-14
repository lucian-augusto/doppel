package assert

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lucian-augusto/doppel/clock"
)

// from returns a condition that is true from d on.
func from(d time.Duration) func() bool {
	at := time.Now().Add(d)
	return func() bool { return !time.Now().Before(at) }
}

// after returns a condition that turns true once d has passed, set by a
// goroutine, as background work would.
func after(d time.Duration) func() bool {
	var done atomic.Bool
	time.AfterFunc(d, func() { done.Store(true) })
	return done.Load
}

// calls counts the calls to cond.
func calls(cond func() bool) (func() bool, *int) {
	n := new(int)
	return func() bool { *n++; return cond() }, n
}

func TestEventually(t *testing.T) {
	for _, tc := range []struct {
		name    string
		becomes time.Duration // when the condition turns true
		timeout time.Duration
		want    string        // the failure, if any
		checks  int           // calls to the condition
		took    time.Duration // time Eventually took
	}{
		{name: "true at once", becomes: 0, timeout: time.Second, checks: 1},
		{
			name:    "true later",
			becomes: 35 * time.Millisecond,
			timeout: time.Second,
			checks:  5,
			took:    40 * time.Millisecond,
		},
		{
			name:    "never true",
			becomes: time.Hour,
			timeout: 100 * time.Millisecond,
			want:    "assert.Eventually: actual false at 11 checks over 100ms, expected true within 100ms",
			checks:  11,
			took:    100 * time.Millisecond,
		},
		{
			name:    "checked at the timeout",
			becomes: time.Hour,
			timeout: 25 * time.Millisecond,
			want:    "assert.Eventually: actual false at 4 checks over 25ms, expected true within 25ms",
			checks:  4,
			took:    25 * time.Millisecond,
		},
		{
			name:    "true at the timeout",
			becomes: 25 * time.Millisecond,
			timeout: 25 * time.Millisecond,
			checks:  4,
			took:    25 * time.Millisecond,
		},
		{
			name:    "no time",
			becomes: time.Hour,
			timeout: 0,
			want:    "assert.Eventually: actual false at 1 check over 0s, expected true within 0s",
			checks:  1,
		},
	} {
		clock.Test(t, func(t *testing.T) {
			cond, n := calls(func() bool { return true })
			if tc.becomes > 0 {
				cond, n = calls(from(tc.becomes))
			}
			start := time.Now()
			f := run(func(t testing.TB) { Eventually(t, cond, tc.timeout) })
			took := time.Since(start)
			if f.msg != tc.want || *n != tc.checks || took != tc.took {
				t.Errorf("%s: failure %q, %d checks, took %s; want %q, %d, %s",
					tc.name, f.msg, *n, took, tc.want, tc.checks, tc.took)
			}
		})
	}
}

func TestNever(t *testing.T) {
	for _, tc := range []struct {
		name     string
		becomes  time.Duration
		duration time.Duration
		want     string
		checks   int
		took     time.Duration
	}{
		{
			name:     "never true",
			becomes:  time.Hour,
			duration: 50 * time.Millisecond,
			checks:   6,
			took:     50 * time.Millisecond,
		},
		{
			name:     "true at once",
			becomes:  0,
			duration: time.Second,
			want:     "assert.Never: actual true at check 1, after 0s, expected false for 1s",
			checks:   1,
		},
		{
			name:     "true later: stops there",
			becomes:  25 * time.Millisecond,
			duration: time.Second,
			want:     "assert.Never: actual true at check 4, after 30ms, expected false for 1s",
			checks:   4,
			took:     30 * time.Millisecond,
		},
		{
			name:     "checked at the end",
			becomes:  25 * time.Millisecond,
			duration: 25 * time.Millisecond,
			want:     "assert.Never: actual true at check 4, after 25ms, expected false for 25ms",
			checks:   4,
			took:     25 * time.Millisecond,
		},
		{name: "no time", becomes: time.Hour, duration: 0, checks: 1},
	} {
		clock.Test(t, func(t *testing.T) {
			cond, n := calls(func() bool { return true })
			if tc.becomes > 0 {
				cond, n = calls(from(tc.becomes))
			}
			start := time.Now()
			f := run(func(t testing.TB) { Never(t, cond, tc.duration) })
			took := time.Since(start)
			if f.msg != tc.want || *n != tc.checks || took != tc.took {
				t.Errorf("%s: failure %q, %d checks, took %s; want %q, %d, %s",
					tc.name, f.msg, *n, took, tc.want, tc.checks, tc.took)
			}
		})
	}
}

// Outside clock.Test, the waits are real.
func TestEventuallyInRealTime(t *testing.T) {
	start := time.Now()
	Eventually(t, after(20*time.Millisecond), 5*time.Second)
	if took := time.Since(start); took < 20*time.Millisecond || took > 4*time.Second {
		t.Errorf("took %s, want about 20ms", took)
	}
	f := run(func(t testing.TB) { Never(t, after(time.Millisecond), time.Second) })
	if !strings.HasPrefix(f.msg, "assert.Never: actual true at check ") {
		t.Errorf("failure %q, want Never to fail", f.msg)
	}
}

// Inside All, a failed wait is recorded and the block goes on.
func TestEventuallyInsideAll(t *testing.T) {
	clock.Test(t, func(t *testing.T) {
		reached := false
		f := run(func(t testing.TB) {
			All(t, func(t testing.TB) {
				Eventually(t, func() bool { return false }, time.Second)
				Never(t, func() bool { return true }, time.Second)
				reached = true
			})
		})
		if !reached || !strings.HasPrefix(f.msg, "assert.All: 2 assertions failed\n") {
			t.Errorf("went on = %v, failure:\n%s", reached, f.msg)
		}
	})
}

// The documented use: background work, in fake time.
func TestEventuallyWithAGoroutine(t *testing.T) {
	clock.Test(t, func(t *testing.T) {
		var stored atomic.Bool
		go func() {
			time.Sleep(time.Minute) // a slow worker
			stored.Store(true)
		}()
		start := time.Now()
		Eventually(t, stored.Load, time.Hour)
		if took := time.Since(start); took < time.Minute || took > time.Minute+pollInterval {
			t.Errorf("took %s, want just over a minute", took)
		}
	})
}
