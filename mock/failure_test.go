package mock

import (
	"github.com/lucian-augusto/doppel/match"

	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestVerifyFailureMessages(t *testing.T) {
	tests := []struct {
		name  string
		check func(g *greeter)
		want  []string
	}{
		{
			"AtLeast",
			func(g *greeter) { g.verify(match.Any[string](), match.Any[int]()).AtLeast(3) },
			[]string{"actual 2 calls, expected at least 3 calls"},
		},
		{
			"AtMost",
			func(g *greeter) { g.verify(match.Any[string](), match.Any[int]()).AtMost(1) },
			[]string{"actual 2 calls, expected at most 1 call"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ft := &fakeT{}
			g := newGreeter(ft, Lenient())
			_, _ = g.Greet("a", 1)
			_, _ = g.Greet("b", 2)
			tt.check(g)
			ft.finish()
			wantError(t, ft, tt.want...)
		})
	}
}

func TestVerifyOnMethodWithoutCalls(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft, Lenient())
	g.verify(match.Any[string](), match.Any[int]()).Once()
	ft.finish()
	wantError(t, ft, "actual 0 calls, expected exactly 1 call", "the method received no calls")
}

func TestMissingCallListsAtMostFiveCalls(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	g.on(match.Equal("never"), match.Any[int]()).Once()
	g.on(match.Equal("other"), match.Any[int]()).AnyTimes()
	for i := range 7 {
		_, _ = g.Greet("other", i)
	}
	ft.finish()

	wantError(t, ft, `Greet("other", 4) from`, "... and 2 more")
	if msg := ft.errors()[0]; strings.Contains(msg, `Greet("other", 5)`) {
		t.Errorf("message lists more than five calls:\n%s", msg)
	}
}

func TestLenientMockStillFailsOnTooManyCalls(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft, Lenient())
	g.on(match.Equal("bob"), match.Any[int]()).Return(ret("hi", nil)).Once()
	_, _ = g.Greet("bob", 1)
	_, _ = g.Greet("bob", 2)
	ft.finish()
	wantError(t, ft, `too many calls to MockGreeter.Greet("bob", 2)`)
}

func TestGetWithSeveralMocksOfOneType(t *testing.T) {
	twoGreeters := func(a, b Greeter) *handler { return &handler{a} }
	ft := runFake(func(ft *fakeT) {
		_, ms := Construct[*handler](ft, twoGreeters)
		Get[*greeter](ft, ms)
	})
	wantError(t, ft, "Get[*mock.greeter]: 2 mocks of that type were created; use mock.Setup to name them")
}

func TestSetupRequiresAStruct(t *testing.T) {
	wantError(t, runFake(func(ft *fakeT) { Setup[int](ft) }), "Setup[int]: not a struct type")
}

func TestPanicsOnMisuse(t *testing.T) {
	tests := []struct {
		name string
		fn   func()
		want string
	}{
		{"Use(nil)", func() { Use(nil) }, "Use(nil): pass a typed value"},
		{
			"Times(-1)",
			func() { newGreeter(&fakeT{}).on(match.Any[string](), match.Any[int]()).Times(-1) },
			"must not be negative",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), tt.want) {
					t.Errorf("recover() = %v, want %q", r, tt.want)
				}
			}()
			tt.fn()
		})
	}
}

func TestEmptyCaptor(t *testing.T) {
	c := Captor[string]()
	if c.Last() != "" || c.Len() != 0 || len(c.All()) != 0 {
		t.Errorf("empty captor: Last %q, Len %d, All %v", c.Last(), c.Len(), c.All())
	}
}

// A method whose context is known but which has no error result returns
// zero values when its delay is cancelled.
func TestCancelledDelayWithoutErrorResult(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		type pingArgs struct{ Ctx context.Context }
		type pingRets struct{ R0 int }
		b := NewBase(t, "MockPinger")
		ping := NewMethod[pingArgs, pingRets](b, "Ping", []string{"ctx"},
			func(a pingArgs) []any { return []any{a.Ctx} }).
			WithContext(func(a pingArgs) context.Context { return a.Ctx }, nil)
		ping.Expect(ArgOf(match.Any[context.Context]())).Return(pingRets{R0: 42}).Delay(time.Minute)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		if got := ping.Invoke(pingArgs{ctx}); got.R0 != 0 {
			t.Errorf("Ping = %d, want 0 (cancelled)", got.R0)
		}
		if elapsed := time.Since(start); elapsed != time.Second {
			t.Errorf("returned after %s, want 1s", elapsed)
		}
	})
}

// A matcher that panics must not leave the mock locked: the panic is the
// test's failure, and the cleanup checks still run.
func TestPanickingMatcherDoesNotBlockCleanup(t *testing.T) {
	broken := match.That("broken", func(string) bool { panic("matcher bug") })
	for name, use := range map[string]func(g *greeter){
		"Invoke": func(g *greeter) {
			g.on(broken, match.Any[int]())
			_, _ = g.Greet("x", 1)
		},
		"Verify": func(g *greeter) {
			g.on(match.Any[string](), match.Any[int]()).AnyTimes()
			_, _ = g.Greet("x", 1)
			g.verify(broken, match.Any[int]())
		},
	} {
		t.Run(name, func(t *testing.T) {
			ft := &fakeT{}
			g := newGreeter(ft, Lenient())
			func() {
				defer func() {
					if r := recover(); r != "matcher bug" {
						t.Errorf("recover() = %v, want the matcher's panic", r)
					}
				}()
				use(g)
			}()

			done := make(chan struct{})
			go func() {
				defer close(done)
				defer func() { _ = recover() }() // the broken matcher may run again while checking
				ft.finish()
			}()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("cleanup is blocked: the mock stayed locked after the matcher panicked")
			}
		})
	}
}

// Concurrent calls can be stored out of sequence order. InOrder must use
// the earliest call after the previous step, not the first one stored.
func TestInOrderWithCallsStoredOutOfOrder(t *testing.T) {
	ft := &fakeT{}
	step := func(desc string, seqs ...uint64) *Verification {
		return &Verification{t: ft, desc: desc, seqs: seqs}
	}
	InOrder(ft, step("first", 1), step("second", 5, 3), step("third", 4))
	if errs := ft.errors(); len(errs) > 0 {
		t.Errorf("InOrder failed although 1 < 3 < 4 is in order:\n%s", errs[0])
	}
}
