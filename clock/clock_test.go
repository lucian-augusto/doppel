package clock

import (
	"testing"
	"time"
)

// The real clock runs inside a bubble here, so its waits are instant and
// exact: this checks it delegates to the time package.
func TestRealClock(t *testing.T) {
	Test(t, func(t *testing.T) {
		c := Real()
		start := c.Now()

		c.Sleep(time.Second)
		<-c.After(time.Second)
		<-c.NewTimer(time.Second).C()

		fired := make(chan struct{})
		c.AfterFunc(time.Second, func() { close(fired) })
		<-fired

		tk := c.NewTicker(time.Second)
		<-tk.C()
		tk.Stop()

		if got := c.Since(start); got != 5*time.Second {
			t.Errorf("Since = %s, want 5s", got)
		}
		if got := c.Until(start.Add(time.Minute)); got != 55*time.Second {
			t.Errorf("Until = %s, want 55s", got)
		}

		tm := c.NewTimer(time.Hour)
		if !tm.Stop() {
			t.Error("Stop on a pending timer = false")
		}
		if tm.Reset(time.Second) {
			t.Error("Reset on a stopped timer = true")
		}
		<-tm.C()
	})
}

func TestRealTickerReset(t *testing.T) {
	Test(t, func(t *testing.T) {
		c := Real()
		tk := c.NewTicker(time.Hour)
		defer tk.Stop()
		tk.Reset(time.Second)

		start := c.Now()
		<-tk.C()
		if got := c.Since(start); got != time.Second {
			t.Errorf("first tick after %s, want 1s", got)
		}
	})
}
