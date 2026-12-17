package mock

import (
	"github.com/lucian-augusto/doppel/match"

	"errors"
	"strings"
	"sync/atomic"
	"testing"
)

// countingGreeter is the real implementation a spy wraps in these tests.
type countingGreeter struct{ calls atomic.Int32 }

func (r *countingGreeter) greet(a greetArgs) greetRets {
	r.calls.Add(1)
	return ret(strings.Repeat("hi ", a.Times)+a.Name, nil)
}

func newSpyGreeter(t testing.TB, impl *countingGreeter, opts ...Option) *greeter {
	g := newGreeter(t, opts...)
	g.greet.Forward(impl.greet)
	return g
}

func TestSpyForwardsCallsWithoutStubs(t *testing.T) {
	ft := &fakeT{}
	impl := &countingGreeter{}
	g := newSpyGreeter(ft, impl)

	if got, _ := g.Greet("bob", 1); got != "hi bob" {
		t.Errorf("Greet = %q, want the real answer", got)
	}
	g.verify(match.Equal("bob"), match.Equal(1)).Once() // forwarded calls are recorded
	ft.finish()

	if errs := ft.errors(); len(errs) != 0 {
		t.Errorf("a call without a stub is not unexpected on a spy: %v", errs)
	}
	if impl.calls.Load() != 1 {
		t.Errorf("real implementation called %d times, want 1", impl.calls.Load())
	}
}

func TestSpyStubOverridesMatchingCalls(t *testing.T) {
	ft := &fakeT{}
	impl := &countingGreeter{}
	g := newSpyGreeter(ft, impl)
	g.on(match.Equal("ann"), match.Any[int]()).Return(ret("stubbed", nil))

	stubbed, _ := g.Greet("ann", 1)
	forwarded, _ := g.Greet("bob", 1)
	ft.finish()

	if stubbed != "stubbed" || forwarded != "hi bob" {
		t.Errorf("got %q and %q, want the stub's and the real answers", stubbed, forwarded)
	}
	if impl.calls.Load() != 1 {
		t.Errorf("real implementation called %d times, want 1: only for the unstubbed call", impl.calls.Load())
	}
}

// The real implementation answers once a stub is used up, so a test can
// make one call fail and let the retry work.
func TestSpyUsedUpStubFallsBackToTheRealImplementation(t *testing.T) {
	ft := &fakeT{}
	g := newSpyGreeter(ft, &countingGreeter{})
	errTimeout := errors.New("timeout")
	g.on(match.Equal("bob"), match.Any[int]()).Return(ret("", errTimeout)).Once()

	_, first := g.Greet("bob", 1)
	second, err := g.Greet("bob", 1)
	ft.finish()

	if !errors.Is(first, errTimeout) || second != "hi bob" || err != nil {
		t.Errorf("got %v, then %q, %v: want the stubbed error, then the real answer", first, second, err)
	}
	if errs := ft.errors(); len(errs) != 0 {
		t.Errorf("a used-up stub is not \"too many calls\" on a spy: %v", errs)
	}
	g.verify(match.Equal("bob"), match.Any[int]()).Times(2)
}

func TestSpyStubsMustStillBeUsed(t *testing.T) {
	ft := &fakeT{}
	g := newSpyGreeter(ft, &countingGreeter{})
	g.on(match.Equal("ann"), match.Any[int]()).Return(ret("stubbed", nil))
	_, _ = g.Greet("bob", 1)
	ft.finish()
	wantError(t, ft, "missing calls to MockGreeter.Greet(\"ann\"")
}

func TestLenientSpyStubsAreOptional(t *testing.T) {
	ft := &fakeT{}
	g := newSpyGreeter(ft, &countingGreeter{}, Lenient())
	g.on(match.Equal("ann"), match.Any[int]()).Return(ret("stubbed", nil))
	_, _ = g.Greet("bob", 1)
	ft.finish()
	if errs := ft.errors(); len(errs) != 0 {
		t.Errorf("unexpected failures: %v", errs)
	}
}

// Captors and Do belong to their stub: forwarded calls don't reach them.
func TestSpyCaptorsSeeOnlyStubbedCalls(t *testing.T) {
	ft := &fakeT{}
	g := newSpyGreeter(ft, &countingGreeter{})
	names := Captor[string]()
	g.on(names, match.Equal(2)).Return(ret("stubbed", nil))

	_, _ = g.Greet("ann", 2)
	_, _ = g.Greet("bob", 1) // forwarded
	ft.finish()

	if got := names.All(); len(got) != 1 || got[0] != "ann" {
		t.Errorf("captor: got %v, want [ann]", got)
	}
}

func TestSpyForwardsConcurrentCalls(t *testing.T) {
	ft := &fakeT{}
	impl := &countingGreeter{}
	g := newSpyGreeter(ft, impl)
	done := make(chan struct{})
	for range 10 {
		go func() {
			defer func() { done <- struct{}{} }()
			_, _ = g.Greet("bob", 1)
		}()
	}
	for range 10 {
		<-done
	}
	ft.finish()
	if impl.calls.Load() != 10 || len(g.greet.Calls()) != 10 {
		t.Errorf("real calls %d, recorded %d; want 10 and 10", impl.calls.Load(), len(g.greet.Calls()))
	}
}
