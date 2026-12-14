package mock

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const unlimited = math.MaxInt

// seq orders every call across all mocks, which is what InOrder checks.
var seq atomic.Uint64

// Method is the generic engine behind one mocked method. A holds the call's
// arguments and R its results, each packed into a struct by generated code.
//
// For generated code: tests don't use it directly.
type Method[A, R any] struct {
	base    *Base
	name    string
	params  []string
	flatten func(A) []any

	// Set by WithContext for methods taking a context.Context.
	ctxOf    func(A) context.Context
	onCancel func(error) R

	// Set by Forward for spies: answers the calls no stub answers.
	impl func(A) R

	// Whether calls are recorded as a copy: A can hold a slice or map, and
	// the mock doesn't use RecordAsPassed.
	copyArgs bool

	mu    sync.Mutex
	stubs []*Call[A, R]
	calls []invocation[A]
}

type invocation[A any] struct {
	args A
	vals []any
	seq  uint64
	site string
}

// NewMethod creates the engine for method name of the mock owning b.
// params names the method's parameters (for failure messages) and flatten
// turns an argument struct into one value per parameter.
//
// For generated code: tests don't use it directly.
func NewMethod[A, R any](b *Base, name string, params []string, flatten func(A) []any) *Method[A, R] {
	m := &Method[A, R]{
		base:     b,
		name:     name,
		params:   params,
		flatten:  flatten,
		copyArgs: !b.cfg.recordAsPassed && mayShare(reflect.TypeFor[A]()),
	}
	b.addMethod(m)
	return m
}

// WithContext tells the engine how to find a call's context.Context, so a
// Delay ends early when it is cancelled. onCancel builds the results to
// return then, carrying the context's error; nil means zero results.
// Generated constructors call it for methods whose first parameter is a
// context.Context.
func (m *Method[A, R]) WithContext(ctxOf func(A) context.Context, onCancel func(error) R) *Method[A, R] {
	m.ctxOf, m.onCancel = ctxOf, onCancel
	return m
}

// Forward makes the calls that no stub answers go to impl, the method of the
// real implementation a spy wraps. That includes calls matching a stub that
// is used up (Times, Once), so a spy can fail a call once and then work.
// Forwarded calls are recorded like any other. Generated spy constructors
// call it for every method.
//
// For generated code: tests don't use it directly.
func (m *Method[A, R]) Forward(impl func(A) R) *Method[A, R] {
	m.impl = impl
	return m
}

// T returns the test the mock belongs to. Generated methods call
// T().Helper() so failures are reported at the line that called the mock.
func (m *Method[A, R]) T() testing.TB { return m.base.t }

func (m *Method[A, R]) fullName() string { return m.base.name + "." + m.name }

// Call is a stub: an expectation on a method's arguments, with the answer
// to give and how many times it may be used. Generated mocks wrap it in a
// typed stub, such as MockOrderRepoFindCall.
//
// For generated code: tests don't use it directly.
type Call[A, R any] struct {
	method   *Method[A, R]
	matchers []ArgMatcher
	site     string

	// guarded by method.mu
	answer   func(A) R
	delay    time.Duration
	min, max int
	count    int
}

// Expect registers a stub matching args (one per parameter). It must be
// called directly by the generated wrapper so that failure messages point
// at the user's test line.
func (m *Method[A, R]) Expect(args ...ArgMatcher) *Call[A, R] {
	m.checkArity(len(args))
	c := &Call[A, R]{method: m, matchers: args, site: callerSite(2), min: 1, max: unlimited}
	if m.base.cfg.lenient {
		c.min = 0
	}
	m.mu.Lock()
	m.stubs = append(m.stubs, c)
	m.mu.Unlock()
	return c
}

// Return makes the stub answer with r.
func (c *Call[A, R]) Return(r R) *Call[A, R] {
	return c.Do(func(A) R { return r })
}

// Do makes the stub answer by calling fn with the call's arguments.
func (c *Call[A, R]) Do(fn func(A) R) *Call[A, R] {
	c.method.mu.Lock()
	defer c.method.mu.Unlock()
	c.answer = fn
	return c
}

// Delay makes the stub wait d before answering. If the call's context is
// cancelled first, it returns early with the context's error (see
// WithContext). Inside clock.Test the wait takes no real time.
func (c *Call[A, R]) Delay(d time.Duration) *Call[A, R] {
	c.method.mu.Lock()
	defer c.method.mu.Unlock()
	c.delay = d
	return c
}

// Times requires the stub to be used exactly n times. Once it is used up,
// later matching calls fall through to the next stub.
func (c *Call[A, R]) Times(n int) *Call[A, R] {
	if n < 0 {
		panic(fmt.Sprintf("doppel: Times(%d): n must not be negative", n))
	}
	return c.setTimes(n, n)
}

// Once is Times(1).
func (c *Call[A, R]) Once() *Call[A, R] { return c.Times(1) }

// AnyTimes allows the stub to be used any number of times, including none.
func (c *Call[A, R]) AnyTimes() *Call[A, R] { return c.setTimes(0, unlimited) }

func (c *Call[A, R]) setTimes(least, most int) *Call[A, R] {
	c.method.mu.Lock()
	defer c.method.mu.Unlock()
	c.min, c.max = least, most
	return c
}

