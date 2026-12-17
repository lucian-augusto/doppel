package mock

import (
	"github.com/lucian-augusto/doppel/match"

	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// fakeT records failures instead of failing the real test, so the tests
// below can assert on doppel's own failure messages.
type fakeT struct {
	testing.TB
	mu       sync.Mutex
	errs     []string
	cleanups []func()
}

func (f *fakeT) Helper() {}

func (f *fakeT) Errorf(format string, args ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs = append(f.errs, fmt.Sprintf(format, args...))
}

func (f *fakeT) Cleanup(fn func()) { f.cleanups = append(f.cleanups, fn) }

// Fatalf records the failure and stops the calling goroutine, like the real
// one; run code that may call it with runFake.
func (f *fakeT) Fatalf(format string, args ...any) {
	f.Errorf(format, args...)
	runtime.Goexit()
}

func (f *fakeT) Context() context.Context { return context.Background() }

// runFake runs fn with a fresh fakeT on its own goroutine, so Fatalf can
// stop it, then runs the cleanups.
func runFake(fn func(ft *fakeT)) *fakeT {
	ft := &fakeT{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(ft)
	}()
	<-done
	ft.finish()
	return ft
}

// finish runs cleanups, as the end of a test would.
func (f *fakeT) finish() {
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		f.cleanups[i]()
	}
}

func (f *fakeT) errors() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.errs...)
}

func wantNoErrors(t *testing.T, ft *fakeT) {
	t.Helper()
	if errs := ft.errors(); len(errs) > 0 {
		t.Fatalf("unexpected failures:\n%s", strings.Join(errs, "\n"))
	}
}

func wantError(t *testing.T, ft *fakeT, parts ...string) {
	t.Helper()
	errs := ft.errors()
	if len(errs) != 1 {
		t.Fatalf("want 1 failure, got %d:\n%s", len(errs), strings.Join(errs, "\n---\n"))
	}
	for _, p := range parts {
		if !strings.Contains(errs[0], p) {
			t.Errorf("failure message lacks %q:\n%s", p, errs[0])
		}
	}
}

// greeter is a hand-written mock shaped like generated code, for
//
//	type Greeter interface { Greet(name string, times int) (string, error) }
type greeter struct {
	greet *Method[greetArgs, greetRets]
}

type greetArgs struct {
	Name  string
	Times int
}

type greetRets struct {
	R0 string
	R1 error
}

func newGreeter(t testing.TB, opts ...Option) *greeter {
	b := NewBase(t, "MockGreeter", opts...)
	return &greeter{greet: NewMethod[greetArgs, greetRets](b, "Greet", []string{"name", "times"},
		func(a greetArgs) []any { return []any{a.Name, a.Times} })}
}

func (g *greeter) Greet(name string, times int) (string, error) {
	g.greet.T().Helper()
	r := g.greet.Invoke(greetArgs{name, times})
	return r.R0, r.R1
}

func (g *greeter) on(name Matcher[string], times Matcher[int]) *Call[greetArgs, greetRets] {
	return g.greet.Expect(ArgOf(name), ArgOf(times))
}

func (g *greeter) verify(name Matcher[string], times Matcher[int]) *Verification {
	return g.greet.Verify(ArgOf(name), ArgOf(times))
}

func ret(s string, err error) greetRets { return greetRets{s, err} }

func TestStubReturnsAnswer(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	g.on(match.Equal("bob"), match.Equal(1)).Return(ret("hi bob", nil))

	got, err := g.Greet("bob", 1)
	ft.finish()

	if got != "hi bob" || err != nil {
		t.Fatalf("got (%q, %v)", got, err)
	}
	wantNoErrors(t, ft)
}

func TestStubWithoutAnswerReturnsZeroValues(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	g.on(match.Any[string](), match.Any[int]())

	got, err := g.Greet("x", 0)
	ft.finish()

	if got != "" || err != nil {
		t.Fatalf("got (%q, %v), want zero values", got, err)
	}
	wantNoErrors(t, ft)
}

func TestUnexpectedCallReportsClosestStub(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	g.on(match.Equal("bob"), match.Equal(1)).AnyTimes()
	g.on(match.Equal("alice"), match.Equal(2)).AnyTimes()

	_, _ = g.Greet("alice", 3)
	ft.finish()

	wantError(t, ft,
		`unexpected call to MockGreeter.Greet("alice", 3)`,
		"called from mock_test.go:",
		`closest stub (mock_test.go:`, `Greet("alice", 2)`,
		`arg 1 (times): actual 3, expected 2`)
}

func TestUnexpectedCallWithNoStubs(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)

	_, _ = g.Greet("bob", 1)
	ft.finish()

	wantError(t, ft, `unexpected call to MockGreeter.Greet("bob", 1)`, "no stubs registered for Greet")
}

