package mock

import (
	"github.com/lucian-augusto/doppel/match"

	"context"
	"errors"
	"fmt"
	"testing"
)

// The cost of a mock call. Arguments without slices or maps are never
// copied; for those with them, compare the default (copied) with
// RecordAsPassed (shared). See "Recorded arguments" in the package docs.
//
//	go test -run '^$' -bench . -benchmem ./mock

func BenchmarkCallWithoutSlices(b *testing.B) {
	g := newGreeter(b)
	g.on(match.Any[string](), match.Any[int]()).AnyTimes().Return(ret("hi", nil))
	for b.Loop() {
		_, _ = g.Greet("bob", 1)
	}
}

func BenchmarkCallWithSlice(b *testing.B) {
	for _, size := range []int{64, 4 << 10, 1 << 20} {
		for _, mode := range []struct {
			name string
			opts []Option
		}{{"copied", nil}, {"RecordAsPassed", []Option{RecordAsPassed()}}} {
			b.Run(fmt.Sprintf("%dB/%s", size, mode.name), func(b *testing.B) {
				s := newStore(b, mode.opts...)
				s.on(
					match.Any[string](),
					match.Any[[]byte](),
					match.Any[map[string]string](),
				).AnyTimes().Return(
					storeRets{},
				)
				buf := make([]byte, size)
				for b.Loop() {
					_ = s.Store("k", buf, nil)
				}
			})
		}
	}
}

// Contexts and errors are interfaces, so methods taking them are checked on
// each call; the values inside are usually pointers, with nothing to copy.
func BenchmarkSnapshotContextAndError(b *testing.B) {
	type args struct {
		Ctx context.Context
		ID  string
		Err error
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := args{Ctx: ctx, ID: "o-1", Err: errors.New("x")}
	for b.Loop() {
		_ = snapshot(a)
	}
}

func BenchmarkSnapshotNested(b *testing.B) {
	type item struct {
		ID   string
		Tags []string
	}
	type args struct {
		Items []item
		Meta  map[string]string
	}
	for _, n := range []int{1, 10, 100} {
		a := args{Meta: map[string]string{"a": "1", "b": "2"}}
		for range n {
			a.Items = append(a.Items, item{ID: "x", Tags: []string{"t1", "t2"}})
		}
		b.Run(fmt.Sprintf("%d-items", n), func(b *testing.B) {
			for b.Loop() {
				_ = snapshot(a)
			}
		})
	}
}
