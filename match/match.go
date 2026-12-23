// Package match provides matchers: values that decide whether another value
// satisfies an expectation and describe that expectation in failure messages.
//
// The same matchers serve mock stubs and verifications in package mock and
// assertions in package assert:
//
//	repo.When().SaveMatching(match.HasPrefix("order-")).Return(nil)
//	repo.Verify().SaveMatching(match.Same(order))
//
// Implement Matcher to write your own.
//
// # Equal and Same
//
// Eq compares values: two different pointers to equal structs match, and so
// do two time.Time values for the same instant in different time zones. Same
// compares identity: it matches only the very pointer it was given. This is
// the difference between JUnit's assertEquals and assertSame, or Mockito's
// eq() and same().
//
// Eq compares like reflect.DeepEqual, with one difference: a value whose type
// has a method Equal(T) bool, such as time.Time or net.IP, is compared with
// that method, at every level of a struct, slice or map, unexported fields
// included.
//
// # Types of your own
//
// A matcher's type must be the argument's: a mocked method taking an OrderID,
// declared as type OrderID string, needs a Matcher[OrderID]. The string
// matchers work for such types. Go infers their type from the argument, so
// name the type or convert the argument:
//
//	repo.When().FindMatching(match.HasPrefix[OrderID]("o-"))
//	repo.When().FindMatching(match.HasPrefix(OrderID("o-")))
package match

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/lucian-augusto/doppel/internal/value"
)

// Matcher decides whether an argument of type T satisfies an expectation.
//
// Implement it to build custom matchers; the String method is used in
// failure messages, so describe what the matcher expects.
type Matcher[T any] interface {
	Matches(v T) bool
	String() string
}

// Eq matches values equal to want: deeply equal, using a type's Equal
// method where it has one (see "Equal and Same").
func Eq[T any](want T) Matcher[T] { return eqMatcher[T]{want: want} }

type eqMatcher[T any] struct{ want T }

func (m eqMatcher[T]) Matches(v T) bool { return value.Equal(m.want, v) }
func (m eqMatcher[T]) String() string   { return value.Format(m.want) }

// Same matches the pointer p itself, not a copy of the value it points to
// (see "Equal and Same").
//
// Pointers to distinct zero-size values, such as two &struct{}{}, may or may
// not be equal in Go, so Same can't tell them apart reliably.
func Same[T any](p *T) Matcher[*T] {
	return described(func(v *T) bool { return v == p }, "Same", p)
}

// Any matches every value of type T.
func Any[T any]() Matcher[T] { return anyMatcher[T]{} }

type anyMatcher[T any] struct{}

func (anyMatcher[T]) Matches(T) bool { return true }
func (anyMatcher[T]) String() string { return fmt.Sprintf("Any[%s]", reflect.TypeFor[T]()) }

// That matches values for which pred returns true. desc describes the
// condition in failure messages, e.g. That("non-empty", ...).
func That[T any](desc string, pred func(T) bool) Matcher[T] {
	return thatMatcher[T]{desc: desc, pred: pred}
}

type thatMatcher[T any] struct {
	desc string
	pred func(T) bool
}

func (m thatMatcher[T]) Matches(v T) bool { return m.pred(v) }
func (m thatMatcher[T]) String() string   { return fmt.Sprintf("That(%q)", m.desc) }

// Not inverts m.
func Not[T any](m Matcher[T]) Matcher[T] { return notMatcher[T]{inner: m} }

type notMatcher[T any] struct{ inner Matcher[T] }

func (m notMatcher[T]) Matches(v T) bool { return !m.inner.Matches(v) }
func (m notMatcher[T]) String() string   { return "Not(" + m.inner.String() + ")" }

// describedMatcher matches values for which pred returns true, and
// describes itself as desc.
type describedMatcher[T any] struct {
	desc string
	pred func(T) bool
}

func (m describedMatcher[T]) Matches(v T) bool { return m.pred(v) }
func (m describedMatcher[T]) String() string   { return m.desc }

func described[T any](pred func(T) bool, name string, args ...any) Matcher[T] {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = value.Format(a)
	}
	return describedMatcher[T]{desc: name + "(" + strings.Join(parts, ", ") + ")", pred: pred}
}