func TestMissingCallReportedAtCleanup(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	g.on(match.Equal("bob"), match.Any[int]()).Return(ret("hi", nil))
	g.on(match.Equal("alice"), match.Any[int]()).AnyTimes()

	_, _ = g.Greet("alice", 1)
	if errs := ft.errors(); len(errs) != 0 {
		t.Fatalf("failed before cleanup: %v", errs)
	}
	ft.finish()

	wantError(t, ft,
		`missing calls to MockGreeter.Greet("bob", Any[int])`,
		"actual 0 calls, expected at least 1 call",
		`Greet("alice", 1) from mock_test.go:`)
}

func TestSequentialStubs(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	boom := errors.New("boom")
	g.on(match.Any[string](), match.Any[int]()).Return(ret("", boom)).Times(2)
	g.on(match.Any[string](), match.Any[int]()).Return(ret("ok", nil)).Once()

	var got []string
	for range 3 {
		s, err := g.Greet("x", 1)
		got = append(got, fmt.Sprintf("%s/%v", s, err))
	}
	if want := []string{"/boom", "/boom", "ok/<nil>"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	wantNoErrors(t, ft)

	_, _ = g.Greet("x", 1) // a fourth call exceeds every stub
	ft.finish()
	wantError(t, ft, `too many calls to MockGreeter.Greet("x", 1)`, "wants exactly 1 call; this is call 2")
}

func TestLenientMock(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft, Lenient())
	g.on(match.Equal("unused"), match.Any[int]()).Return(ret("never", nil))

	got, err := g.Greet("bob", 1)
	ft.finish()

	if got != "" || err != nil {
		t.Fatalf("got (%q, %v), want zero values", got, err)
	}
	wantNoErrors(t, ft)
}

func TestLenientMockStillEnforcesExplicitTimes(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft, Lenient())
	g.on(match.Equal("bob"), match.Any[int]()).Once()
	ft.finish()

	wantError(t, ft, "actual 0 calls, expected exactly 1 call")
}

func TestDoReceivesArguments(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	g.on(match.Any[string](), match.Any[int]()).Do(func(a greetArgs) greetRets {
		return ret(strings.Repeat(a.Name, a.Times), nil)
	})

	got, _ := g.Greet("ab", 3)
	ft.finish()

	if got != "ababab" {
		t.Fatalf("got %q", got)
	}
	wantNoErrors(t, ft)
}

func TestCaptorRecordsOnlyAnsweredCalls(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	names := Captor[string]()
	g.on(names, match.Equal(1)).AnyTimes()
	g.on(match.Any[string](), match.Equal(2)).AnyTimes()

	_, _ = g.Greet("a", 1)
	_, _ = g.Greet("b", 2) // answered by the second stub: not captured
	_, _ = g.Greet("c", 1)
	ft.finish()

	if got := names.All(); fmt.Sprint(got) != "[a c]" {
		t.Fatalf("captured %q, want [a c]", got)
	}
	if names.Last() != "c" || names.Len() != 2 {
		t.Fatalf("Last=%q Len=%d", names.Last(), names.Len())
	}
	wantNoErrors(t, ft)
}

func TestVerifyTimes(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft, Lenient())
	_, _ = g.Greet("bob", 1)
	_, _ = g.Greet("bob", 2)

	g.verify(match.Equal("bob"), match.Any[int]()).Times(2)
	g.verify(match.Equal("alice"), match.Any[int]()).Never()
	g.verify(match.Any[string](), match.Equal(1)).Once()
	g.verify(match.Any[string](), match.Any[int]()).AtLeast(1)
	g.verify(match.Any[string](), match.Any[int]()).AtMost(2)
	wantNoErrors(t, ft)

	g.verify(match.Equal("bob"), match.Any[int]()).Once()
	ft.finish()
	wantError(t, ft,
		`verification failed for MockGreeter.Greet("bob", Any[int])`,
		"actual 2 calls, expected exactly 1 call",
		`Greet("bob", 2) from mock_test.go:`)
}

func TestUnfinishedVerifyDefaultsToAtLeastOnce(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft, Lenient())
	_, _ = g.Greet("bob", 1)

	g.verify(match.Equal("bob"), match.Any[int]())   // satisfied
	g.verify(match.Equal("alice"), match.Any[int]()) // not satisfied
	ft.finish()

	wantError(t, ft, `verification failed for MockGreeter.Greet("alice", Any[int])`, "defaults to at least once")
}

