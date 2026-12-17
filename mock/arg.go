package mock

import "github.com/lucian-augusto/doppel/match"

// ArgMatcher is the type-erased form of a Matcher, used by generated mocks
// to hand matchers for all of a method's parameters to the generic core.
//
// Obtain one with ArgOf or Value; it cannot be implemented outside this
// package.
//
// For generated code: tests don't use it directly.
type ArgMatcher interface {
	matchAny(v any) bool
	capture(v any)
	String() string
}

// ArgOf erases the type of m so generated code can pass it to Method.Expect.
//
// For generated code: tests don't use it directly.
func ArgOf[T any](m Matcher[T]) ArgMatcher { return typedArg[T]{m: m} }

// Value is shorthand for ArgOf(match.Equal(v)): the argument must equal v.
//
// For generated code: tests don't use it directly.
func Value[T any](v T) ArgMatcher { return ArgOf(match.Equal(v)) }

type typedArg[T any] struct{ m Matcher[T] }

func (a typedArg[T]) matchAny(v any) bool {
	tv, ok := v.(T)
	if !ok && v != nil {
		return false
	}
	return a.m.Matches(tv)
}

func (a typedArg[T]) capture(v any) {
	c, ok := a.m.(interface{ record(T) })
	if !ok {
		return
	}
	tv, _ := v.(T)
	c.record(tv)
}

func (a typedArg[T]) String() string { return a.m.String() }

func matchAll(ms []ArgMatcher, vals []any) bool {
	if len(ms) != len(vals) {
		return false
	}
	for i, m := range ms {
		if !m.matchAny(vals[i]) {
			return false
		}
	}
	return true
}
