// Package clock controls time in tests.
//
// # Fake time without code changes
//
// The preferred way is clock.Test, built on testing/synctest: inside it,
// the time package itself is fake, so production code needs no changes.
// time.Now, time.Sleep, timers, tickers and context deadlines all use a
// clock that only moves when every goroutine in the test is blocked, and
// then jumps straight to the next event. A test that "waits" an hour
// finishes in microseconds, and durations are exact.
//
//	clock.Test(t, func(t *testing.T) {
//		clock.Set(t, time.Date(2028, 2, 29, 23, 59, 59, 0, time.UTC))
//		clock.Advance(t, 2*time.Second)
//		// time.Now() is now 2028-03-01 00:00:01 UTC
//	})
//
// Time starts at 2000-01-01 00:00:00 UTC. Set jumps to a date, Advance
// moves forward and fires every timer due on the way, and Wait lets
// background goroutines finish their work without moving time:
//
//	clock.Test(t, func(t *testing.T) {
//		cache := NewCache(time.Minute) // expires entries in a goroutine
//		cache.Put("k", "v")
//		clock.Advance(t, 2*time.Minute)
//		if _, ok := cache.Get("k"); ok {
//			t.Error("entry did not expire")
//		}
//	})
//
// # Slow dependencies
//
// A mock stub's Delay waits on this fake time, so a test can simulate a
// dependency that answers after a minute and still run instantly. When the
// mocked method's first parameter is a context.Context, cancelling it ends
// the delay early, with the context's error:
//
//	clock.Test(t, func(t *testing.T) {
//		repo.When().GetMatching(match.Any[context.Context](), match.Equal("o-1")).
//			Return(order, nil).Delay(time.Minute)
//		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
//		defer cancel()
//		_, err := svc.Load(ctx, "o-1") // fails with context.DeadlineExceeded after 1s
//	})
//
// # Limits
//
// These come from testing/synctest. Time only moves when every goroutine
// in the test is durably blocked: on channels, mutexes, sleeps or timers
// created inside the test. Real network I/O, system calls and channels
// created outside the test don't count, so time stands still while one is
// pending. The function passed to Test must not call t.Run or t.Parallel,
// and every goroutine it starts must exit before it returns.
//
// # Without synctest
//
// For code that can't run inside clock.Test, inject a Clock: use Real in
// production and a Fake from NewFake in tests. A Fake only moves when the
// test calls its Advance or Set.
//
// The code under test must then take its context deadlines from the Clock
// too, with its WithTimeout and WithDeadline methods: context.WithTimeout
// uses real time, which a Fake doesn't control.
//
//	ctx, cancel := c.WithTimeout(ctx, 5*time.Second) // not context.WithTimeout
//	defer cancel()
//
// A Fake's context expires on Advance, but reports its Deadline in real time,
// as a real time plus the fake time left: net, net/http and
// context.WithTimeout read it that way, so real I/O under it works, with as
// much real time as fake time is left, counted from the later of the
// context's creation and the last Advance. To compare a deadline with the Clock's
// Now, read it with the Clock's Deadline method: compare ctx.Deadline() with
// time.Now, and c.Deadline(ctx) with c.Now().
//
//	if dl, ok := c.Deadline(ctx); ok && c.Now().Add(backoff).After(dl) {
//		return errNoTimeLeft // not ctx.Deadline(): it is in real time
//	}
//
// Contexts derived from such a context end shortly after it rather than at
// once. See Fake.WithDeadline; clock.Test has neither difference.
package clock
