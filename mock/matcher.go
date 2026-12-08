package mock

import (
	"fmt"
	"reflect"
)

// Matcher decides whether an argument of type T satisfies an expectation.
//
// Implement it to build custom matchers; the String method is used in
// failure messages, so describe what the matcher expects.
type Matcher[T any] interface {
	Matches(v T) bool
	String() string
}

// Eq matches values deeply equal to want (using reflect.DeepEqual).
func Eq[T any](want T) Matcher[T] { return eqMatcher[T]{want: want} }

type eqMatcher[T any] struct{ want T }

func (m eqMatcher[T]) Matches(v T) bool { return reflect.DeepEqual(m.want, v) }
func (m eqMatcher[T]) String() string   { return formatValue(m.want) }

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
