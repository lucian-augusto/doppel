package clock

import (
	"context"
	"time"
)

// Clock is the time package as an interface, for code that cannot run in a
// clock.Test bubble. Production code takes a Clock and gets Real(); tests
// pass a *Fake.
//
// Clock may gain methods in later versions, as the time and context packages
// do. A type of your own that implements it should embed a Clock, such as
// Real(), so it keeps compiling.
type Clock interface {
	Now() time.Time
	Since(t time.Time) time.Duration
	Until(t time.Time) time.Duration
	Sleep(d time.Duration)
	After(d time.Duration) <-chan time.Time
	NewTimer(d time.Duration) Timer
	AfterFunc(d time.Duration, f func()) Timer
	NewTicker(d time.Duration) Ticker
	// WithTimeout is context.WithTimeout on this clock.
	WithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc)
	// WithDeadline is context.WithDeadline on this clock.
	WithDeadline(parent context.Context, deadline time.Time) (context.Context, context.CancelFunc)
	// WithTimeoutCause is context.WithTimeoutCause on this clock.
	WithTimeoutCause(parent context.Context, d time.Duration, cause error) (context.Context, context.CancelFunc)
	// WithDeadlineCause is context.WithDeadlineCause on this clock.
	WithDeadlineCause(
		parent context.Context,
		deadline time.Time,
		cause error,
	) (context.Context, context.CancelFunc)
	// Deadline returns ctx's deadline in this clock's time, to compare with
	// Now: compare ctx.Deadline() with time.Now, and c.Deadline(ctx) with
	// c.Now(). ok is false if ctx has no deadline.
	Deadline(ctx context.Context) (deadline time.Time, ok bool)
}

// Timer is a *time.Timer behind an interface. C is nil for AfterFunc timers.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
	Reset(d time.Duration) bool
}

// Ticker is a *time.Ticker behind an interface.
type Ticker interface {
	C() <-chan time.Time
	Stop()
	Reset(d time.Duration)
}

// Real returns the Clock backed by the time package.
func Real() Clock { return realClock{} }

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) Since(t time.Time) time.Duration        { return time.Since(t) }
func (realClock) Until(t time.Time) time.Duration        { return time.Until(t) }
func (realClock) Sleep(d time.Duration)                  { time.Sleep(d) }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
func (realClock) NewTimer(d time.Duration) Timer         { return realTimer{time.NewTimer(d)} }
func (realClock) AfterFunc(d time.Duration, f func()) Timer {
	return realTimer{time.AfterFunc(d, f)}
}
func (realClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }

func (realClock) WithTimeout(parent context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, d)
}

func (realClock) WithDeadline(parent context.Context, deadline time.Time) (context.Context, context.CancelFunc) {
	return context.WithDeadline(parent, deadline)
}

func (realClock) WithTimeoutCause(
	parent context.Context,
	d time.Duration,
	cause error,
) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(parent, d, cause)
}

func (realClock) WithDeadlineCause(
	parent context.Context,
	deadline time.Time,
	cause error,
) (context.Context, context.CancelFunc) {
	return context.WithDeadlineCause(parent, deadline, cause)
}

func (realClock) Deadline(ctx context.Context) (time.Time, bool) { return ctx.Deadline() }

type realTimer struct{ t *time.Timer }

func (r realTimer) C() <-chan time.Time        { return r.t.C }
func (r realTimer) Stop() bool                 { return r.t.Stop() }
func (r realTimer) Reset(d time.Duration) bool { return r.t.Reset(d) }

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time   { return r.t.C }
func (r realTicker) Stop()                 { r.t.Stop() }
func (r realTicker) Reset(d time.Duration) { r.t.Reset(d) }
