package assert

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/lucian-augusto/doppel/match"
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

type myErr struct{ msg string }

func (e *myErr) Error() string { return e.msg }

// multiErr's Error panics when it is nil, like most slice errors.
type multiErr []error

func (m multiErr) Error() string { return m[0].Error() }

// wrapErr's methods panic on a nil receiver, as most do.
type wrapErr struct{ inner error }

func (e *wrapErr) Error() string { return "wrap: " + e.inner.Error() }
func (e *wrapErr) Unwrap() error { return e.inner }

type server struct {
	Name  string
	Ports []int
}

func TestAssertions(t *testing.T) {
	utc := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	brt := utc.In(time.FixedZone("BRT", -3*60*60))
	cfg, twin := &server{Name: "a"}, &server{Name: "a"}
	errNotFound := errors.New("not found")
	wrapped := fmt.Errorf("load o-1: %w", errNotFound)
	var nilErr *myErr
	var nilWrap *wrapErr
	var nilMulti error = multiErr(nil)
	var nilPtr *server
	var nilMap map[string]int

	tests := []struct {
		name  string
		check func(t testing.TB)
		want  string // empty: passes
	}{
		{"Equal", func(t testing.TB) { Equal(t, 3, 3) }, ""},
		{"Equal fails", func(t testing.TB) { Equal(t, 3, 4) }, "assert.Equal: actual 3, expected 4"},
		{"Equal times", func(t testing.TB) { Equal(t, utc, brt) }, ""},
		{"Equal pointers to equal values", func(t testing.TB) { Equal(t, cfg, twin) }, ""},
		{
			"Equal lists paths",
			func(t testing.TB) {
				Equal(t, server{Name: "biling", Ports: []int{1, 9091}}, server{Name: "billing", Ports: []int{1, 9090}})
			},
			"assert.Equal: values differ at 2 paths\n" +
				".Name: actual \"biling\", expected \"billing\"\n" +
				".Ports[1]: actual 9091, expected 9090",
		},
		{
			"Equal one path",
			func(t testing.TB) { Equal(t, []int{1}, []int{2}) },
			"assert.Equal: values differ at 1 path\n[0]: actual 1, expected 2",
		},
		{
			"Equal limits paths",
			func(t testing.TB) { Equal(t, make([]int, 12), []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}) },
			"assert.Equal: values differ at 12 paths\n[0]: actual 0, expected 1\n",
		},
		{
			"Equal with NaN keys",
			func(t testing.TB) { Equal(t, map[float64]int{math.NaN(): 1}, map[float64]int{math.NaN(): 1}) },
			"assert.Equal: values differ at 2 paths\n" +
				"[NaN]: actual 1, expected no entry\n" +
				"[NaN]: actual no entry, expected 1",
		},
		{
			"Equal labels the values themselves",
			func(t testing.TB) { Equal(t, []int{1, 2}, []int{1, 3, 4}) },
			"assert.Equal: values differ at 2 paths\n" +
				"value: actual length 2, expected length 3\n" +
				"[1]: actual 2, expected 3",
		},
		{
			"Equal on multi-line strings",
			func(t testing.TB) { Equal(t, "a\nb", "a\nc") },
			"assert.Equal: values differ at 1 path\n" + `line 2: actual "b", expected "c"`,
		},
		{
			"Equal on invalid UTF-8",
			func(t testing.TB) { Equal(t, "a\xffb", "a\xfeb") },
			`assert.Equal: actual "a\xffb", expected "a\xfeb"`,
		},
		{"NotEqual", func(t testing.TB) { NotEqual(t, "a", "b") }, ""},
		{
			"NotEqual fails",
			func(t testing.TB) { NotEqual(t, "a", "a") },
			`assert.NotEqual: actual and expected are both "a"`,
		},

		{"Same", func(t testing.TB) { Same(t, cfg, cfg) }, ""},
		{"Same nil", func(t testing.TB) { Same[server](t, nil, nil) }, ""},
		{
			"Same fails on equal values",
			func(t testing.TB) { Same(t, cfg, twin) },
			"assert.Same: actual (*assert.server)(0x",
		},
		{"NotSame", func(t testing.TB) { NotSame(t, cfg, twin) }, ""},
		{"NotSame fails", func(t testing.TB) { NotSame(t, cfg, cfg) }, "assert.NotSame: actual and expected are both"},

		{"True", func(t testing.TB) { True(t, true) }, ""},
		{"True fails", func(t testing.TB) { True(t, false) }, "assert.True: actual false"},
		{"False", func(t testing.TB) { False(t, false) }, ""},
		{"False fails", func(t testing.TB) { False(t, true) }, "assert.False: actual true"},

		{"Nil pointer", func(t testing.TB) { Nil(t, nilPtr) }, ""},
		{"Nil map", func(t testing.TB) { Nil(t, nilMap) }, ""},
		{"Nil error", func(t testing.TB) { Nil[error](t, nil) }, ""},
		{"Nil fails", func(t testing.TB) { Nil(t, []int{}) }, "assert.Nil: actual []int{}, expected nil"},
		{"Nil of an int", func(t testing.TB) { Nil(t, 0) }, "assert.Nil: actual int, which is never nil"},
		{
			"Nil of an error holding a nil pointer",
			func(t testing.TB) { Nil[error](t, nilErr) },
			"assert.Nil: actual error holding (*assert.myErr)(nil), expected nil: " +
				"an interface holding a nil pointer is not nil",
		},
		{"NotNil", func(t testing.TB) { NotNil(t, cfg) }, ""},
		{"NotNil fails", func(t testing.TB) { NotNil(t, nilPtr) }, "assert.NotNil: actual nil *assert.server"},

		{"Zero", func(t testing.TB) { Zero(t, server{}) }, ""},
		{"Zero fails", func(t testing.TB) { Zero(t, 5) }, "assert.Zero: actual 5, expected the zero int"},
		{"NotZero", func(t testing.TB) { NotZero(t, "x") }, ""},
		{"NotZero fails", func(t testing.TB) { NotZero(t, "") }, "assert.NotZero: actual the zero string"},

		{"NoError", func(t testing.TB) { NoError(t, nil) }, ""},
		{"NoError fails", func(t testing.TB) { NoError(t, errNotFound) }, `assert.NoError: actual error("not found")`},
		{
			"NoError with an error holding a nil pointer",
			func(t testing.TB) { NoError(t, nilErr) },
			"assert.NoError: actual error holding (*assert.myErr)(nil): an interface holding a nil pointer is not nil",
		},
		{"Error", func(t testing.TB) { Error(t, errNotFound) }, ""},
		{"Error fails", func(t testing.TB) { Error(t, nil) }, "assert.Error: actual nil, expected an error"},
		{"ErrorIs", func(t testing.TB) { ErrorIs(t, wrapped, errNotFound) }, ""},
		{
			"ErrorIs fails",
			func(t testing.TB) { ErrorIs(t, errors.New("not found"), errNotFound) },
			`assert.ErrorIs: actual error("not found"), expected error("not found") or an error wrapping it`,
		},
		{"ErrorContains", func(t testing.TB) { ErrorContains(t, wrapped, "o-1") }, ""},
		{
			"ErrorContains fails on nil",
			func(t testing.TB) { ErrorContains(t, nil, "o-1") },
			`assert.ErrorContains: actual nil, expected an error containing "o-1"`,
		},
		{"ErrorAs", func(t testing.TB) { _ = ErrorAs[*fs.PathError](t, fmt.Errorf("x: %w", &fs.PathError{})) }, ""},
		{
			"ErrorAs fails",
			func(t testing.TB) { _ = ErrorAs[*fs.PathError](t, errNotFound) },
			`assert.ErrorAs: actual error("not found"), ` +
				"expected an error of type *fs.PathError or an error wrapping one",
		},

		{
			"ErrorContains with an error holding a nil pointer",
			func(t testing.TB) { ErrorContains(t, nilErr, "x") },
			"assert.ErrorContains: actual error holding (*assert.myErr)(nil): " + holdsNilNote,
		},
		{
			"ErrorIs with an error holding a nil pointer",
			func(t testing.TB) { ErrorIs(t, nilWrap, errNotFound) },
			"assert.ErrorIs: actual error holding (*assert.wrapErr)(nil): " + holdsNilNote,
		},
		{
			"ErrorAs with an error holding a nil pointer",
			func(t testing.TB) { _ = ErrorAs[*myErr](t, nilErr) },
			"assert.ErrorAs: actual error holding (*assert.myErr)(nil): " + holdsNilNote,
		},
		{
			"NoError with an error holding a nil slice",
			func(t testing.TB) { NoError(t, nilMulti) },
			"assert.NoError: actual error holding (assert.multiErr)(nil): " + holdsNilNote,
		},
		{
			"ErrorContains with an error holding a nil slice",
			func(t testing.TB) { ErrorContains(t, nilMulti, "x") },
			"assert.ErrorContains: actual error holding (assert.multiErr)(nil): " + holdsNilNote,
		},
		{"That", func(t testing.TB) { That(t, "eu-west-1", match.HasPrefix("eu-")) }, ""},
		{
			"That fails",
			func(t testing.TB) { That(t, "us-east-1", match.HasPrefix("eu-")) },
			`assert.That: actual "us-east-1", expected HasPrefix("eu-")`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := run(tt.check)
			switch {
			case tt.want == "" && f.failed:
				t.Errorf("failed: %s", f.msg)
			case tt.want != "" && !f.failed:
				t.Errorf("passed, want failure %q", tt.want)
			case !strings.HasPrefix(f.msg, tt.want):
				t.Errorf("failure:\n%s\nwant it to start with:\n%s", f.msg, tt.want)
			}
			if f.helpers == 0 {
				t.Error("t.Helper not called: failures would point at package assert")
			}
		})
	}
}

// A failed assertion stops the test: the next line doesn't run.
func TestFailureStops(t *testing.T) {
	reached := false
	f := run(func(t testing.TB) {
		Equal(t, 1, 2)
		reached = true
	})
	if !f.failed || reached {
		t.Errorf("failed = %v, reached the next line = %v; want true, false", f.failed, reached)
	}
}

func TestErrorAsReturnsTheError(t *testing.T) {
	want := &fs.PathError{Op: "open", Path: "a.txt"}
	got := ErrorAs[*fs.PathError](t, fmt.Errorf("load: %w", want))
	Same(t, got, want)
}

// If the diff ever lists nothing for unequal values, the failure shows both
// values whole rather than "values differ at 0 paths".
func TestDifferencesWithoutPaths(t *testing.T) {
	got := differences(server{Name: "a"}, server{Name: "b"}, nil, 0)
	want := "values differ\n" +
		`actual   assert.server{Name:"a", Ports:[]int(nil)}` + "\n" +
		`expected assert.server{Name:"b", Ports:[]int(nil)}`
	if got != want {
		t.Errorf("differences =\n%s\nwant\n%s", got, want)
	}
}
