//go:build diagpanic

package assert

import (
	"fmt"
	"testing"
)

type fakeT struct {
	testing.TB
	msg     string
	failed  bool
	helpers int
}

type stop struct{}

func (f *fakeT) Helper() { f.helpers++ }

func (f *fakeT) Fatal(args ...any) {
	f.failed = true
	f.msg = fmt.Sprint(args...)
	panic(stop{})
}

func run(check func(t testing.TB)) (f *fakeT) {
	f = &fakeT{}
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(stop); !ok {
				panic(r)
			}
		}
	}()
	check(f)
	return f
}
