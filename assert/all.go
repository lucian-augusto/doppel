package assert

import (
	"fmt"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
)

// All runs block with a testing.TB on which this package's assertions don't
// stop: each failure is recorded and the block goes on. When the block returns, All
// fails the test with every failure, each at its own line, like JUnit's
// assertAll:
//
//	assert.All(t, func(t testing.TB) {
//		assert.Equal(t, resp.StatusCode, 200)
//		assert.Equal(t, resp.Header.Get("Content-Type"), "application/json")
//		assert.That(t, body, match.ContainsSubstring(`"ok":true`))
//	})
//
// Since a failed assertion doesn't stop the block, check what later lines
// depend on, such as an error before using the result, before All. Anything
// else keeps testing.T's rules: Error records a failure and returns, and
// Fatal, which other helpers and doppel's mocks use when they can't go on,
// records it and stops the block, as FailNow does, from any goroutine. The block runs on a goroutine of
// its own, which All waits for. If the block panics, the failures recorded
// so far are reported, with the panic's stack, before the panic goes on.
func All(t testing.TB, block func(t testing.TB)) {
	t.Helper()
	c := &collector{TB: t, helpers: map[string]bool{}}
	e := c.run(block)
	failures := c.finish()
	if e.how != returned && e.how != failedNow {
		// The block panicked, skipped or exited: report what it found
		// before that goes on.
		for _, f := range failures {
			t.Error("assert.All: " + f)
		}
	}
	switch e.how {
	case panicked:
		t.Error("assert.All: the block panicked: " + sprint(e.value) + "\n" + e.stack)
		panic(e.value)
	case skipped:
		t.Skip(e.skip...)
	case exited:
		runtime.Goexit()
	}
	if n := len(failures); n > 0 {
		fail(t, "All", fmt.Sprintf("%d %s failed\n%s", n, plural(n, "assertion", "assertions"),
			strings.Join(failures, "\n")))
	}
}

// collector is the testing.TB All's block gets: failures are recorded with
// their location, and everything else goes to the test. Once All has
// reported, failures go to the test too: those from a cleanup the block
// registered, say, or from a goroutine still running.
type collector struct {
	testing.TB
	mu        sync.Mutex
	failures  []string
	helpers   map[string]bool // functions that called Helper, skipped when locating a failure
	stop      *ending         // why the block is stopping, set by FailNow and SkipNow
	done      bool            // All has reported
	cleanupAt string          // where the running cleanup was registered
}

// finish marks All as having reported and returns the failures to report.
func (c *collector) finish() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.done = true
	return c.failures
}

// ending tells how the block ended.
type ending struct {
	how   int
	value any    // the panic's
	stack string // the panic's
	skip  []any  // Skip's arguments
}

const (
	returned  = iota
	failedNow // FailNow
	skipped   // Skip, Skipf or SkipNow
	panicked
	exited // runtime.Goexit, called by the block itself
)

// run runs block on a goroutine of its own and tells how it ended.
func (c *collector) run(block func(t testing.TB)) ending {
	var e ending
	done := make(chan struct{})
	go func() {
		defer close(done)
		completed := false
		defer func() {
			if completed {
				return
			}
			if r := recover(); r != nil {
				e = ending{how: panicked, value: r, stack: string(debug.Stack())}
				return
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.stop != nil {
				e = *c.stop
			} else {
				e = ending{how: exited}
			}
		}()
		block(c)
		completed = true
	}()
	<-done
	return e
}

// Helper marks the calling function as a helper, as testing.T's does, so
// failures are reported at the line that called it.
func (c *collector) Helper() {
	pc, _, _, ok := runtime.Caller(1)
	if !ok {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.helpers[runtime.FuncForPC(pc).Name()] = true
}

func (c *collector) Error(args ...any)                 { c.record(sprint(args...)) }
func (c *collector) Errorf(format string, args ...any) { c.record(fmt.Sprintf(format, args...)) }
func (c *collector) Fail()                             { c.record("failed") }

// Fatal records a failure and stops the block, as FailNow does.
func (c *collector) Fatal(args ...any)                 { c.halt(sprint(args...)) }
func (c *collector) Fatalf(format string, args ...any) { c.halt(fmt.Sprintf(format, args...)) }

// FailNow records a failure and stops the block, or the goroutine the
// block started that called it, as testing.T's does.
func (c *collector) FailNow() { c.halt("failed") }

// recordCheck records a failed assertion, which goes on. Once All has
// reported, it stops, as on testing.T.
func (c *collector) recordCheck(msg string) {
	if c.record(msg) {
		c.TB.FailNow()
	}
}

// halt records a failure and stops the goroutine.
func (c *collector) halt(msg string) {
	if c.record(msg) {
		c.TB.FailNow()
	}
	c.stopping(ending{how: failedNow})
}

// SkipNow stops the block, and All skips the test.
func (c *collector) SkipNow()                         { c.stopping(ending{how: skipped}) }
func (c *collector) Skip(args ...any)                 { c.stopping(ending{how: skipped, skip: args}) }
func (c *collector) Skipf(format string, args ...any) { c.Skip(fmt.Sprintf(format, args...)) }

// stopping notes why the block is stopping, unless a reason is noted
// already, and exits the goroutine. Once All has reported, a skip goes to
// the test.
func (c *collector) stopping(e ending) {
	c.mu.Lock()
	done := c.done
	if c.stop == nil {
		c.stop = &e
	}
	c.mu.Unlock()
	if done && e.how == skipped {
		c.TB.Skip(e.skip...)
	}
	runtime.Goexit()
}

// Failed reports whether the test failed, or the block recorded a failure.
func (c *collector) Failed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.failures) > 0 || c.TB.Failed()
}

// record adds a failure, located at the first caller that isn't the
// collector itself or a helper. Once All has reported, it reports the
// failure to the test instead, and returns true.
func (c *collector) record(msg string) (late bool) {
	c.mu.Lock()
	failure := c.locate() + ": " + strings.ReplaceAll(msg, "\n", "\n    ")
	late = c.done
	if !late {
		c.failures = append(c.failures, failure)
	}
	c.mu.Unlock()
	if late {
		c.TB.Error("assert.All: " + failure)
	}
	return late
}

// Cleanup registers f with the test. A failure in f is located where Cleanup
// was called, such as the line that made a mock, as testing.T does.
func (c *collector) Cleanup(f func()) {
	c.mu.Lock()
	at := c.locate()
	c.mu.Unlock()
	c.TB.Cleanup(func() { c.runCleanup(at, f) })
}

// runCleanup runs f, with failures in it located at at.
func (c *collector) runCleanup(at string, f func()) {
	c.mu.Lock()
	outer := c.cleanupAt
	c.cleanupAt = at
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.cleanupAt = outer
		c.mu.Unlock()
	}()
	f()
}

// locate returns the location of the first caller that isn't the collector
// itself or a helper. When all of them are, up to a cleanup the block
// registered, it is where the cleanup was registered. c.mu must be held.
func (c *collector) locate() string {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	for {
		f, more := frames.Next()
		switch {
		case strings.HasSuffix(f.Function, "assert.(*collector).runCleanup"):
			return c.cleanupAt
		case !c.helpers[f.Function] && !strings.Contains(f.Function, "assert.(*collector)."):
			return fmt.Sprintf("%s:%d", filepath.Base(f.File), f.Line)
		}
		if !more {
			return "unknown location"
		}
	}
}

// sprint formats like testing.T's Error and Fatal: with spaces between
// operands.
func sprint(args ...any) string { return strings.TrimSuffix(fmt.Sprintln(args...), "\n") }
