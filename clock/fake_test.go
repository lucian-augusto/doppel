package clock

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var start = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// recv returns the next value from ch, failing if none is ready.
func recv(t *testing.T, ch <-chan time.Time) time.Time {
	t.Helper()
	select {
	case v := <-ch:
		return v
	default:
		t.Fatal("no value ready on the channel")
		return time.Time{}
	}
}

func wantEmpty(t *testing.T, ch <-chan time.Time) {
	t.Helper()
	select {
	case v := <-ch:
		t.Fatalf("unexpected value %s on the channel", v)
	default:
	}
}

func TestFakeNowSinceUntil(t *testing.T) {
	f := NewFake(t, start)
	f.Advance(90 * time.Second)

	if got := f.Now(); !got.Equal(start.Add(90 * time.Second)) {
		t.Errorf("Now = %s", got)
	}
	if got := f.Since(start); got != 90*time.Second {
		t.Errorf("Since = %s", got)
	}
	if got := f.Until(start.Add(2 * time.Minute)); got != 30*time.Second {
		t.Errorf("Until = %s", got)
	}
	f.Set(start.Add(time.Hour))
	if got := f.Since(start); got != time.Hour {
		t.Errorf("after Set, Since = %s", got)
	}
}

func TestFakeTimersFireInOrderWithTheirDueTime(t *testing.T) {
	f := NewFake(t, start)
	late := f.NewTimer(3 * time.Second)
	early := f.NewTimer(time.Second)
	after := f.After(2 * time.Second)

	f.Advance(1500 * time.Millisecond)
	if got := recv(t, early.C()); !got.Equal(start.Add(time.Second)) {
		t.Errorf("early fired with %s", got)
	}
	wantEmpty(t, after)
	wantEmpty(t, late.C())

	f.Advance(2 * time.Second)
	if got := recv(t, after); !got.Equal(start.Add(2 * time.Second)) {
		t.Errorf("after fired with %s", got)
	}
	if got := recv(t, late.C()); !got.Equal(start.Add(3 * time.Second)) {
		t.Errorf("late fired with %s", got)
	}
	if f.Pending() != 0 {
		t.Errorf("Pending = %d after all fired", f.Pending())
	}
}

func TestFakeSleepWithBlockUntil(t *testing.T) {
	f := NewFake(t, start)
	woke := make(chan time.Time)
	go func() {
		f.Sleep(time.Minute)
		woke <- f.Now()
	}()

	f.BlockUntil(1) // the goroutine is now sleeping
	f.Advance(time.Minute)
	if got := <-woke; !got.Equal(start.Add(time.Minute)) {
		t.Errorf("woke at %s", got)
	}
}

func TestFakeStopAndReset(t *testing.T) {
	f := NewFake(t, start)
	tm := f.NewTimer(time.Second)
	if !tm.Stop() {
		t.Error("Stop on a pending timer = false")
	}
	if tm.Stop() {
		t.Error("second Stop = true")
	}
	f.Advance(time.Hour)
	wantEmpty(t, tm.C())

	if tm.Reset(time.Second) {
		t.Error("Reset on a stopped timer = true")
	}
	f.Advance(time.Second)
	recv(t, tm.C())
}

func TestFakeResetDropsStaleValue(t *testing.T) {
	f := NewFake(t, start)
	tm := f.NewTimer(time.Second)
	f.Advance(time.Second) // fires, value waiting in the channel
	tm.Reset(time.Second)
	wantEmpty(t, tm.C()) // Go 1.23+ semantics: the stale value is gone
	f.Advance(time.Second)
	if got := recv(t, tm.C()); !got.Equal(start.Add(2 * time.Second)) {
		t.Errorf("fired with %s", got)
	}
}

func TestFakeAfterFunc(t *testing.T) {
	f := NewFake(t, start)
	var calls atomic.Int32
	done := make(chan struct{}, 2)
	f.AfterFunc(time.Second, func() { calls.Add(1); done <- struct{}{} })
	stopped := f.AfterFunc(time.Second, func() { calls.Add(100) })
	stopped.Stop()

	f.Advance(time.Second)
	<-done
	if got := calls.Load(); got != 1 {
		t.Errorf("calls = %d, want 1", got)
	}
	if stopped.C() != nil {
		t.Error("AfterFunc timer has a channel")
	}
}

func TestFakeNonPositiveDurationFiresImmediately(t *testing.T) {
	f := NewFake(t, start)
	if got := recv(t, f.After(0)); !got.Equal(start) {
		t.Errorf("fired with %s", got)
	}
	f.Sleep(-time.Second) // must not block
}

