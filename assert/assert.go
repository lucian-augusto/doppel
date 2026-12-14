// Package assert checks values in tests, mocked or not:
//
//	assert.Equal(t, order.Total, 150)
//	assert.True(t, order.Paid)
//	assert.NoError(t, err)
//	assert.That(t, order.ID, match.HasPrefix("o-"))
//
// The value being checked comes first, then what it should be. Equal and
// NotEqual take two values of the same type, so comparing an int with a
// string doesn't compile.
//
// A failed assertion stops the test, like t.Fatal and JUnit's assertions: the
// lines after it usually depend on it. Like t.Fatal, assertions must be called
// from the test's goroutine. Failures are reported at the assertion's line,
// with what was expected and what was found:
//
//	config_test.go:14: assert.Equal: values differ at 2 paths
//	    .Name: actual "biling", expected "billing"
//	    .Ports[1]: actual 9091, expected 9090
//
// # Equal and Same
//
// Equal compares values: two different pointers to equal structs are Equal.
// It compares like reflect.DeepEqual, except that a value whose type has a
// method Equal(T) bool, such as time.Time or net.IP, is compared with that
// method, at every level of a struct, slice or map, unexported fields
// included: two times for the same instant in different time zones are
// Equal. Same compares identity: two pointers are Same only if they point to
// the same object. This is the difference between JUnit's assertEquals and
// assertSame.
package assert

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/lucian-augusto/doppel/internal/value"
	"github.com/lucian-augusto/doppel/match"
)

// maxDiffs is the most differences a failed Equal lists.
const maxDiffs = 10

// fail reports a failed assertion. It is the only place that decides what a
// failure does to the test.
func fail(t testing.TB, assertion, msg string) {
	t.Helper()
	t.Fatal("assert." + assertion + ": " + msg)
}

// Equal checks that actual equals expected (see "Equal and Same"). A failure
// lists the paths where they differ.
func Equal[T any](t testing.TB, actual, expected T) {
	t.Helper()
	if value.Equal(actual, expected) {
		return
	}
	diffs, more := value.Diff(actual, expected, maxDiffs)
	fail(t, "Equal", differences(actual, expected, diffs, more))
}

// differences describes how actual and expected, which aren't equal, differ.
func differences(actual, expected any, diffs []value.Difference, more int) string {
	switch {
	case len(diffs) == 0: // the diff missed it: show the values whole
		return fmt.Sprintf("values differ\nactual   %#v\nexpected %#v", actual, expected)
	case len(diffs) == 1 && diffs[0].Path == "":
		return fmt.Sprintf("actual %s, expected %s", diffs[0].Actual, diffs[0].Expected)
	}
	var b strings.Builder
	n := len(diffs) + more
	fmt.Fprintf(&b, "values differ at %d %s", n, plural(n, "path", "paths"))
	for _, d := range diffs {
		path := d.Path
		if path == "" {
			path = "value" // the values themselves, such as their lengths
		}
		fmt.Fprintf(&b, "\n%s: actual %s, expected %s", path, d.Actual, d.Expected)
	}
	if more > 0 {
		fmt.Fprintf(&b, "\nand %d more", more)
	}
	return b.String()
}

// NotEqual checks that actual doesn't equal expected (see "Equal and Same").
func NotEqual[T any](t testing.TB, actual, expected T) {
	t.Helper()
	if value.Equal(actual, expected) {
		fail(t, "NotEqual", fmt.Sprintf("actual and expected are both %s", value.Format(actual)))
	}
}

// Same checks that actual and expected point to the same object (see "Equal
// and Same"). Pointers to distinct zero-size values, such as two &struct{}{},
// may or may not be the same in Go.
func Same[T any](t testing.TB, actual, expected *T) {
	t.Helper()
	if actual == expected {
		return
	}
	msg := fmt.Sprintf("actual %s, expected %s", value.Format(actual), value.Format(expected))
	if actual != nil && expected != nil && value.Equal(*actual, *expected) {
		msg += ": equal values, but different objects"
	}
	fail(t, "Same", msg)
}

// NotSame checks that actual and expected don't point to the same object
// (see "Equal and Same").
func NotSame[T any](t testing.TB, actual, expected *T) {
	t.Helper()
	if actual == expected {
		fail(t, "NotSame", fmt.Sprintf("actual and expected are both %s", value.Format(actual)))
	}
}

// True checks that actual is true.
func True(t testing.TB, actual bool) {
	t.Helper()
	if !actual {
		fail(t, "True", "actual false")
	}
}

// False checks that actual is false.
func False(t testing.TB, actual bool) {
	t.Helper()
	if actual {
		fail(t, "False", "actual true")
	}
}

// Nil checks that actual is nil, as actual == nil would say. An interface,
// such as an error, holding a nil pointer is not nil, and fails with an
// explanation. A type that can't be nil, such as int, always fails.
func Nil[T any](t testing.TB, actual T) {
	t.Helper()
	switch nilness(actual) {
	case isNil:
	case neverNil:
		fail(t, "Nil", fmt.Sprintf("actual %s, which is never nil", typeName[T]()))
	case holdsNil:
		fail(t, "Nil", fmt.Sprintf("actual %s holding %s, expected nil: %s",
			typeName[T](), value.Format(any(actual)), holdsNilNote))
	default:
		fail(t, "Nil", fmt.Sprintf("actual %s, expected nil", value.Format(any(actual))))
	}
}

