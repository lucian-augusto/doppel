//go:build !diagpanic

package assert

import (
	"fmt"
	"runtime"
	"testing"
)

// fakeT records what an assertion reports. Fatal stops the assertion's
// goroutine, as testing.T's does.
type fakeT struct {
	testing.TB
	msg     string
	failed  bool
	helpers int
}

func (f *fakeT) Helper() { f.helpers++ }

func (f *fakeT) Fatal(args ...any) {
	f.failed = true
	f.msg = fmt.Sprint(args...)
	runtime.Goexit()
}

// run runs check with a fakeT and returns it once check returns or stops.
func run(check func(t testing.TB)) *fakeT {
	f := &fakeT{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		check(f)
	}()
	<-done
	return f
}