func TestFakeFailures(t *testing.T) {
	wantFatal(t, runFake(func(ft *fakeT) { NewFake(ft, start).Advance(-1) }), "time cannot go backwards")
	wantFatal(t, runFake(func(ft *fakeT) { NewFake(ft, start).Set(start.Add(-1)) }), "is before the current time")
	wantFatal(t, runFake(func(ft *fakeT) {
		f := NewFake(ft, start)
		f.blockTimeout = 10 * time.Millisecond
		f.NewTimer(time.Second)
		f.BlockUntil(2)
	}), "clock.Fake.BlockUntil(2): only 1 pending")
}

func TestFakeTicker(t *testing.T) {
	f := NewFake(t, start)
	tk := f.NewTicker(time.Second)

	f.Advance(time.Second)
	if got := recv(t, tk.C()); !got.Equal(start.Add(time.Second)) {
		t.Errorf("first tick %s", got)
	}

	// Three periods pass with nobody receiving: one tick is kept, the rest
	// are dropped, and the schedule stays on the 1s grid.
	f.Advance(3 * time.Second)
	if got := recv(t, tk.C()); !got.Equal(start.Add(2 * time.Second)) {
		t.Errorf("kept tick %s, want the first missed one (2s)", got)
	}
	wantEmpty(t, tk.C())
	f.Advance(time.Second)
	if got := recv(t, tk.C()); !got.Equal(start.Add(5 * time.Second)) {
		t.Errorf("next tick %s, want 5s", got)
	}

	tk.Reset(time.Minute)
	f.Advance(59 * time.Second)
	wantEmpty(t, tk.C())
	f.Advance(time.Second)
	recv(t, tk.C())

	tk.Stop()
	f.Advance(time.Hour)
	wantEmpty(t, tk.C())
	if f.Pending() != 0 {
		t.Errorf("Pending = %d after Stop", f.Pending())
	}
}

func TestFakeTickerPanicsOnNonPositiveInterval(t *testing.T) {
	for name, fn := range map[string]func(){
		"NewTicker": func() { NewFake(t, start).NewTicker(0) },
		"Reset":     func() { NewFake(t, start).NewTicker(time.Second).Reset(-1) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("no panic")
				}
			}()
			fn()
		})
	}
}

// pollEvery is code written against Clock: it calls fn on every tick
// until stop is closed.
func pollEvery(c Clock, d time.Duration, fn func(time.Time), stop <-chan struct{}) {
	tk := c.NewTicker(d)
	defer tk.Stop()
	for {
		select {
		case now := <-tk.C():
			fn(now)
		case <-stop:
			return
		}
	}
}

func TestFakeDrivesCodeWrittenAgainstClock(t *testing.T) {
	f := NewFake(t, start)
	polled := make(chan time.Time)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		pollEvery(f, time.Minute, func(now time.Time) { polled <- now }, stop)
	}()

	f.BlockUntil(1) // the ticker exists
	for i := 1; i <= 3; i++ {
		f.Advance(time.Minute)
		if got := <-polled; !got.Equal(start.Add(time.Duration(i) * time.Minute)) {
			t.Errorf("poll %d at %s", i, got)
		}
	}
	close(stop)
	<-done
}

// done waits, in real time, for ctx to be done, as code under test would.
func done(t *testing.T, ctx context.Context) {
	t.Helper()
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("context not done")
	}
}

func TestFakeWithTimeoutExpiresOnAdvance(t *testing.T) {
	f := NewFake(t, start)
	ctx, cancel := f.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if d, ok := f.Deadline(ctx); !ok || !d.Equal(start.Add(time.Minute)) {
		t.Errorf("Deadline = %s, %v", d, ok)
	}
	if f.deadlines() != 1 {
		t.Errorf("deadlines = %d, want 1", f.deadlines())
	}

	f.Advance(time.Minute - time.Nanosecond)
	if ctx.Err() != nil {
		t.Fatalf("Err = %v before the deadline", ctx.Err())
	}
	f.Advance(time.Nanosecond)
	select { // done when Advance returns, without waiting
	case <-ctx.Done():
	default:
		t.Fatal("not done after Advance reached the deadline")
	}
	if ctx.Err() != context.DeadlineExceeded || !errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
		t.Errorf("Err = %v, Cause = %v; want context.DeadlineExceeded", ctx.Err(), context.Cause(ctx))
	}
	if f.deadlines() != 0 {
		t.Errorf("deadlines = %d after expiry", f.deadlines())
	}
}

