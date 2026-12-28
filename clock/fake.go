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

	// moving is held by Advance and Set for the whole move: contexts expire
	// without mu held, and another move must not run in between.
	moving sync.Mutex

	mu      sync.Mutex
	changed *sync.Cond
	now     time.Time
	realAt  time.Time    // the real time when now last changed, for fake contexts' real deadlines
	pending []*fakeTimer // active timers, in creation order

	// expiring is set while moveTo ends a context without mu held. Until it
	// is cleared, lockSettled waits, so the code under test only sees the
	// clock before or after a move, never in between.
	expiring bool
}

// NewFake returns a Fake clock reading start.
func NewFake(t testing.TB, start time.Time) *Fake {
	f := &Fake{t: t, blockTimeout: 10 * time.Second, now: start, realAt: time.Now()}
	f.changed = sync.NewCond(&f.mu)
	return f
}

// Now returns the fake current time.
func (f *Fake) Now() time.Time {
	f.lockSettled()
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
	f.lockSettled()
	defer f.mu.Unlock()
	f.scheduleLocked(ft, d)
	return ft
}

// AfterFunc calls fn in its own goroutine once the clock is advanced by d.
func (f *Fake) AfterFunc(d time.Duration, fn func()) Timer {
	ft := &fakeTimer{f: f, fn: fn}
	f.lockSettled()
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
	f.lockSettled()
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
	f.moving.Lock()
	defer f.moving.Unlock()
	f.moveTo(f.Now().Add(d))
}

// Set moves the clock forward to at, like Advance.
func (f *Fake) Set(at time.Time) {
	f.t.Helper()
	f.moving.Lock()
	defer f.moving.Unlock()
	now := f.Now()
	if at.Before(now) {
		f.t.Fatalf("clock.Fake.Set: %s is before the current time %s; time cannot go backwards",
			at.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
		return
	}
	f.moveTo(at)
}

// moveTo moves the clock to target, firing the timers due on the way, with
// f.moving held. A context's deadline expires without f.mu held: cancelling
// the context can call its parent's Done, which may stop a timer of f (see
// fakeTimer.remove). Meanwhile f.expiring holds back everything else.
func (f *Fake) moveTo(target time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
			f.now, f.realAt = next.when, time.Now()
		}
		if expire := f.fireLocked(next); expire != nil {
			f.expiring = true
			f.mu.Unlock()
			expire()
			f.mu.Lock()
			f.expiring = false
			f.changed.Broadcast()
		}
	}
	f.now = target
	f.realAt = time.Now()
	f.changed.Broadcast()
}

// BlockUntil waits until at least n timers, tickers or sleeps are pending.
// Call it before Advance when the code under test starts waiting in
// another goroutine, so the Advance doesn't happen too early. It fails the
// test after 10 seconds of real time. Context deadlines from WithTimeout and
// WithDeadline don't count: they don't make a goroutine wait.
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
	for f.waitingLocked() < n && !timedOut {
		f.changed.Wait()
	}
	got := f.waitingLocked()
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
// Err and context.Cause reporting context.DeadlineExceeded.
//
// Its Deadline method answers in real time, as the code reading it expects: net
// and net/http set socket deadlines from it, and context.WithTimeout compares
// it with time.Now. It returns the real time of the later of the context's
// creation and the Fake's last Advance or Set, plus the fake time left then, in
// the past once that is used up; like any context's deadline, it doesn't move
// until the Fake's time does. So real I/O under the context gets as much real
// time as fake time is left, counted from the later of the context's creation
// and the last Advance: while the test doesn't advance the Fake, real time
// still runs out. A fake timeout of 5s around a real dial that hangs also ends
// after 5s of real time, if Advance doesn't end it first. Compare
// ctx.Deadline() with time.Now, and f.Deadline(ctx), its deadline on the fake
// clock, with f.Now.
//
// As with context.WithDeadline, if parent has an earlier deadline on this
// Fake, the context is a plain context.WithCancel(parent). A deadline in real
// time, from context.WithTimeout, isn't compared with the fake one: the
// context keeps its own, ends when parent does, and its Deadline reports the
// earlier of the two.
//
// The context itself follows its deadline, its cancel func and parent
// synchronously, as the context package's do: once Advance, Set, the cancel
// func or parent's cancellation returns, Err and Done show it. If parent ended
// first, Err and Cause are parent's.
//
// Contexts derived from it, with context.WithCancel or through
// context.WithValue for example, end with the same Err, but shortly after
// rather than at once: the context package only propagates synchronously
// between its own contexts. Wait on their Done channel before checking them.
// For code that derives contexts and needs the context package's exact
// behaviour, use clock.Test, where context.WithTimeout itself runs on fake
// time.
func (f *Fake) WithDeadline(parent context.Context, deadline time.Time) (context.Context, context.CancelFunc) {
	return f.WithDeadlineCause(parent, deadline, nil)
}

