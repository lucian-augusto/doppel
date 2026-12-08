package clock

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeT records failures instead of failing the real test.
type fakeT struct {
	testing.TB
	mu   sync.Mutex
	errs []string
}

func (f *fakeT) Helper() {}

func (f *fakeT) Fatalf(format string, args ...any) {
	f.mu.Lock()
	f.errs = append(f.errs, fmt.Sprintf(format, args...))
	f.mu.Unlock()
	runtime.Goexit()
}

// runFake runs fn on its own goroutine so Fatalf can stop it.
func runFake(fn func(ft *fakeT)) []string {
	ft := &fakeT{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn(ft)
	}()
	<-done
	return ft.errs
}

func wantFatal(t *testing.T, errs []string, want string) {
	t.Helper()
	if len(errs) != 1 || !strings.Contains(errs[0], want) {
		t.Fatalf("failures = %q, want one containing %q", errs, want)
	}
}

func TestBubbleStartsAt2000(t *testing.T) {
	Test(t, func(t *testing.T) {
		want := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		if got := time.Now(); !got.Equal(want) {
			t.Errorf("start = %s, want %s", got, want)
		}
	})
}

func TestSetAndAdvance(t *testing.T) {
	Test(t, func(t *testing.T) {
		Set(t, time.Date(2028, 2, 29, 23, 59, 59, 0, time.UTC))
		Advance(t, 2*time.Second)

		want := time.Date(2028, 3, 1, 0, 0, 1, 0, time.UTC)
		if got := time.Now(); !got.Equal(want) {
			t.Errorf("now = %s, want %s", got, want)
		}
	})
}

func TestAdvanceFiresTimersAndSettlesGoroutines(t *testing.T) {
	Test(t, func(t *testing.T) {
		var mu sync.Mutex
		var fired []string
		record := func(s string) {
			mu.Lock()
			defer mu.Unlock()
			fired = append(fired, s)
		}
		time.AfterFunc(3*time.Second, func() { record("3s") })
		go func() {
			time.Sleep(time.Second)
			record("1s")
		}()
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		go func() {
			<-ticker.C
			record("tick")
		}()

		Advance(t, 2500*time.Millisecond)
		mu.Lock()
		if got := strings.Join(fired, ","); got != "1s,tick" {
			t.Errorf("after 2.5s fired %q, want 1s,tick", got)
		}
		mu.Unlock()

		Advance(t, time.Second)
		mu.Lock()
		if got := strings.Join(fired, ","); got != "1s,tick,3s" {
			t.Errorf("after 3.5s fired %q", got)
		}
		mu.Unlock()
	})
}

func TestContextDeadlinesUseFakeTime(t *testing.T) {
	Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		start := time.Now()
		<-ctx.Done()
		if elapsed := time.Since(start); elapsed != time.Hour {
			t.Errorf("deadline after %s, want exactly 1h", elapsed)
		}
	})
}

func TestWaitLetsBackgroundWorkFinish(t *testing.T) {
	Test(t, func(t *testing.T) {
		var done bool
		var mu sync.Mutex
		go func() {
			mu.Lock()
			done = true
			mu.Unlock()
		}()
		Wait(t)
		mu.Lock()
		defer mu.Unlock()
		if !done {
			t.Error("background goroutine did not finish")
		}
	})
}

func TestHelpersRefuseToRunOutsideTest(t *testing.T) {
	wantFatal(t, runFake(func(ft *fakeT) { Set(ft, time.Now().Add(time.Hour)) }),
		"clock.Set: must be called inside clock.Test")
	wantFatal(t, runFake(func(ft *fakeT) { Advance(ft, time.Hour) }),
		"clock.Advance: must be called inside clock.Test")
	wantFatal(t, runFake(func(ft *fakeT) { Wait(ft) }),
		"clock.Wait: must be called inside clock.Test")
}

func TestTimeCannotGoBackwards(t *testing.T) {
	Test(t, func(t *testing.T) {
		// Stand in for the bubble's t with a fake one, to observe the failure.
		inBubble := func(fn func(ft *fakeT)) []string {
			return runFake(func(ft *fakeT) {
				bubbles.Store(ft, struct{}{})
				defer bubbles.Delete(ft)
				fn(ft)
			})
		}
		wantFatal(t, inBubble(func(ft *fakeT) { Set(ft, time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC)) }),
			"is before the current fake time")
		wantFatal(t, inBubble(func(ft *fakeT) { Advance(ft, -time.Second) }),
			"time cannot go backwards")
	})
}