func TestFakeWithDeadline(t *testing.T) {
	f := NewFake(t, start)
	ctx, cancel := f.WithDeadline(t.Context(), start.Add(time.Hour))
	defer cancel()
	f.Set(start.Add(time.Hour))
	if ctx.Err() != context.DeadlineExceeded {
		t.Errorf("Err = %v", ctx.Err())
	}

	past, cancel := f.WithDeadline(t.Context(), start) // already reached
	defer cancel()
	if past.Err() != context.DeadlineExceeded || f.deadlines() != 0 {
		t.Errorf("past deadline: Err = %v, deadlines = %d", past.Err(), f.deadlines())
	}
}

func TestFakeWithTimeoutCancel(t *testing.T) {
	f := NewFake(t, start)
	ctx, cancel := f.WithTimeout(t.Context(), time.Minute)
	cancel()
	if ctx.Err() != context.Canceled || !errors.Is(context.Cause(ctx), context.Canceled) {
		t.Errorf("Err = %v, Cause = %v; want context.Canceled", ctx.Err(), context.Cause(ctx))
	}
	if f.deadlines() != 0 {
		t.Errorf("deadlines = %d after cancel", f.deadlines())
	}
	f.Advance(time.Hour)
	if ctx.Err() != context.Canceled {
		t.Errorf("Err = %v after the deadline passed", ctx.Err())
	}
	cancel() // a second cancel does nothing
}

func TestFakeWithTimeoutParentCanceled(t *testing.T) {
	f := NewFake(t, start)
	parent, cancelParent := context.WithCancelCause(t.Context())
	ctx, cancel := f.WithTimeout(parent, time.Minute)
	defer cancel()
	errStop := errors.New("stop")
	cancelParent(errStop)
	// At once, as in the context package.
	if ctx.Err() != context.Canceled || !errors.Is(context.Cause(ctx), errStop) {
		t.Errorf("Err = %v, Cause = %v", ctx.Err(), context.Cause(ctx))
	}
	if f.deadlines() != 0 {
		t.Errorf("deadlines = %d after Err reported the parent's cancellation", f.deadlines())
	}

	parent, cancelParent = context.WithCancelCause(t.Context())
	ctx, cancel = f.WithTimeout(parent, time.Minute)
	defer cancel()
	cancelParent(errStop)
	select {
	case <-ctx.Done():
	default:
		t.Error("Done not closed right after the parent's cancel")
	}
}

func TestFakeWithTimeoutParentDeadlineFirst(t *testing.T) {
	f := NewFake(t, start)
	parent, cancel := f.WithTimeout(t.Context(), time.Second)
	defer cancel()
	ctx, cancel := f.WithTimeout(parent, time.Hour)
	defer cancel()
	if d, _ := f.Deadline(ctx); !d.Equal(start.Add(time.Second)) {
		t.Errorf("Deadline = %s, want the parent's", d)
	}
	f.Advance(time.Second)
	done(t, ctx)
	if ctx.Err() != context.DeadlineExceeded {
		t.Errorf("Err = %v", ctx.Err())
	}
}

// TestFakeWithTimeoutDerivedContexts pins down the documented behaviour of
// contexts derived from a Fake context: they end with its Err and cause once
// their Done is closed, which may be shortly after it.
func TestFakeWithTimeoutDerivedContexts(t *testing.T) {
	type key struct{}
	derive := map[string]func(context.Context) (context.Context, context.CancelFunc){
		"WithCancel": context.WithCancel,
		"WithValue": func(ctx context.Context) (context.Context, context.CancelFunc) {
			return context.WithCancel(context.WithValue(ctx, key{}, 1))
		},
		"Fake.WithTimeout": func(ctx context.Context) (context.Context, context.CancelFunc) {
			return NewFake(t, start).WithTimeout(ctx, time.Hour) // a later deadline on another Fake
		},
	}
	errStop := errors.New("stop")
	for name, derive := range derive {
		t.Run(name, func(t *testing.T) {
			for _, tc := range []struct {
				end       func(f *Fake, cancel context.CancelFunc, cancelParent context.CancelCauseFunc)
				err, want error
			}{
				{func(f *Fake, _ context.CancelFunc, _ context.CancelCauseFunc) { f.Advance(time.Minute) },
					context.DeadlineExceeded, context.DeadlineExceeded},
				{func(_ *Fake, cancel context.CancelFunc, _ context.CancelCauseFunc) { cancel() },
					context.Canceled, context.Canceled},
				{func(_ *Fake, _ context.CancelFunc, cancelParent context.CancelCauseFunc) { cancelParent(errStop) },
					context.Canceled, errStop},
			} {
				f := NewFake(t, start)
				parent, cancelParent := context.WithCancelCause(t.Context())
				ctx, cancel := f.WithTimeout(parent, time.Minute)
				sub, cancelSub := derive(ctx)
				tc.end(f, cancel, cancelParent)
				if !errors.Is(ctx.Err(), tc.err) { // the Fake context itself: at once
					t.Errorf("ctx: Err = %v, want %v", ctx.Err(), tc.err)
				}
				done(t, sub)
				if !errors.Is(sub.Err(), tc.err) || !errors.Is(context.Cause(sub), tc.want) {
					t.Errorf(
						"derived: Err = %v, Cause = %v; want %v, %v",
						sub.Err(),
						context.Cause(sub),
						tc.err,
						tc.want,
					)
				}
				cancelSub()
				cancel()
				cancelParent(nil)
			}
		})
	}

	ctx, cancel := NewFake(t, start).WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if got := fmt.Sprint(ctx); !strings.HasPrefix(got, "clock.Fake.WithDeadline(2026-01-01T00:01:00Z)") {
		t.Errorf("String = %q", got)
	}
}

