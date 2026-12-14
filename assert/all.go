package assert

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// All runs block with a testing.TB on which assertions don't stop: each
// failure is recorded and the block goes on. When the block returns, All
// fails the test with every failure, each at its own line, like JUnit's
// assertAll:
//
//	assert.All(t, func(t testing.TB) {
//		assert.Equal(t, resp.StatusCode, 200)
//		assert.Equal(t, resp.Header.Get("Content-Type"), "application/json")
//		assert.That(t, body, match.ContainsSubstring(`"ok":true`))
//	})
//
// Since a failure doesn't stop the block, check what later lines depend on,
// such as an error before using the result, before All. Inside the block,
// Fatal and Error record a failure and return, and FailNow stops the block.
// If the block panics, the failures recorded so far are reported before the
// panic goes on.
func All(t testing.TB, block func(t testing.TB)) {
	t.Helper()
	c := &collector{TB: t, helpers: map[string]bool{}}
	c.run(block)
	if n := len(c.failures); n > 0 {
		fail(t, "All", fmt.Sprintf("%d %s failed\n%s", n, plural(n, "assertion", "assertions"),
			strings.Join(c.failures, "\n")))
	}
}

// stopBlock is what FailNow panics with to stop All's block.
type stopBlock struct{}

// collector is the testing.TB All's block gets: failures are recorded with
// their location, and everything else goes to the test.
type collector struct {
	testing.TB
	mu       sync.Mutex
	failures []string
	helpers  map[string]bool // functions that called Helper, skipped when locating a failure
}

func (c *collector) run(block func(t testing.TB)) {
	c.TB.Helper()
	completed := false
	defer func() {
		if completed {
			return
		}
		r := recover()
		if _, ok := r.(stopBlock); ok {
			return // FailNow: All reports the failures
		}
		// The block panicked, or stopped the goroutine (with SkipNow, say):
		// report what it found before that goes on.
		c.TB.Helper()
		for _, f := range c.failures {
			c.TB.Error("assert.All: " + f)
		}
		if r != nil {
			panic(r)
		}
	}()
	block(c)
	completed = true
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
func (c *collector) Fatal(args ...any)                 { c.record(sprint(args...)) }
func (c *collector) Fatalf(format string, args ...any) { c.record(fmt.Sprintf(format, args...)) }
func (c *collector) Fail()                             { c.record("failed") }

// FailNow records a failure and stops the block.
func (c *collector) FailNow() {
	c.record("failed")
	panic(stopBlock{})
}

// Failed reports whether the test failed, or the block recorded a failure.
func (c *collector) Failed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.failures) > 0 || c.TB.Failed()
}

// record adds a failure, located at the first caller that isn't the
// collector itself or a helper.
func (c *collector) record(msg string) {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	c.mu.Lock()
	defer c.mu.Unlock()
	loc := "unknown location"
	for {
		f, more := frames.Next()
		if !c.helpers[f.Function] && !strings.Contains(f.Function, "assert.(*collector).") {
			loc = fmt.Sprintf("%s:%d", filepath.Base(f.File), f.Line)
			break
		}
		if !more {
			break
		}
	}
	c.failures = append(c.failures, loc+": "+strings.ReplaceAll(msg, "\n", "\n    "))
}

// sprint formats like testing.T's Error and Fatal: with spaces between
// operands.
func sprint(args ...any) string { return strings.TrimSuffix(fmt.Sprintln(args...), "\n") }
