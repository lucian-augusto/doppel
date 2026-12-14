package mock

import (
	"cmp"

	"github.com/lucian-augusto/doppel/match"
)

// Matcher decides whether an argument of type T satisfies an expectation.
// It is the same type as match.Matcher: generated mocks take it, and package
// match provides the matchers.
type Matcher[T any] = match.Matcher[T]

// The matchers below moved to package match, and will be removed from
// package mock in the next release. Run "go fix ./..." to move your code
// to them.

// Eq is match.Eq.
//
// Deprecated: Use match.Eq.
//
//go:fix inline
func Eq[T any](want T) Matcher[T] { return match.Eq(want) }

// Any is match.Any.
//
// Deprecated: Use match.Any.
//
//go:fix inline
func Any[T any]() Matcher[T] { return match.Any[T]() }

// That is match.That.
//
// Deprecated: Use match.That.
//
//go:fix inline
func That[T any](desc string, pred func(T) bool) Matcher[T] { return match.That(desc, pred) }

// Not is match.Not.
//
// Deprecated: Use match.Not.
//
//go:fix inline
func Not[T any](m Matcher[T]) Matcher[T] { return match.Not(m) }

// HasPrefix is match.HasPrefix.
//
// Deprecated: Use match.HasPrefix.
//
//go:fix inline
func HasPrefix(prefix string) Matcher[string] { return match.HasPrefix(prefix) }

// HasSuffix is match.HasSuffix.
//
// Deprecated: Use match.HasSuffix.
//
//go:fix inline
func HasSuffix(suffix string) Matcher[string] { return match.HasSuffix(suffix) }

// ContainsSubstring is match.ContainsSubstring.
//
// Deprecated: Use match.ContainsSubstring.
//
//go:fix inline
func ContainsSubstring(substr string) Matcher[string] { return match.ContainsSubstring(substr) }

// MatchesRegexp is match.MatchesRegexp.
//
// Deprecated: Use match.MatchesRegexp.
//
//go:fix inline
func MatchesRegexp(pattern string) Matcher[string] { return match.MatchesRegexp(pattern) }

// GreaterThan is match.GreaterThan.
//
// Deprecated: Use match.GreaterThan.
//
//go:fix inline
func GreaterThan[T cmp.Ordered](n T) Matcher[T] { return match.GreaterThan(n) }

// GreaterThanOrEqual is match.GreaterThanOrEqual.
//
// Deprecated: Use match.GreaterThanOrEqual.
//
//go:fix inline
func GreaterThanOrEqual[T cmp.Ordered](n T) Matcher[T] { return match.GreaterThanOrEqual(n) }

// LessThan is match.LessThan.
//
// Deprecated: Use match.LessThan.
//
//go:fix inline
func LessThan[T cmp.Ordered](n T) Matcher[T] { return match.LessThan(n) }

// LessThanOrEqual is match.LessThanOrEqual.
//
// Deprecated: Use match.LessThanOrEqual.
//
//go:fix inline
func LessThanOrEqual[T cmp.Ordered](n T) Matcher[T] { return match.LessThanOrEqual(n) }

// Between is match.Between.
//
// Deprecated: Use match.Between.
//
//go:fix inline
func Between[T cmp.Ordered](low, high T) Matcher[T] { return match.Between(low, high) }

// HasLength is match.HasLength.
//
// Deprecated: Use match.HasLength.
//
//go:fix inline
func HasLength[T any](n int) Matcher[T] { return match.HasLength[T](n) }

// Contains is match.Contains.
//
// Deprecated: Use match.Contains.
//
//go:fix inline
func Contains[E any](elem E) Matcher[[]E] { return match.Contains(elem) }

// ErrorIs is match.ErrorIs.
//
// Deprecated: Use match.ErrorIs.
//
//go:fix inline
func ErrorIs(target error) Matcher[error] { return match.ErrorIs(target) }

// And is match.And.
//
// Deprecated: Use match.And.
//
//go:fix inline
func And[T any](first Matcher[T], rest ...Matcher[T]) Matcher[T] { return match.And(first, rest...) }

// Or is match.Or.
//
// Deprecated: Use match.Or.
//
//go:fix inline
func Or[T any](first Matcher[T], rest ...Matcher[T]) Matcher[T] { return match.Or(first, rest...) }