// WithTimeoutCause is context.WithTimeoutCause on the fake clock: like
// WithTimeout, but when the deadline passes, context.Cause reports cause.
func (f *Fake) WithTimeoutCause(
	parent context.Context,
	d time.Duration,
	cause error,
) (context.Context, context.CancelFunc) {
	return f.WithDeadlineCause(parent, f.Now().Add(d), cause)
}

// WithDeadlineCause is context.WithDeadlineCause on the fake clock: like
// WithDeadline, but when the deadline passes, Err reports
// context.DeadlineExceeded and context.Cause reports cause, or
// context.DeadlineExceeded if cause is nil. Cancelling it, or parent ending,
// reports the same as with WithDeadline.
func (f *Fake) WithDeadlineCause(
	parent context.Context,
	deadline time.Time,
	cause error,
) (context.Context, context.CancelFunc) {
	if d, ok := f.ownDeadline(parent); ok && !d.After(deadline) {
		return context.WithCancel(parent) // a fake deadline of parent's comes first
	}
	inner, cancel := context.WithCancelCause(parent)
	c := &fakeContext{Context: inner, cancel: cancel, deadline: deadline, done: make(chan struct{})}
	f.lockSettled()
	c.realAt, c.fakeAt = time.Now(), f.now
	f.mu.Unlock()
	c.timer = &fakeTimer{f: f, expire: func() { c.finish(context.DeadlineExceeded, cause) }}
	if err := inner.Err(); err != nil { // parent done already: no deadline to wait for
		c.finish(err, nil)
		return c, func() {}
	}
	// Scheduled before the hook below, so the hook's remove can't come first and
	// leave the timer pending.
	f.lockSettled()
	expire := f.scheduleLocked(c.timer, deadline.Sub(f.now))
	f.mu.Unlock()
	if expire != nil { // the deadline has passed
		expire()
	}
	context.AfterFunc(inner, func() { // parent done, or c finished
		c.finish(inner.Err(), nil)
		c.timer.remove()
	})
	return c, func() { // test code's, so it waits for a move like Stop
		c.timer.Stop()
		c.finish(context.Canceled, nil)
	}
}

// Deadline returns ctx's deadline on the fake clock, to compare with Now:
// ctx.Deadline() gives it in real time (see WithDeadline). It is the earliest
// of the deadlines in ctx's chain: this Fake's exactly, and others, such as
// one from context.WithTimeout, as the fake time now plus the real time left.
// ok is false if ctx has no deadline.
func (f *Fake) Deadline(ctx context.Context) (deadline time.Time, ok bool) {
	rd, ok := ctx.Deadline()
	if !ok {
		return time.Time{}, false
	}
	// The real deadline of this Fake's own context is computed from anchors
	// alone, so it matches exactly when it is the earliest. (An Advance between
	// the two readings makes it differ: rd is then converted below, which is
	// as good as the reading itself.)
	if c, _ := ctx.Value(fakeContextKey{f}).(*fakeContext); c != nil && rd.Equal(c.realDeadline()) {
		return c.deadline, true
	}
	return f.Now().Add(time.Until(rd)), true
}

// ownDeadline returns the deadline of the closest context in ctx's chain made
// by this Fake's WithTimeout or WithDeadline.
func (f *Fake) ownDeadline(ctx context.Context) (time.Time, bool) {
	if c, _ := ctx.Value(fakeContextKey{f}).(*fakeContext); c != nil {
		return c.deadline, true
	}
	return time.Time{}, false
}

// Pending returns how many timers, tickers and sleeps are waiting, as
// BlockUntil counts them: context deadlines don't count.
func (f *Fake) Pending() int {
	f.lockSettled()
	defer f.mu.Unlock()
	return f.waitingLocked()
}

// waitingLocked counts the pending timers other than context deadlines.
func (f *Fake) waitingLocked() int {
	n := 0
	for _, ft := range f.pending {
		if ft.expire == nil {
			n++
		}
	}
	return n
}

// deadlines counts the pending context deadlines, for tests.
func (f *Fake) deadlines() int {
	f.lockSettled()
	defer f.mu.Unlock()
	return len(f.pending) - f.waitingLocked()
}

// lockSettled locks f.mu once no context is expiring (see Fake.expiring).
// Every method the code under test calls locks with it; only the context
// package's calls into a fakeContext, which can come from the expiring
// context itself, use f.mu directly.
func (f *Fake) lockSettled() {
	f.mu.Lock()
	for f.expiring {
		f.changed.Wait()
	}
}

// scheduleLocked schedules ft to fire in d, or fires it now if d <= 0. It
// returns what fireLocked returns then, for the caller to run after
// unlocking f.mu.
func (f *Fake) scheduleLocked(ft *fakeTimer, d time.Duration) (expire func()) {
	ft.when = f.now.Add(d)
	if d <= 0 {
		return f.fireLocked(ft)
	}
	ft.active = true
	f.pending = append(f.pending, ft)
	f.changed.Broadcast()
	return nil
}

// fireLocked fires ft. For a context's timer it returns the function that
// ends the context, which the caller must run after unlocking f.mu.
func (f *Fake) fireLocked(ft *fakeTimer) (expire func()) {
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
		return nil
	}
	f.removeLocked(ft)
	return ft.expire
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
	expire func() // ends a context as the timer fires; run without f.mu held
	active bool
}

