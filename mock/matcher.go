package mock

import "github.com/lucian-augusto/doppel/match"

// Matcher decides whether an argument of type T satisfies an expectation.
// It is the same type as match.Matcher: generated mocks take it, and package
// match provides the matchers.
type Matcher[T any] = match.Matcher[T]