func TestInOrder(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft, Lenient())
	_, _ = g.Greet("first", 1)
	_, _ = g.Greet("other", 1)
	_, _ = g.Greet("second", 1)

	InOrder(ft,
		g.verify(match.Equal("first"), match.Any[int]()),
		g.verify(match.Equal("second"), match.Any[int]()))
	wantNoErrors(t, ft)

	InOrder(ft,
		g.verify(match.Equal("second"), match.Any[int]()),
		g.verify(match.Equal("first"), match.Any[int]()))
	ft.finish()
	wantError(t, ft, "calls out of order", `step 2 (MockGreeter.Greet("first", Any[int])) was not called after step 1`)
}

func TestInOrderAcrossMocks(t *testing.T) {
	ft := &fakeT{}
	a, b := newGreeter(ft, Lenient()), newGreeter(ft, Lenient())
	_, _ = b.Greet("b", 1)
	_, _ = a.Greet("a", 1)

	InOrder(ft, b.verify(match.Any[string](), match.Any[int]()), a.verify(match.Any[string](), match.Any[int]()))
	ft.finish()
	wantNoErrors(t, ft)
}

func TestCallsReturnsTypedArguments(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft, Lenient())
	_, _ = g.Greet("a", 1)
	_, _ = g.Greet("b", 2)

	calls := g.greet.Calls()
	if len(calls) != 2 || calls[1] != (greetArgs{"b", 2}) {
		t.Fatalf("got %+v", calls)
	}
}

func TestMatchers(t *testing.T) {
	type pair struct {
		A []int
		B map[string]int
	}
	nonEmpty := match.That("non-empty", func(s string) bool { return s != "" })

	tests := []struct {
		name string
		got  bool
		want bool
		desc string
		str  string
	}{
		{
			"Equal deep equal",
			match.Equal(pair{[]int{1}, map[string]int{"x": 1}}).Matches(pair{[]int{1}, map[string]int{"x": 1}}),
			true,
			"",
			"",
		},
		{"Equal differs", match.Equal(pair{A: []int{1}}).Matches(pair{A: []int{2}}), false, "", ""},
		{"Any", match.Any[int]().Matches(42), true, match.Any[int]().String(), "Any[int]"},
		{"That true", nonEmpty.Matches("x"), true, nonEmpty.String(), `That("non-empty")`},
		{"That false", nonEmpty.Matches(""), false, "", ""},
		{"Not", match.Not(match.Equal(1)).Matches(2), true, match.Not(match.Equal(1)).String(), "Not(1)"},
		{"Equal string desc", true, true, match.Equal("o-1").String(), `"o-1"`},
		{"Equal error desc", true, true, match.Equal(errors.New("x")).String(), `error("x")`},
		{"Equal nil error", ArgOf(match.Equal[error](nil)).matchAny(nil), true, "", ""},
		{"Captor desc", true, true, Captor[string]().String(), "Captor[string]"},
		{"wrong type never matches", ArgOf(match.Any[int]()).matchAny("x"), false, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("match = %v, want %v", tt.got, tt.want)
			}
			if tt.desc != tt.str {
				t.Errorf("String() = %q, want %q", tt.desc, tt.str)
			}
		})
	}
}

func TestArityMismatchPanics(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "takes 2 argument matchers, called with 1") {
			t.Fatalf("recover() = %v", r)
		}
	}()
	g.greet.Expect(Value("only one"))
}

func TestConcurrentCalls(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	names := Captor[string]()
	g.on(names, match.Any[int]()).Return(ret("ok", nil)).Times(100)

	var wg sync.WaitGroup
	for i := range 100 {
		wg.Go(func() { _, _ = g.Greet(fmt.Sprint(i), i) })
	}
	wg.Wait()
	ft.finish()

	wantNoErrors(t, ft)
	if names.Len() != 100 || len(g.greet.Calls()) != 100 {
		t.Fatalf("captured %d, calls %d", names.Len(), len(g.greet.Calls()))
	}
}

func TestFormatValueDoesNotFollowPointers(t *testing.T) {
	type order struct{ ID string }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var nilOrder *order

	for _, tt := range []struct {
		in   any
		want string
	}{
		{ctx, "context.Context"},
		{context.Background(), "context.Context"},
		{order{"o-1"}, `mock.order{ID:"o-1"}`},
		{nilOrder, "(*mock.order)(nil)"},
		{errors.New("x"), `error("x")`},
		{"s", `"s"`},
		{nil, "nil"},
		{42, "42"},
	} {
		if got := formatValue(tt.in); got != tt.want {
			t.Errorf("formatValue(%T) = %s, want %s", tt.in, got, tt.want)
		}
	}
	p := &order{"o-1"}
	if got, want := formatValue(p), fmt.Sprintf("(*mock.order)(%p)", p); got != want {
		t.Errorf("formatValue(pointer) = %s, want %s", got, want)
	}
}