func (ft *fakeTimer) C() <-chan time.Time { return ft.ch }

func (ft *fakeTimer) Stop() bool {
	ft.f.lockSettled()
	defer ft.f.mu.Unlock()
	ft.drainLocked()
	return ft.f.removeLocked(ft)
}

// remove stops a context's timer. Unlike Stop, it doesn't wait for an
// expiring context: a fakeContext's Done and Err use it, which the context
// package calls while a context expires, and so does its AfterFunc hook.
func (ft *fakeTimer) remove() {
	ft.f.mu.Lock()
	defer ft.f.mu.Unlock()
	ft.f.removeLocked(ft)
}

func (ft *fakeTimer) Reset(d time.Duration) bool {
	ft.f.lockSettled()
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
	f.lockSettled()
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
// with inner's, context.Canceled. Those derived directly register with its
// AfterFunc method, which the context package looks for, and finish cancels
// them, saving a goroutine each; others, such as those derived through
// context.WithValue, get a goroutine from the context package that waits on
// Done. Value is inner's, so context.Cause finds inner's cause.
//
// inner follows parent synchronously, as the context package's contexts do:
// Err and Done check it, so a cancelled parent shows at once.
type fakeContext struct {
	context.Context // inner: context.WithCancelCause(parent)
	cancel          context.CancelCauseFunc
	deadline        time.Time
	timer           *fakeTimer
	done            chan struct{}
	realAt, fakeAt  time.Time // the real and fake times when it was created

	mu    sync.Mutex
	err   error
	funcs map[*func()]struct{} // registered with AfterFunc, run by finish
}

// realDeadline returns the deadline in real time: the real time of the later
// of the context's creation and the Fake's last change of time, plus the fake
// time left then; in the past once that is used up. It only moves when the
// Fake's time does.
func (c *fakeContext) realDeadline() time.Time {
	f := c.timer.f
	f.lockSettled()
	defer f.mu.Unlock()
	if c.realAt.After(f.realAt) {
		return c.realAt.Add(c.deadline.Sub(c.fakeAt))
	}
	return f.realAt.Add(c.deadline.Sub(f.now))
}

// fakeContextKey is the Value key under which a fakeContext of f gives
// itself, for contexts derived from it too.
type fakeContextKey struct{ f *Fake }

func (c *fakeContext) Value(key any) any {
	if key == (fakeContextKey{c.timer.f}) {
		return c
	}
	return c.Context.Value(key)
}

// Deadline returns the deadline in real time, as the net and net/http
// packages and context.WithTimeout read it (see realDeadline). If parent's
// deadline is earlier, it returns that one.
func (c *fakeContext) Deadline() (time.Time, bool) {
	d := c.realDeadline()
	if pd, ok := c.Context.Deadline(); ok && pd.Before(d) {
		return pd, true
	}
	return d, true
}

func (c *fakeContext) Done() <-chan struct{} {
	c.followParent()
	return c.done
}

func (c *fakeContext) Err() error {
	c.followParent()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// followParent finishes the context if inner, and so parent, is done.
func (c *fakeContext) followParent() {
	c.mu.Lock()
	finished := c.err != nil
	c.mu.Unlock()
	if finished {
		return
	}
	if err := c.Context.Err(); err != nil {
		c.finish(err, nil)
		c.timer.remove()
	}
}

// AfterFunc arranges for f to run when the context is done, as
// context.AfterFunc does. The context package calls it for the contexts
// derived from this one, so that finish cancels them.
func (c *fakeContext) AfterFunc(f func()) (stop func() bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		go f()
		return func() bool { return false }
	}
	if c.funcs == nil {
		c.funcs = map[*func()]struct{}{}
	}
	key := &f
	c.funcs[key] = struct{}{}
	return func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		_, ok := c.funcs[key]
		delete(c.funcs, key)
		return ok
	}
}

func (c *fakeContext) String() string {
	return fmt.Sprintf("clock.Fake.WithDeadline(%s)", c.deadline.Format(time.RFC3339Nano))
}

// finish ends the context with err and cause, or err if cause is nil, unless
// it has ended already. If parent
// has ended, inner has too, and its Err wins, as in the context package: the
// cause is then the parent's. Err and the cause (inner's) are set before Done
// closes, and the AfterFunc functions, which cancel derived contexts, run
// before it returns. It must run without the Fake's lock held: cancelling
// inner makes the context package call parent's Done, and if parent is a
// context of the same Fake, Done may stop its timer.
func (c *fakeContext) finish(err, cause error) {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	if innerErr := c.Context.Err(); innerErr != nil {
		err = innerErr // parent's; cancel below keeps its cause
	}
	if cause == nil {
		cause = err
	}
	c.err = err
	c.cancel(cause)
	close(c.done)
	funcs := c.funcs
	c.funcs = nil
	c.mu.Unlock()
	for f := range funcs {
		(*f)()
	}
}
