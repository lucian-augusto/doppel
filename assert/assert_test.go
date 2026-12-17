package assert

import (
	"encoding/json"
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

// fakeT records what an assertion reports. Fatal stops the check, as
// testing.T's does, by panicking with stopCheck, which run recovers: the
// checks run on the test's goroutine, without a goroutine each.
type fakeT struct {
	testing.TB
	msg      string
	errors   []string // from Error, which doesn't stop
	failed   bool
	helpers  int
	cleanups []func()
}

// Cleanup keeps f for the test to run, with cleanup.
func (f *fakeT) Cleanup(c func()) { f.cleanups = append(f.cleanups, c) }

// FailNow stops the check, as Fatal does.
func (f *fakeT) FailNow() {
	f.failed = true
	panic(stopCheck{})
}

// cleanup runs the functions registered with Cleanup, last first, each as
// a check.
func (f *fakeT) cleanup() {
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		run(func(testing.TB) { f.cleanups[i]() })
	}
}

// stopCheck is what fakeT.Fatal panics with.
type stopCheck struct{}

func (f *fakeT) Helper() { f.helpers++ }

func (f *fakeT) Error(args ...any) {
	f.failed = true
	f.errors = append(f.errors, fmt.Sprint(args...))
}

func (f *fakeT) Failed() bool { return f.failed }

func (f *fakeT) Fatal(args ...any) {
	f.failed = true
	f.msg = fmt.Sprint(args...)
	panic(stopCheck{})
}

// run runs check with a fakeT and returns it once check returns or stops.
func run(check func(t testing.TB)) (f *fakeT) {
	f = &fakeT{}
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(stopCheck); !ok {
				panic(r)
			}
		}
	}()
	check(f)
	return f
}

type myErr struct{ msg string }

// nilMyErr returns a nil *myErr as an error, which is not nil.
func nilMyErr() error {
	var e *myErr
	return e
}

func (e *myErr) Error() string { return e.msg }

// multiErr's Error panics when it is nil, like most slice errors.
type multiErr []error

func (m multiErr) Error() string { return m[0].Error() }

// wrapErr's methods panic on a nil receiver, as most do.
type wrapErr struct{ inner error }

func (e *wrapErr) Error() string { return "wrap: " + e.inner.Error() }
func (e *wrapErr) Unwrap() error { return e.inner }

