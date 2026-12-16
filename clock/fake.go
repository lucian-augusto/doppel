package clock

import (
	"context"
	"fmt"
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

// WithTimeout is context.WithTimeout on the fake clock: the context expires
// once the clock is advanced by d. See WithDeadline.
func (f *Fake) WithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return f.WithDeadline(parent, f.Now().Add(d))
}

// WithDeadline is context.WithDeadline on the fake clock: the context expires
// when Advance or Set reaches deadline, and is done when they return, with
// Err and context.Cause reporting context.DeadlineExceeded. Its Deadline
// method returns deadline.
//
// As with context.WithDeadline, if parent's deadline is earlier, the context
// is a plain context.WithCancel(parent); this only applies to a deadline on
// the same Fake. A deadline in real time, from context.WithTimeout, can't be
// compared with the fake one: the context keeps its own, and still ends when
// parent does. A context derived from this one, with
// context.WithCancel for example, is cancelled on a goroutine of its own just
// after this one, as for any Context the context package didn't create: wait
// on its Done channel rather than check its Err right after Advance.
func (f *Fake) WithDeadline(parent context.Context, deadline time.Time) (context.Context, context.CancelFunc) {
	if d, ok := parent.Deadline(); ok && !d.After(deadline) {
		if pc, _ := parent.Value(fakeContextKey{}).(*fakeContext); pc != nil && pc.timer.f == f &&
			pc.deadline.Equal(d) {
			return context.WithCancel(parent) // the parent's fake deadline comes first
		}
	}
	inner, cancel := context.WithCancelCause(parent)
	c := &fakeContext{Context: inner, cancel: cancel, deadline: deadline, done: make(chan struct{})}
	c.timer = &fakeTimer{f: f, expire: func() { c.finish(context.DeadlineExceeded) }}
	if err := inner.Err(); err != nil { // parent done already: no deadline to wait for
		c.finish(err)
		return c, func() {}
	}
	// Scheduled before the hook below, so the hook's Stop can't come first and
	// leave the timer pending.
	f.mu.Lock()
	f.scheduleLocked(c.timer, deadline.Sub(f.now))
	f.mu.Unlock()
	context.AfterFunc(inner, func() { // parent done, or c finished
		c.finish(inner.Err())
		c.timer.Stop()
	})
	return c, func() {
		c.timer.Stop()
		c.finish(context.Canceled)
	}
}

// Pending returns how many timers, tickers, sleeps and context deadlines
// are waiting.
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
	if ft.expire != nil {
		ft.expire()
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
	expire func() // run as the timer fires, with f.mu held: must not call f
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

// fakeContext is a context whose deadline is on a Fake clock.
//
// Its Done channel is its own, rather than inner's, so that the context
// package sees it as a Context it didn't create: contexts derived from it
// are then cancelled with its Err, context.DeadlineExceeded, rather than
// with inner's, context.Canceled. Value is inner's, so context.Cause finds
// inner's cause.
type fakeContext struct {
	context.Context // inner: context.WithCancelCause(parent)
	cancel          context.CancelCauseFunc
	deadline        time.Time
	timer           *fakeTimer
	done            chan struct{}

	mu  sync.Mutex
	err error
}

// fakeContextKey is the Value key under which a fakeContext gives itself,
// for contexts derived from it too.
type fakeContextKey struct{}

func (c *fakeContext) Value(key any) any {
	if key == (fakeContextKey{}) {
		return c
	}
	return c.Context.Value(key)
}

func (c *fakeContext) Deadline() (time.Time, bool) { return c.deadline, true }
func (c *fakeContext) Done() <-chan struct{}       { return c.done }

func (c *fakeContext) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *fakeContext) String() string {
	return fmt.Sprintf("clock.Fake.WithDeadline(%s)", c.deadline.Format(time.RFC3339Nano))
}

// finish ends the context with err, unless it has ended already. Err and
// the cause (inner's) are set before Done closes, as in the context package.
func (c *fakeContext) finish(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return
	}
	c.err = err
	c.cancel(err)
	close(c.done)
}
