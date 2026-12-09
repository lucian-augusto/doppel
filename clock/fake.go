package clock

import (
	"sync"
	"testing"
	"time"
)

// Fake is a Clock that only moves when the test says so. Use it for code
// that cannot run inside clock.Test; otherwise prefer clock.Test, which
// needs no Clock injection at all.
//
//	fc := clock.NewFake(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
//	cache := NewCache(fc, time.Minute)
//	cache.Put("k", "v")
//	fc.Advance(2 * time.Minute)
//	// the entry has expired
//
// Timers behave like Go 1.23+ ones: after Stop or Reset, no stale value is
// left in the channel.
type Fake struct {
	t            testing.TB
	blockTimeout time.Duration

	mu      sync.Mutex
	changed *sync.Cond
	now     time.Time
	pending []*fakeTimer // active timers, in creation order
}

// NewFake returns a Fake clock reading start.
func NewFake(t testing.TB, start time.Time) *Fake {
	f := &Fake{t: t, blockTimeout: 10 * time.Second, now: start}
	f.changed = sync.NewCond(&f.mu)
	return f
}

// Now returns the fake current time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Since returns the fake time elapsed since t.
func (f *Fake) Since(t time.Time) time.Duration { return f.Now().Sub(t) }

// Until returns the fake time until t.
func (f *Fake) Until(t time.Time) time.Duration { return t.Sub(f.Now()) }

// Sleep blocks until the clock is advanced by d.
func (f *Fake) Sleep(d time.Duration) { <-f.NewTimer(d).C() }

// After returns a channel that receives the time once the clock is advanced by d.
func (f *Fake) After(d time.Duration) <-chan time.Time { return f.NewTimer(d).C() }

// NewTimer returns a Timer that fires once the clock is advanced by d.
func (f *Fake) NewTimer(d time.Duration) Timer {
	ft := &fakeTimer{f: f, ch: make(chan time.Time, 1)}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scheduleLocked(ft, d)
	return ft
}

// AfterFunc calls fn in its own goroutine once the clock is advanced by d.
func (f *Fake) AfterFunc(d time.Duration, fn func()) Timer {
	ft := &fakeTimer{f: f, fn: fn}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scheduleLocked(ft, d)
	return ft
}

// NewTicker returns a Ticker that ticks every d once the clock is advanced.
// Like a real ticker, it drops ticks nobody is ready to receive.
func (f *Fake) NewTicker(d time.Duration) Ticker {
	if d <= 0 {
		panic("clock: non-positive interval for Fake.NewTicker")
	}
	ft := &fakeTimer{f: f, ch: make(chan time.Time, 1), period: d}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scheduleLocked(ft, d)
	return fakeTicker{ft}
}

// Advance moves the clock forward by d, firing every timer due on the way
// in order. Each timer's channel receives the time it was due.
func (f *Fake) Advance(d time.Duration) {
	f.t.Helper()
	if d < 0 {
		f.t.Fatalf("clock.Fake.Advance(%s): time cannot go backwards", d)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	target := f.now.Add(d)
	for {
		var next *fakeTimer
		for _, ft := range f.pending {
			if !ft.when.After(target) && (next == nil || ft.when.Before(next.when)) {
				next = ft
			}
		}
		if next == nil {
			break
		}
		if next.when.After(f.now) {
			f.now = next.when
		}
		f.fireLocked(next)
	}
	f.now = target
	f.changed.Broadcast()
}

// Set moves the clock forward to at, like Advance.
func (f *Fake) Set(at time.Time) {
	f.t.Helper()
	now := f.Now()
	if at.Before(now) {
		f.t.Fatalf("clock.Fake.Set: %s is before the current time %s; time cannot go backwards",
			at.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
		return
	}
	f.Advance(at.Sub(now))
}

// BlockUntil waits until at least n timers, tickers or sleeps are pending.
// Call it before Advance when the code under test starts waiting in
// another goroutine, so the Advance doesn't happen too early. It fails the
// test after 10 seconds of real time.
func (f *Fake) BlockUntil(n int) {
	f.t.Helper()
	timedOut := false
	timer := time.AfterFunc(f.blockTimeout, func() {
		f.mu.Lock()
		timedOut = true
		f.changed.Broadcast()
		f.mu.Unlock()
	})
	defer timer.Stop()

	f.mu.Lock()
	for len(f.pending) < n && !timedOut {
		f.changed.Wait()
	}
	got := len(f.pending)
	f.mu.Unlock()
	if got < n {
		f.t.Fatalf("clock.Fake.BlockUntil(%d): only %d pending after %s", n, got, f.blockTimeout)
	}
}

// Pending returns how many timers, tickers and sleeps are waiting.
func (f *Fake) Pending() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.pending)
}

func (f *Fake) scheduleLocked(ft *fakeTimer, d time.Duration) {
	ft.when = f.now.Add(d)
	if d <= 0 {
		f.fireLocked(ft)
		return
	}
	ft.active = true
	f.pending = append(f.pending, ft)
	f.changed.Broadcast()
}

func (f *Fake) fireLocked(ft *fakeTimer) {
	if ft.ch != nil {
		select {
		case ft.ch <- ft.when:
		default: // a value is already waiting: like a real ticker, drop this one
		}
	}
	if ft.fn != nil {
		go ft.fn()
	}
	if ft.period > 0 {
		ft.when = ft.when.Add(ft.period)
		return
	}
	f.removeLocked(ft)
}

func (f *Fake) removeLocked(ft *fakeTimer) bool {
	was := ft.active
	ft.active = false
	for i, p := range f.pending {
		if p == ft {
			f.pending = append(f.pending[:i], f.pending[i+1:]...)
			break
		}
	}
	f.changed.Broadcast()
	return was
}

var _ Clock = (*Fake)(nil)

// fakeTimer implements Timer; with a period, it backs a fakeTicker.
type fakeTimer struct {
	f      *Fake
	when   time.Time
	period time.Duration
	ch     chan time.Time
	fn     func()
	active bool
}

func (ft *fakeTimer) C() <-chan time.Time { return ft.ch }

func (ft *fakeTimer) Stop() bool {
	ft.f.mu.Lock()
	defer ft.f.mu.Unlock()
	ft.drainLocked()
	return ft.f.removeLocked(ft)
}

func (ft *fakeTimer) Reset(d time.Duration) bool {
	ft.f.mu.Lock()
	defer ft.f.mu.Unlock()
	ft.drainLocked()
	was := ft.f.removeLocked(ft)
	ft.f.scheduleLocked(ft, d)
	return was
}

func (ft *fakeTimer) drainLocked() {
	if ft.ch == nil {
		return
	}
	select {
	case <-ft.ch:
	default:
	}
}

type fakeTicker struct{ ft *fakeTimer }

func (t fakeTicker) C() <-chan time.Time { return t.ft.ch }
func (t fakeTicker) Stop()               { t.ft.Stop() }

func (t fakeTicker) Reset(d time.Duration) {
	if d <= 0 {
		panic("clock: non-positive interval for Ticker.Reset")
	}
	f := t.ft.f
	f.mu.Lock()
	defer f.mu.Unlock()
	t.ft.drainLocked()
	f.removeLocked(t.ft)
	t.ft.period = d
	f.scheduleLocked(t.ft, d)
}