// Invoke records a call and returns the answer of the first matching stub
// that is not used up. It must be called directly by the generated method.
func (m *Method[A, R]) Invoke(args A) R {
	m.base.t.Helper()
	vals := m.flatten(args)
	site := callerSite(2)

	// Stubs match and answer the arguments as passed: an answer may write
	// into a slice the caller reads. What is stored to be read after the
	// call returns (Calls, captors, Verify, failure reports) is a copy, so
	// the caller changing an argument later doesn't change it.
	recorded, recordedVals := args, vals
	if m.copyArgs {
		recorded = snapshot(args)
		recordedVals = m.flatten(recorded)
	}

	var chosen *Call[A, R]
	var answer func(A) R
	var delay time.Duration
	var failure string
	func() {
		m.mu.Lock()
		defer m.mu.Unlock() // also when a user matcher panics
		// Numbered under the lock, so each method's calls are stored in order.
		m.calls = append(m.calls, invocation[A]{args: recorded, vals: recordedVals, seq: seq.Add(1), site: site})
		var exhausted *Call[A, R]
		for _, c := range m.stubs {
			if !matchAll(c.matchers, vals) {
				continue
			}
			if c.count < c.max {
				chosen = c
				break
			}
			exhausted = c
		}
		switch {
		case chosen != nil:
			chosen.count++
			answer = chosen.answer
			delay = chosen.delay
		case m.impl != nil: // a spy: no stub, or only used-up ones
			answer = m.impl
		case exhausted != nil:
			exhausted.count++
			failure = fmt.Sprintf(
				"doppel: too many calls to %s\n    called from %s\n    stub (%s) wants %s; this is call %d",
				describeCall(m.fullName(), vals),
				site,
				exhausted.site,
				describeTimes(exhausted.min, exhausted.max),
				exhausted.count,
			)
		case !m.base.cfg.lenient:
			failure = m.unexpectedLocked(vals, site)
		}
	}()

	if chosen != nil {
		for i, am := range chosen.matchers {
			am.capture(recordedVals[i])
		}
	}
	if failure != "" {
		m.base.t.Errorf("%s", failure)
	}
	if delay > 0 {
		if r, cancelled := m.wait(args, delay); cancelled {
			return r
		}
	}
	if answer == nil {
		var zero R
		return zero
	}
	return answer(args)
}

// wait sleeps d, or until the call's context is cancelled, in which case it
// returns the cancellation results and true.
func (m *Method[A, R]) wait(args A, d time.Duration) (R, bool) {
	var zero R
	var ctx context.Context
	if m.ctxOf != nil {
		ctx = m.ctxOf(args)
	}
	var done <-chan struct{}
	if ctx != nil {
		done = ctx.Done()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return zero, false
	case <-done:
		if m.onCancel != nil {
			return m.onCancel(ctx.Err()), true
		}
		return zero, true
	}
}

func (m *Method[A, R]) unexpectedLocked(vals []any, site string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "doppel: unexpected call to %s\n    called from %s", describeCall(m.fullName(), vals), site)
	if len(m.stubs) == 0 {
		fmt.Fprintf(&b, "\n    no stubs registered for %s", m.name)
		return b.String()
	}
	best, bestScore := m.stubs[0], -1
	for _, c := range m.stubs {
		score := 0
		for i, am := range c.matchers {
			if am.matchAny(vals[i]) {
				score++
			}
		}
		if score > bestScore {
			best, bestScore = c, score
		}
	}
	fmt.Fprintf(&b, "\n    closest stub (%s): %s", best.site, describeStub(m.name, best.matchers))
	for i, am := range best.matchers {
		if !am.matchAny(vals[i]) {
			fmt.Fprintf(&b, "\n        arg %d (%s): actual %s, expected %s", i, m.params[i], formatValue(vals[i]), am)
		}
	}
	return b.String()
}

func (m *Method[A, R]) unmet() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, c := range m.stubs {
		if c.count >= c.min {
			continue
		}
		msg := fmt.Sprintf("doppel: missing calls to %s\n    stubbed at %s\n    actual %s, expected %s",
			describeStub(m.fullName(), c.matchers), c.site, pluralCalls(c.count), describeTimes(c.min, c.max))
		if len(m.calls) > 0 {
			msg += "\n    calls received by " + m.name + ":"
			for i, inv := range m.calls {
				if i == 5 {
					msg += fmt.Sprintf("\n        ... and %d more", len(m.calls)-5)
					break
				}
				msg += "\n        " + describeCall(m.name, inv.vals) + " from " + inv.site
			}
		}
		out = append(out, msg)
	}
	return out
}

// Calls returns the arguments of every call received, in order.
func (m *Method[A, R]) Calls() []A {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]A, len(m.calls))
	for i, inv := range m.calls {
		out[i] = inv.args
	}
	return out
}

// Verify checks, Mockito style, the calls received so far that match args.
// Finish it with Times, Once, Never, AtLeast or AtMost; if left unfinished
// it requires at least one call when the test ends. It must be called
// directly by the generated wrapper.
func (m *Method[A, R]) Verify(args ...ArgMatcher) *Verification {
	m.checkArity(len(args))
	v := &Verification{
		t:    m.base.t,
		desc: describeStub(m.fullName(), args),
		site: callerSite(2),
	}
	func() {
		m.mu.Lock()
		defer m.mu.Unlock() // also when a user matcher panics
		for _, inv := range m.calls {
			if matchAll(args, inv.vals) {
				v.seqs = append(v.seqs, inv.seq)
			}
			v.actual = append(v.actual, received{name: m.name, vals: inv.vals, site: inv.site})
		}
	}()
	m.base.addVerification(v)
	return v
}

func (m *Method[A, R]) checkArity(n int) {
	if n != len(m.params) {
		panic(fmt.Sprintf("doppel: %s takes %d argument matchers, called with %d", m.fullName(), len(m.params), n))
	}
}