// jsonData is decoded JSON, whose values are interfaces.
var jsonData = func() map[string]any {
	var m map[string]any
	if err := json.Unmarshal(
		[]byte(`{"name":"doppel","count":0,"tags":["a","b"],"meta":{"k":1},"empty":[],"errors":null}`),
		&m,
	); err != nil {
		panic(err)
	}
	return m
}()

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
		{"Zero of a nil interface", func(t testing.TB) { Zero(t, any(nil)) }, ""},
		{"Zero of a nil error", func(t testing.TB) { Zero(t, error(nil)) }, ""},
		{
			"Zero of an interface holding zero",
			func(t testing.TB) { Zero(t, jsonData["count"]) },
			"assert.Zero: actual 0 (float64), expected nil interface {}: an interface holding a value is not nil",
		},
		{
			"Zero of an error holding a nil pointer",
			func(t testing.TB) { Zero(t, nilMyErr()) },
			"assert.Zero: actual error holding (*assert.myErr)(nil), expected nil: " + holdsNilNote,
		},
		{"NotZero of an interface holding zero", func(t testing.TB) { NotZero(t, jsonData["count"]) }, ""},
		{"NotZero of an error holding a nil pointer", func(t testing.TB) { NotZero(t, nilMyErr()) }, ""},
		{
			"NotZero of a nil interface",
			func(t testing.TB) { NotZero(t, jsonData["missing"]) },
			"assert.NotZero: actual nil interface {}",
		},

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
		{"HasLength", func(t testing.TB) { HasLength(t, []int{1, 2}, 2) }, ""},
		{"HasLength of a string", func(t testing.TB) { HasLength(t, "héllo", 6) }, ""}, // bytes, like len
		{"HasLength of a map", func(t testing.TB) { HasLength(t, map[string]int{"a": 1}, 1) }, ""},
		{
			"HasLength fails",
			func(t testing.TB) { HasLength(t, []int{1, 2, 3}, 2) },
			"assert.HasLength: actual length 3, expected 2: []int{1, 2, 3}",
		},
		{
			"HasLength of an int",
			func(t testing.TB) { HasLength(t, 5, 1) },
			"assert.HasLength: actual int, which has no length",
		},
		{"Len, deprecated", func(t testing.TB) { Len(t, []int{1, 2}, 2) }, ""},
		{
			"Len fails",
			func(t testing.TB) { Len(t, []int{1}, 2) },
			"assert.HasLength: actual length 1, expected 2: []int{1}",
		},
		{"Empty", func(t testing.TB) { Empty(t, "") }, ""},
		{"Empty nil slice", func(t testing.TB) { Empty(t, []int(nil)) }, ""},
		{
			"Empty fails",
			func(t testing.TB) { Empty(t, []string{"a"}) },
			`assert.Empty: actual length 1, expected empty: []string{"a"}`,
		},
		{
			"Empty of a struct",
			func(t testing.TB) { Empty(t, server{}) },
			"assert.Empty: actual assert.server, which has no length",
		},
		{"NotEmpty", func(t testing.TB) { NotEmpty(t, map[int]int{1: 1}) }, ""},
		{"NotEmpty fails", func(t testing.TB) { NotEmpty(t, []int{}) }, "assert.NotEmpty: actual empty []int{}"},
		// Interfaces, as in decoded JSON: the value they hold has the length.
		{"HasLength of an interface holding a slice", func(t testing.TB) { HasLength(t, jsonData["tags"], 2) }, ""},
		{"HasLength of an interface holding a map", func(t testing.TB) { HasLength(t, jsonData["meta"], 1) }, ""},
		{"HasLength of an interface holding a string", func(t testing.TB) { HasLength(t, jsonData["name"], 6) }, ""},
		{"Empty of an interface holding an empty slice", func(t testing.TB) { Empty(t, jsonData["empty"]) }, ""},
		{"NotEmpty of an interface", func(t testing.TB) { NotEmpty(t, jsonData["tags"]) }, ""},
		{
			"HasLength of an interface fails",
			func(t testing.TB) { HasLength(t, jsonData["tags"], 1) },
			`assert.HasLength: actual length 2, expected 1: []interface {}{"a", "b"}`,
		},
		{"HasLength of JSON null", func(t testing.TB) { HasLength(t, jsonData["errors"], 0) }, ""},
		{"HasLength of a missing key", func(t testing.TB) { HasLength(t, jsonData["missing"], 0) }, ""},
		{
			"HasLength of a nil interface fails",
			func(t testing.TB) { HasLength(t, jsonData["missing"], 2) },
			"assert.HasLength: actual nil interface {}, expected length 2",
		},
		{"Empty of JSON null", func(t testing.TB) { Empty(t, jsonData["errors"]) }, ""},
		{"Empty of a missing key", func(t testing.TB) { Empty(t, jsonData["missing"]) }, ""},
		{
			"NotEmpty of JSON null",
			func(t testing.TB) { NotEmpty(t, jsonData["errors"]) },
			"assert.NotEmpty: actual nil interface {}",
		},
		{
			"Empty of an interface holding a number",
			func(t testing.TB) { Empty(t, jsonData["count"]) },
			"assert.Empty: actual interface {}, which has no length",
		},

		{"Contains", func(t testing.TB) { Contains(t, []string{"a", "b"}, "b") }, ""},
		{"Contains times", func(t testing.TB) { Contains(t, []time.Time{utc}, brt) }, ""},
		{
			"Contains fails",
			func(t testing.TB) { Contains(t, []string{"a"}, "b") },
			`assert.Contains: actual []string{"a"}, expected it to contain "b"`,
		},
		{"ContainsKey", func(t testing.TB) { ContainsKey(t, map[string]int{"a": 0}, "a") }, ""},
		{
			"ContainsKey fails",
			func(t testing.TB) { ContainsKey(t, map[string]int{"a": 1}, "b") },
			`assert.ContainsKey: actual map[string]int{"a":1}, expected a key "b"`,
		},
		{"ElementsMatch", func(t testing.TB) { ElementsMatch(t, []int{3, 1, 2, 1}, []int{1, 1, 2, 3}) }, ""},
		{"ElementsMatch nil and empty", func(t testing.TB) { ElementsMatch(t, nil, []int{}) }, ""},
		{"ElementsMatch times", func(t testing.TB) { ElementsMatch(t, []time.Time{utc}, []time.Time{brt}) }, ""},
		{
			"ElementsMatch fails",
			func(t testing.TB) { ElementsMatch(t, []string{"a", "a", "d"}, []string{"a", "b", "c"}) },
			"assert.ElementsMatch: elements differ\n" + `missing: "b", "c"` + "\n" + `unexpected: "a", "d"`,
		},
		{
			"ElementsMatch limits the list",
			func(t testing.TB) { ElementsMatch(t, nil, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}) },
			"assert.ElementsMatch: elements differ\nmissing: 1, 2, 3, 4, 5, 6, 7, 8, 9, 10 and 2 more",
		},

		{"Panics", func(t testing.TB) { Panics(t, func() { panic("boom") }) }, ""},
		{"Panics with nil", func(t testing.TB) { Panics(t, func() { panic(nil) }) }, ""},
		{"Panics fails", func(t testing.TB) { Panics(t, func() {}) }, "assert.Panics: actual no panic, expected one"},
		{
			"PanicsWith",
			func(t testing.TB) { PanicsWith(t, func() { panic("empty input") }, match.ContainsSubstring("empty")) },
			"",
		},
		{
			"PanicsWith an error",
			func(t testing.TB) { PanicsWith(t, func() { panic(wrapped) }, match.ErrorIs(errNotFound)) },
			"",
		},
		{
			"PanicsWith fails without a panic",
			func(t testing.TB) { PanicsWith(t, func() {}, match.ContainsSubstring("x")) },
			`assert.PanicsWith: actual no panic, expected one with ContainsSubstring("x")`,
		},
		{
			"PanicsWith fails on the type",
			func(t testing.TB) { PanicsWith(t, func() { panic(42) }, match.ContainsSubstring("x")) },
			`assert.PanicsWith: actual panic with 42 (int), expected a string: ContainsSubstring("x")`,
		},
		{
			"PanicsWith fails on the matcher",
			func(t testing.TB) { PanicsWith(t, func() { panic("boom") }, match.ContainsSubstring("x")) },
			`assert.PanicsWith: actual panic with "boom", expected ContainsSubstring("x")`,
		},
		{"That", func(t testing.TB) { That(t, "eu-west-1", match.HasPrefix("eu-")) }, ""},
		{"That CloseTo", func(t testing.TB) { That(t, 0.1+0.2, match.CloseTo(0.3, 1e-9)) }, ""},
		{
			"That CloseTo fails",
			func(t testing.TB) { That(t, 0.31, match.CloseTo(0.3, 1e-9)) },
			"assert.That: actual 0.31, expected CloseTo(0.3, 1e-09)",
		},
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

func TestPanicsReturnsTheValue(t *testing.T) {
	Equal(t, Panics(t, func() { panic("boom") }), any("boom"))
}

// A function that stops its goroutine with runtime.Goexit, as t.Fatal does,
// didn't panic: Panics doesn't report it as a panic, and the goroutine still
// stops.
func TestPanicsLetsGoexitThrough(t *testing.T) {
	reported, after := false, false
	done := make(chan struct{})
	go func() {
		defer close(done)
		f := &fakeT{}
		defer func() { reported = f.failed }()
		Panics(f, runtime.Goexit)
		after = true
	}()
	<-done
	if reported || after {
		t.Errorf("reported = %v, ran after Panics = %v; want false, false", reported, after)
	}
}