func TestFakeWithTimeoutNestedAndAfterFunc(t *testing.T) {
	f := NewFake(t, start)
	ctx, cancel := f.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	nested, cancelNested := f.WithTimeout(ctx, 30*time.Second) // an earlier deadline on the same Fake
	defer cancelNested()
	ran := make(chan struct{})
	context.AfterFunc(ctx, func() { close(ran) })

	f.Advance(30 * time.Second)
	if nested.Err() != context.DeadlineExceeded || ctx.Err() != nil {
		t.Fatalf("at 30s: nested %v, ctx %v", nested.Err(), ctx.Err())
	}
	f.Advance(30 * time.Second)
	if ctx.Err() != context.DeadlineExceeded {
		t.Errorf("at 1m: ctx %v", ctx.Err())
	}
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Error("context.AfterFunc didn't run")
	}
}

// Issue #69: expiring a context cancels it, and the context package then
// calls its parent's Done. When the parent is another context of the Fake
// whose own parent has just been cancelled, Done stops the parent's timer.
func TestFakeAdvanceAfterNestedParentCancelled(t *testing.T) {
	type key struct{}
	for range 100 {
		f := NewFake(t, start)
		root, cancelRoot := context.WithCancel(t.Context())
		outer, cancelOuter := f.WithTimeout(root, time.Hour)
		inner, cancelInner := f.WithTimeout(context.WithValue(outer, key{}, 1), time.Minute)
		cancelRoot()

		advanced := make(chan struct{})
		go func() {
			defer close(advanced)
			f.Advance(time.Minute)
		}()
		select {
		case <-advanced:
		case <-time.After(5 * time.Second):
			t.Fatal("Advance hung")
		}
		if outer.Err() != context.Canceled || inner.Err() == nil {
			t.Fatalf("outer %v, inner %v", outer.Err(), inner.Err())
		}
		cancelInner()
		cancelOuter()
	}
}

// Advance ends contexts without the Fake's lock held (#69), but other
// goroutines still only see the clock once it has moved.
func TestFakeAdvanceHidesTimeWhileContextsExpire(t *testing.T) {
	for range 300 {
		f := NewFake(t, start)
		woken := f.NewTimer(time.Second)
		ctx, cancel := f.WithTimeout(t.Context(), 2*time.Second)
		type seen struct {
			now   time.Time
			timer Timer
		}
		got := make(chan seen)
		go func() {
			<-woken.C()
			got <- seen{f.Now(), f.NewTimer(time.Second)}
		}()
		f.Advance(10 * time.Second)
		s := <-got
		if want := start.Add(10 * time.Second); !s.now.Equal(want) {
			t.Fatalf("Now = %s during Advance, want %s", s.now, want)
		}
		select {
		case at := <-s.timer.C():
			t.Fatalf("a timer created during Advance fired at %s", at)
		default:
		}
		if ctx.Err() != context.DeadlineExceeded {
			t.Fatalf("ctx: %v", ctx.Err())
		}
		cancel()
	}
}

// A context's cancel func waits for a move to end, like the Fake's methods.
func TestFakeCancelWaitsWhileContextsExpire(t *testing.T) {
	for range 300 {
		f := NewFake(t, start)
		woken := f.NewTimer(time.Second)
		ctx1, cancel1 := f.WithTimeout(t.Context(), 2*time.Second)
		for range 5 { // children make ctx1 take longer to end, widening the window
			_, cancel := context.WithCancel(ctx1)
			defer cancel()
		}
		ctx2, cancel2 := f.WithTimeout(t.Context(), 5*time.Second)
		cancelled := make(chan struct{})
		go func() {
			defer close(cancelled)
			<-woken.C()
			cancel2()
		}()
		f.Advance(10 * time.Second)
		<-cancelled
		if ctx1.Err() != context.DeadlineExceeded || ctx2.Err() != context.DeadlineExceeded {
			t.Fatalf("ctx1 %v, ctx2 %v; want both %v", ctx1.Err(), ctx2.Err(), context.DeadlineExceeded)
		}
		cancel1()
	}
}