// ---------------------------------------------------------------------------
// Strings: generic over ~string, see "Types of your own" in the package doc.

// HasPrefix matches strings that start with prefix. For a string type of your
// own, name it: match.HasPrefix[OrderID]("o-").
func HasPrefix[S ~string](prefix S) Matcher[S] {
	return described(func(s S) bool { return strings.HasPrefix(string(s), string(prefix)) }, "HasPrefix", prefix)
}

// HasSuffix matches strings that end with suffix.
func HasSuffix[S ~string](suffix S) Matcher[S] {
	return described(func(s S) bool { return strings.HasSuffix(string(s), string(suffix)) }, "HasSuffix", suffix)
}

// ContainsSubstring matches strings that contain substr.
func ContainsSubstring[S ~string](substr S) Matcher[S] {
	return described(func(s S) bool { return strings.Contains(string(s), string(substr)) }, "ContainsSubstring", substr)
}

// MatchesRegexp matches strings that contain a match of the regular
// expression pattern. Anchor it with ^ and $ to match the whole string. It
// panics if pattern doesn't compile.
//
// The pattern has the type of the strings matched, so that Go can infer it:
// match.MatchesRegexp[OrderID]("^o-[0-9]+$") for a string type of your own.
func MatchesRegexp[S ~string](pattern S) Matcher[S] {
	re, err := regexp.Compile(string(pattern))
	if err != nil {
		panic(fmt.Sprintf("doppel: MatchesRegexp(%q): %v", pattern, err))
	}
	return described(func(s S) bool { return re.MatchString(string(s)) }, "MatchesRegexp", pattern)
}

// ---------------------------------------------------------------------------
// Numbers and other ordered values

// GreaterThan matches values greater than n.
func GreaterThan[T cmp.Ordered](n T) Matcher[T] {
	return described(func(v T) bool { return v > n }, "GreaterThan", n)
}

// GreaterThanOrEqual matches values greater than or equal to n.
func GreaterThanOrEqual[T cmp.Ordered](n T) Matcher[T] {
	return described(func(v T) bool { return v >= n }, "GreaterThanOrEqual", n)
}

// LessThan matches values less than n.
func LessThan[T cmp.Ordered](n T) Matcher[T] {
	return described(func(v T) bool { return v < n }, "LessThan", n)
}

// LessThanOrEqual matches values less than or equal to n.
func LessThanOrEqual[T cmp.Ordered](n T) Matcher[T] {
	return described(func(v T) bool { return v <= n }, "LessThanOrEqual", n)
}

// Between matches values from low to high, both included. It panics if low
// is greater than high.
func Between[T cmp.Ordered](low, high T) Matcher[T] {
	if low > high {
		panic(fmt.Sprintf("doppel: Between(%s, %s): low is greater than high", value.Format(low), value.Format(high)))
	}
	return described(func(v T) bool { return v >= low && v <= high }, "Between", low, high)
}

// CloseTo matches floating-point values within delta of x, both ends
// included, for results that rounding makes inexact, such as 0.1+0.2. An
// infinity matches the same infinity; NaN matches nothing. It panics if
// delta is negative or NaN.
//
//	assert.That(t, total, match.CloseTo(0.3, 1e-9))
func CloseTo[T ~float32 | ~float64](x, delta T) Matcher[T] {
	if delta < 0 || math.IsNaN(float64(delta)) {
		panic(fmt.Sprintf("doppel: CloseTo(%s, %s): delta must be 0 or more",
			value.Format(x), value.Format(delta)))
	}
	return described(func(v T) bool {
		return v == x || math.Abs(float64(v)-float64(x)) <= float64(delta)
	}, "CloseTo", x, delta)
}

// ---------------------------------------------------------------------------
// Collections

// HasLength matches strings, slices, arrays, maps and channels of length n.
// T is the argument's type, as in match.HasLength[[]string](2). It panics if
// T has no length.
func HasLength[T any](n int) Matcher[T] {
	switch k := reflect.TypeFor[T]().Kind(); k {
	case reflect.String, reflect.Slice, reflect.Array, reflect.Map, reflect.Chan:
	default:
		panic(fmt.Sprintf("doppel: HasLength[%s]: %s has no length", reflect.TypeFor[T](), reflect.TypeFor[T]()))
	}
	return described(func(v T) bool { return reflect.ValueOf(v).Len() == n }, "HasLength", n)
}

