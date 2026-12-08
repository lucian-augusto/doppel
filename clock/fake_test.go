package clock

import (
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