func TestFakeWithTimeoutConcurrent(t *testing.T) {
	f := NewFake(t, start)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			ctx, cancel := f.WithTimeout(t.Context(), time.Duration(i)*time.Millisecond)
			if i%2 == 0 {
				cancel()
			} else {
				defer cancel()
			}
			<-ctx.Done()
		})
	}
	for range 50 {
		f.Advance(time.Millisecond)
		time.Sleep(time.Millisecond)
	}
	wg.Wait()
}

func TestFakeWithTimeoutParentAlreadyCanceled(t *testing.T) {
	f := NewFake(t, start)
	parent, cancelParent := context.WithCancel(t.Context())
	cancelParent()
	ctx, cancel := f.WithTimeout(parent, time.Minute)
	defer cancel()
	if f.deadlines() != 0 {
		t.Errorf("deadlines = %d: a deadline is left waiting", f.deadlines())
	}
	if ctx.Err() != context.Canceled {
		t.Errorf("Err = %v", ctx.Err())
	}
}

// TestFakeWithTimeoutCauseWhenDone checks that the cause is set by the time
// Done closes, for a goroutine woken by it.
func TestFakeWithTimeoutCauseWhenDone(t *testing.T) {
	f := NewFake(t, start)
	ctx, cancel := f.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	causes := make(chan error)
	go func() {
		<-ctx.Done()
		causes <- context.Cause(ctx)
	}()
	f.Advance(time.Minute)
	if err := <-causes; !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Cause after Done = %v, want context.DeadlineExceeded", err)
	}
}

// TestFakeWithTimeoutRealParentDeadline has a parent whose deadline is in
// real time, which can't be compared with the Fake's.
func TestFakeWithTimeoutRealParentDeadline(t *testing.T) {
	f := NewFake(t, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))
	parent, cancelParent := context.WithTimeout(t.Context(), time.Minute)
	defer cancelParent()
	ctx, cancel := f.WithTimeout(parent, time.Hour)
	defer cancel()
	if d, _ := f.ownDeadline(ctx); !d.Equal(f.Now().Add(time.Hour)) {
		t.Errorf("own deadline = %s, want the fake one kept", d)
	}
	f.Advance(time.Hour)
	if ctx.Err() != context.DeadlineExceeded {
		t.Errorf("Err = %v after Advance", ctx.Err())
	}

	// Nor can another Fake's.
	other := NewFake(t, time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
	otherCtx, cancelOther := other.WithTimeout(t.Context(), time.Second)
	defer cancelOther()
	ctx, cancel = f.WithTimeout(otherCtx, time.Hour)
	defer cancel()
	if d, _ := f.ownDeadline(ctx); !d.Equal(f.Now().Add(time.Hour)) {
		t.Errorf("with another Fake's parent: own deadline = %s, want this one's kept", d)
	}
}

func TestFakeWithTimeoutDerivedParentDeadlineFirst(t *testing.T) {
	f := NewFake(t, start)
	p, cancel := f.WithTimeout(t.Context(), time.Second)
	defer cancel()
	parent, cancelParent := context.WithCancel(p) // derived: the deadline is still p's
	defer cancelParent()
	ctx, cancel := f.WithTimeout(parent, time.Hour)
	defer cancel()
	if d, _ := f.Deadline(ctx); !d.Equal(start.Add(time.Second)) {
		t.Errorf("Deadline = %s, want the parent's", d)
	}
	if f.deadlines() != 1 {
		t.Errorf("deadlines = %d, want only the parent's deadline", f.deadlines())
	}
}

// TestFakeWithTimeoutParentEndsFirst checks that a parent that ended first
// gives its Err, whatever ends the context afterwards.
func TestFakeWithTimeoutParentEndsFirst(t *testing.T) {
	f := NewFake(t, start)
	parent, cancelParent := context.WithCancelCause(t.Context())
	ctx, cancel := f.WithTimeout(parent, time.Minute)
	defer cancel()
	errStop := errors.New("stop")
	cancelParent(errStop)
	f.Advance(time.Minute) // without reading ctx in between
	if ctx.Err() != context.Canceled || !errors.Is(context.Cause(ctx), errStop) {
		t.Errorf("Err = %v, Cause = %v; want the parent's", ctx.Err(), context.Cause(ctx))
	}

	// A parent with a real deadline, run on fake time in a bubble.
	Test(t, func(t *testing.T) {
		f := NewFake(t, start)
		parent, cancelParent := context.WithTimeout(t.Context(), time.Second)
		defer cancelParent()
		ctx, cancel := f.WithTimeout(parent, time.Hour)
		time.Sleep(2 * time.Second)
		cancel() // without reading ctx in between
		if ctx.Err() != context.DeadlineExceeded || !errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
			t.Errorf("Err = %v, Cause = %v; want the parent's DeadlineExceeded", ctx.Err(), context.Cause(ctx))
		}
	})
}