// NotNil checks that actual is not nil, as actual != nil would say.
func NotNil[T any](t testing.TB, actual T) {
	t.Helper()
	if nilness(actual) == isNil {
		fail(t, "NotNil", fmt.Sprintf("actual nil %s", typeName[T]()))
	}
}

// Zero checks that actual is the zero value of its type: 0, "", false, nil,
// or a struct or array of zero values.
func Zero[T any](t testing.TB, actual T) {
	t.Helper()
	if !reflect.ValueOf(&actual).Elem().IsZero() {
		fail(t, "Zero", fmt.Sprintf("actual %s, expected the zero %s", value.Format(any(actual)), typeName[T]()))
	}
}

// NotZero checks that actual is not the zero value of its type.
func NotZero[T any](t testing.TB, actual T) {
	t.Helper()
	if reflect.ValueOf(&actual).Elem().IsZero() {
		fail(t, "NotZero", fmt.Sprintf("actual the zero %s", typeName[T]()))
	}
}

// NoError checks that err is nil.
func NoError(t testing.TB, err error) {
	t.Helper()
	if err != nil && !holdingNil(t, "NoError", err) {
		fail(t, "NoError", "actual "+value.Format(err))
	}
}

// Error checks that err is not nil.
func Error(t testing.TB, err error) {
	t.Helper()
	if err == nil {
		fail(t, "Error", "actual nil, expected an error")
	}
}

// ErrorIs checks that errors.Is(err, target) is true: err is target, or
// wraps it. An error holding a nil pointer fails, with an explanation.
func ErrorIs(t testing.TB, err, target error) {
	t.Helper()
	if holdingNil(t, "ErrorIs", err) {
		return
	}
	if !errors.Is(err, target) {
		fail(t, "ErrorIs", fmt.Sprintf("actual %s, expected %s or an error wrapping it",
			value.Format(err), value.Format(target)))
	}
}

// ErrorContains checks that err is not nil and its message contains substr.
// An error holding a nil pointer fails, with an explanation.
func ErrorContains(t testing.TB, err error, substr string) {
	t.Helper()
	if holdingNil(t, "ErrorContains", err) {
		return
	}
	if err == nil || !strings.Contains(err.Error(), substr) {
		fail(t, "ErrorContains", fmt.Sprintf("actual %s, expected an error containing %q", value.Format(err), substr))
	}
}

// ErrorAs checks that err is, or wraps, an error of type E, and returns it,
// as errors.AsType does:
//
//	notFound := assert.ErrorAs[*NotFoundError](t, err)
//	assert.Equal(t, notFound.ID, "o-1")
//
// An error holding a nil pointer fails, with an explanation, though
// errors.AsType would return the nil pointer.
func ErrorAs[E error](t testing.TB, err error) E {
	t.Helper()
	if holdingNil(t, "ErrorAs", err) {
		var zero E
		return zero
	}
	e, ok := errors.AsType[E](err)
	if !ok {
		fail(t, "ErrorAs", fmt.Sprintf("actual %s, expected an error of type %s or an error wrapping one",
			value.Format(err), typeName[E]()))
	}
	return e
}

// That checks that actual satisfies the matcher m, from package match:
//
//	assert.That(t, region, match.HasPrefix("eu-"))
//	assert.That(t, retries, match.Between(1, 3))
func That[T any](t testing.TB, actual T, m match.Matcher[T]) {
	t.Helper()
	if !m.Matches(actual) {
		fail(t, "That", fmt.Sprintf("actual %s, expected %s", value.Format(any(actual)), m))
	}
}

// ---------------------------------------------------------------------------
// Helpers

type nilState int

const (
	notNil   nilState = iota
	isNil             // v == nil
	holdsNil          // an interface holding a nil pointer, map, slice...: not nil
	neverNil          // a type that can't be nil
)

const holdsNilNote = "an interface holding a nil pointer is not nil"

// nilness tells whether v == nil, for any T.
func nilness[T any](v T) nilState {
	rv := reflect.ValueOf(&v).Elem()
	switch rv.Kind() {
	case reflect.Interface:
		if rv.IsNil() {
			return isNil
		}
		if e := rv.Elem(); canBeNil(e.Kind()) && e.IsNil() {
			return holdsNil
		}
		return notNil
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		if rv.IsNil() {
			return isNil
		}
		return notNil
	default:
		return neverNil
	}
}

// holdingNil fails the assertion and returns true if err is an interface
// holding a nil pointer, which is not nil, and whose methods, such as Error
// and Unwrap, usually panic.
func holdingNil(t testing.TB, assertion string, err error) bool {
	t.Helper()
	if nilness(err) != holdsNil {
		return false
	}
	fail(t, assertion, fmt.Sprintf("actual error holding %s: %s", value.Format(any(err)), holdsNilNote))
	return true
}

func canBeNil(k reflect.Kind) bool {
	switch k {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Chan, reflect.Func, reflect.UnsafePointer:
		return true
	}
	return false
}

func typeName[T any]() string { return reflect.TypeFor[T]().String() }

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