// Contains matches slices holding an element equal to elem, compared like
// Eq.
//
// Its type is Matcher[[]E], so it doesn't fit a slice type of your own, such
// as a mocked method's parameter of type Items, declared as type Items []Item:
// Go can't infer Items from elem. Wrap it in That, which keeps its comparison:
//
//	repo.When().SaveAllMatching(match.That("holds the book", func(items Items) bool {
//		return match.Contains(book).Matches(items)
//	}))
func Contains[E any](elem E) Matcher[[]E] {
	return described(func(s []E) bool {
		return slices.ContainsFunc(s, func(e E) bool { return value.Equal(e, elem) })
	}, "Contains", elem)
}

// ---------------------------------------------------------------------------
// Errors

// ErrorIs matches errors for which errors.Is(err, target) is true: target
// itself, or an error wrapping it.
func ErrorIs(target error) Matcher[error] {
	return described(func(err error) bool { return errors.Is(err, target) }, "ErrorIs", target)
}

// ---------------------------------------------------------------------------
// Contexts

// Context returns t.Context() carrying a hidden marker, for DerivedFrom. Pass
// it to the code under test, and check with DerivedFrom that the contexts the
// code passes on are built from it, not from context.Background():
//
//	ctx := match.Context(t)
//	svc.Load(ctx, "o-1")
//	repo.Verify().GetMatching(match.DerivedFrom(ctx), match.Eq("o-1")).Once()
func Context(t testing.TB) context.Context {
	return context.WithValue(t.Context(), contextKey{}, &contextMarker{test: t.Name()})
}

type contextKey struct{}

// contextMarker is the value Context hides in its context: each call makes
// a new one, compared by address.
type contextMarker struct{ test string }

// DerivedFrom matches contexts built from ctx, which must come from Context
// or be built from one: ctx itself, and every context derived from it with
// WithCancel, WithTimeout, WithDeadline, WithValue and the like, however
// deep. It rejects context.Background(), context.TODO() and contexts built
// from them, or from another call of Context. Code that drops its caller's
// context, losing its cancellation, deadline and values, fails it.
//
// It recognises a derived context by the marker Context hid in it, which
// every derived context keeps. So it matches every context built from the
// same call of Context, ctx's siblings included, and it can't tell
// context.WithoutCancel(ctx) apart: that keeps ctx's values but drops its
// cancellation. DerivedFrom panics if ctx doesn't come from Context.
func DerivedFrom(ctx context.Context) Matcher[context.Context] {
	var marker *contextMarker
	if ctx != nil {
		marker, _ = ctx.Value(contextKey{}).(*contextMarker)
	}
	if marker == nil {
		panic("doppel: DerivedFrom: the context doesn't come from match.Context: create it with match.Context(t)")
	}
	return describedMatcher[context.Context]{
		desc: fmt.Sprintf("DerivedFrom(match.Context of %s)", marker.test),
		pred: func(c context.Context) bool { return c != nil && c.Value(contextKey{}) == any(marker) },
	}
}

// ---------------------------------------------------------------------------
// Combining matchers

// And matches values that satisfy every matcher.
func And[T any](first Matcher[T], rest ...Matcher[T]) Matcher[T] {
	return combined(first, rest, "And", func(ms []Matcher[T], v T) bool {
		return !slices.ContainsFunc(ms, func(m Matcher[T]) bool { return !m.Matches(v) })
	})
}

// Or matches values that satisfy at least one matcher.
func Or[T any](first Matcher[T], rest ...Matcher[T]) Matcher[T] {
	return combined(first, rest, "Or", func(ms []Matcher[T], v T) bool {
		return slices.ContainsFunc(ms, func(m Matcher[T]) bool { return m.Matches(v) })
	})
}

func combined[T any](first Matcher[T], rest []Matcher[T], name string, match func([]Matcher[T], T) bool) Matcher[T] {
	ms := append([]Matcher[T]{first}, rest...)
	parts := make([]string, len(ms))
	for i, m := range ms {
		parts[i] = m.String()
	}
	return describedMatcher[T]{
		desc: name + "(" + strings.Join(parts, ", ") + ")",
		pred: func(v T) bool { return match(ms, v) },
	}
}