// near reports whether d is within a second of want: Deadline is computed from
// time.Now, which moves while the test runs.
func near(d, want time.Time) bool { return d.Sub(want).Abs() < time.Second }

// TestFakeContextDeadlineInRealTime checks that ctx.Deadline() answers in real
// time, with a Fake that starts long before the real now.
func TestFakeContextDeadlineInRealTime(t *testing.T) {
	f := NewFake(t, start)
	ctx, cancel := f.WithTimeout(t.Context(), time.Hour)
	defer cancel()
	if d, ok := ctx.Deadline(); !ok || !near(d, time.Now().Add(time.Hour)) {
		t.Errorf("Deadline = %s, %v; want an hour from the real now", d, ok)
	}
	f.Advance(45 * time.Minute)
	if d, _ := ctx.Deadline(); !near(d, time.Now().Add(15*time.Minute)) {
		t.Errorf("after 45m: Deadline = %s; want 15m from the real now", d)
	}
	// Code under test using context.WithTimeout gets its own, real, deadline.
	sub, cancelSub := context.WithTimeout(ctx, 5*time.Second)
	defer cancelSub()
	if d, _ := sub.Deadline(); !near(d, time.Now().Add(5*time.Second)) {
		t.Errorf("context.WithTimeout(ctx, 5s): Deadline = %s; want 5s from the real now", d)
	}
	f.Advance(15 * time.Minute)
	if d, ok := ctx.Deadline(); !ok || d.After(time.Now()) {
		t.Errorf("once expired: Deadline = %s, %v; want one in the past", d, ok)
	}
	if d, _ := f.Deadline(ctx); !d.Equal(start.Add(time.Hour)) {
		t.Errorf("f.Deadline = %s, want the fake one", d)
	}
	if _, ok := f.Deadline(t.Context()); ok {
		t.Error("f.Deadline of a context without a fake deadline: ok")
	}
}

func TestFakeContextDeadlineRealParentFirst(t *testing.T) {
	f := NewFake(t, start)
	parent, cancelParent := context.WithTimeout(t.Context(), time.Minute)
	defer cancelParent()
	ctx, cancel := f.WithTimeout(parent, time.Hour)
	defer cancel()
	if d, _ := ctx.Deadline(); !near(d, time.Now().Add(time.Minute)) {
		t.Errorf("Deadline = %s; want the parent's, a minute from the real now", d)
	}
	// On the fake clock: the parent's, converted.
	if d, _ := f.Deadline(ctx); !near(d, start.Add(time.Minute)) {
		t.Errorf("f.Deadline = %s, want the parent's, a minute from the fake now", d)
	}
}

// TestFakeContextEarlierFakeDeadlineThroughRealOne has a fake deadline, then
// a real one, then a later fake one: the first fake one still comes first.
func TestFakeContextEarlierFakeDeadlineThroughRealOne(t *testing.T) {
	f := NewFake(t, start)
	first, cancel := f.WithTimeout(t.Context(), time.Second)
	defer cancel()
	mid, cancelMid := context.WithTimeout(first, time.Hour)
	defer cancelMid()
	ctx, cancel := f.WithTimeout(mid, time.Minute)
	defer cancel()
	if d, _ := f.Deadline(ctx); !d.Equal(start.Add(time.Second)) {
		t.Errorf("f.Deadline = %s, want the first fake deadline", d)
	}
	if f.deadlines() != 1 {
		t.Errorf("deadlines = %d, want 1", f.deadlines())
	}
}

// TestFakeContextWithRealNetwork runs real I/O under Fake contexts, with a
// Fake that starts long before the real now.
func TestFakeContextWithRealNetwork(t *testing.T) {
	received := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/wait" {
			received <- struct{}{}
			<-r.Context().Done() // until the client gives up
			return
		}
		fmt.Fprint(w, "ok")
	}))
	defer srv.Close()
	f := NewFake(t, start)

	t.Run("dial", func(t *testing.T) {
		ctx, cancel := f.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatalf("DialContext: %v", err)
		}
		_ = conn.Close()
	})

	t.Run("request", func(t *testing.T) {
		ctx, cancel := f.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("Do: %v", err)
		}
		_ = resp.Body.Close()
	})

	t.Run("timeout on Advance", func(t *testing.T) {
		ctx, cancel := f.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/wait", nil)
		errs := make(chan error, 1)
		go func() {
			resp, err := srv.Client().Do(req)
			if err == nil {
				_ = resp.Body.Close()
			}
			errs <- err
		}()
		<-received
		select {
		case err := <-errs:
			t.Fatalf("the request ended before Advance: %v", err)
		case <-time.After(50 * time.Millisecond):
		}
		f.Advance(time.Hour)
		select {
		case err := <-errs:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Do: %v, want context.DeadlineExceeded", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the request didn't end after Advance")
		}
	})
}

// TestFakeBlockUntilIgnoresContextDeadlines is code under test that sets a
// context deadline, then sleeps: BlockUntil(1) must wait for the sleep.
func TestFakeBlockUntilIgnoresContextDeadlines(t *testing.T) {
	f := NewFake(t, start)
	slept := make(chan struct{})
	go func() {
		_, cancel := f.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		time.Sleep(10 * time.Millisecond) // real time between the deadline and the sleep
		f.Sleep(time.Second)
		close(slept)
	}()
	f.BlockUntil(1)
	if f.Pending() != 1 {
		t.Errorf("Pending = %d, want only the sleep", f.Pending())
	}
	f.Advance(time.Second)
	select {
	case <-slept:
	case <-time.After(5 * time.Second):
		t.Fatal("the sleep didn't end: Advance came before it")
	}
}

// budgetLeft is code under test that takes a Clock and checks the time left
// before trying again, as code budgeting retries does.
func budgetLeft(c Clock, ctx context.Context, backoff time.Duration) bool {
	dl, ok := c.Deadline(ctx)
	return !ok || !c.Now().Add(backoff).After(dl)
}

func TestClockDeadlineForBudgets(t *testing.T) {
	for _, at := range []time.Time{
		time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), // long before the real now
		time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC), // long after
	} {
		f := NewFake(t, at)
		ctx, cancel := f.WithTimeout(t.Context(), 10*time.Second)
		if d, _ := f.Deadline(ctx); !d.Equal(at.Add(10 * time.Second)) {
			t.Errorf("%d: f.Deadline = %s, want the exact fake one", at.Year(), d)
		}
		if !budgetLeft(f, ctx, 5*time.Second) {
			t.Errorf("%d: no budget for 5s with 10s left", at.Year())
		}
		f.Advance(6 * time.Second)
		if budgetLeft(f, ctx, 5*time.Second) {
			t.Errorf("%d: budget for 5s with 4s left", at.Year())
		}
		// A real deadline under it, converted to the fake clock.
		sub, cancelSub := context.WithTimeout(ctx, time.Second)
		if d, _ := f.Deadline(sub); !near(d, f.Now().Add(time.Second)) {
			t.Errorf("%d: f.Deadline of context.WithTimeout(ctx, 1s) = %s, want 1s from the fake now", at.Year(), d)
		}
		cancelSub()
		cancel()
	}

	if _, ok := NewFake(t, start).Deadline(t.Context()); ok {
		t.Error("Fake.Deadline of a context without a deadline: ok")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	want, _ := ctx.Deadline()
	if d, ok := Real().Deadline(ctx); !ok || !d.Equal(want) {
		t.Errorf("Real().Deadline = %s, %v; want ctx.Deadline()", d, ok)
	}
	if _, ok := Real().Deadline(t.Context()); ok {
		t.Error("Real().Deadline of a context without a deadline: ok")
	}
}

// TestFakeDeadlineExactAfterRealDelay has real time pass between creating a
// Fake context and reading its deadline, as a GC pause or a slow machine does.
func TestFakeDeadlineExactAfterRealDelay(t *testing.T) {
	f := NewFake(t, start)
	ctx, cancel := f.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	first, _ := ctx.Deadline()
	time.Sleep(20 * time.Millisecond)
	if d, _ := f.Deadline(ctx); !d.Equal(start.Add(10 * time.Second)) {
		t.Errorf("f.Deadline = %s, want exactly %s", d, start.Add(10*time.Second))
	}
	// ctx.Deadline() doesn't move until the Fake's time does, as any context's.
	if d, _ := ctx.Deadline(); !d.Equal(first) {
		t.Errorf("ctx.Deadline moved from %s to %s without an Advance", first, d)
	}
	f.Advance(4 * time.Second)
	if d, _ := ctx.Deadline(); d.Equal(first) || !near(d, time.Now().Add(6*time.Second)) {
		t.Errorf("after Advance(4s): ctx.Deadline = %s, want 6s from the real now", d)
	}
	time.Sleep(20 * time.Millisecond)
	if d, _ := f.Deadline(ctx); !d.Equal(start.Add(10 * time.Second)) {
		t.Errorf("after Advance: f.Deadline = %s, want exactly %s", d, start.Add(10*time.Second))
	}
	// Exact at the boundary: 6s left.
	if !budgetLeft(f, ctx, 6*time.Second) || budgetLeft(f, ctx, 6*time.Second+time.Nanosecond) {
		t.Error("budget: want 6s to fit and 6s+1ns not to")
	}
}

// TestFakeContextAfterSlowSetup creates a short timeout after real time has
// passed since NewFake, as slow test setup does.
func TestFakeContextAfterSlowSetup(t *testing.T) {
	f := NewFake(t, start)
	time.Sleep(600 * time.Millisecond) // real setup, longer than the timeout
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()

	ctx, cancel := f.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if d, _ := ctx.Deadline(); !near(d, time.Now().Add(500*time.Millisecond)) {
		t.Errorf("Deadline = %s, want 500ms from the real now", d)
	}
	if d, _ := f.Deadline(ctx); !d.Equal(start.Add(500 * time.Millisecond)) {
		t.Errorf("f.Deadline = %s, want exactly %s", d, start.Add(500*time.Millisecond))
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatalf("DialContext: %v", err)
	}
	_ = conn.Close()

	// After an Advance, the Advance is the anchor.
	time.Sleep(50 * time.Millisecond)
	f.Advance(100 * time.Millisecond)
	if d, _ := ctx.Deadline(); !near(d, time.Now().Add(400*time.Millisecond)) {
		t.Errorf("after Advance(100ms): Deadline = %s, want 400ms from the real now", d)
	}
	if d, _ := f.Deadline(ctx); !d.Equal(start.Add(500 * time.Millisecond)) {
		t.Errorf("after Advance: f.Deadline = %s, want exactly %s", d, start.Add(500*time.Millisecond))
	}
}

// The Cause variants report their cause when the deadline passes, on a Fake
// as on the real clock (in a bubble), also through a derived context.
func TestWithTimeoutCause(t *testing.T) {
	errSlow := errors.New("too slow")
	type result struct{ err, cause, derived error }
	expire := func(c Clock, advance func(time.Duration), cause error) result {
		ctx, cancel := c.WithTimeoutCause(t.Context(), time.Second, cause)
		defer cancel()
		child, cancelChild := context.WithCancel(ctx)
		defer cancelChild()
		advance(time.Second)
		<-child.Done()
		return result{ctx.Err(), context.Cause(ctx), context.Cause(child)}
	}
	for _, cause := range []error{errSlow, nil} {
		want := cause
		if want == nil {
			want = context.DeadlineExceeded
		}
		f := NewFake(t, start)
		got := expire(f, f.Advance, cause)
		var onReal result
		Test(t, func(t *testing.T) { onReal = expire(Real(), time.Sleep, cause) })
		for name, r := range map[string]result{"Fake": got, "Real": onReal} {
			if !errors.Is(r.err, context.DeadlineExceeded) || !errors.Is(r.cause, want) || !errors.Is(r.derived, want) {
				t.Errorf("%s, cause %v: Err = %v, Cause = %v, derived Cause = %v; want %v, %v, %v",
					name, cause, r.err, r.cause, r.derived, context.DeadlineExceeded, want, want)
			}
		}
	}

	// Cancelled first, or by parent: the cause isn't used.
	f := NewFake(t, start)
	ctx, cancel := f.WithDeadlineCause(t.Context(), start.Add(time.Second), errSlow)
	cancel()
	if !errors.Is(ctx.Err(), context.Canceled) || !errors.Is(context.Cause(ctx), context.Canceled) {
		t.Errorf("cancelled: Err = %v, Cause = %v", ctx.Err(), context.Cause(ctx))
	}
	errStop := errors.New("stop")
	parent, cancelParent := context.WithCancelCause(t.Context())
	ctx, cancel = f.WithDeadlineCause(parent, start.Add(time.Second), errSlow)
	defer cancel()
	cancelParent(errStop)
	if !errors.Is(ctx.Err(), context.Canceled) || !errors.Is(context.Cause(ctx), errStop) {
		t.Errorf("parent cancelled: Err = %v, Cause = %v; want Canceled, the parent's", ctx.Err(), context.Cause(ctx))
	}
	f.Advance(time.Second)
	if !errors.Is(context.Cause(ctx), errStop) {
		t.Errorf("after the deadline: Cause = %v, want still the parent's", context.Cause(ctx))
	}
}
