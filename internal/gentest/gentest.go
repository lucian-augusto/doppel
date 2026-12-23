// Package gentest holds interfaces that exercise the generator's edge cases.
// Their mocks are generated into doppel_mocks_test.go, and mocks of other
// packages' interfaces into doppel_foreign_mocks_test.go (both kept up to
// date by a test in internal/gen), and exercised by gentest_test.go. Mocks of
// Store and Box are also generated into the external test package, in
// doppel_external_mocks_test.go, which only has to compile.
package gentest

//go:generate go run github.com/lucian-augusto/doppel/cmd/doppel gen
//go:generate go run github.com/lucian-augusto/doppel/cmd/doppel gen -o doppel_foreign_mocks_test.go -i net/http.RoundTripper,io.Writer=IOWriter,github.com/lucian-augusto/doppel/internal/gentest/other.Source
//go:generate go run github.com/lucian-augusto/doppel/cmd/doppel gen -package gentest_test -o doppel_external_mocks_test.go -i Store,Box

import (
	"context"
	"io"
	"time"

	othermock "github.com/lucian-augusto/doppel/internal/gentest/other"
)

// Logger has a variadic parameter and no results.
//
//doppel:mock
type Logger interface {
	Log(level int, msg string, args ...any)
}

// Store is generic.
//
//doppel:mock
type Store[K comparable, V any] interface {
	Get(key K) (V, bool)
	Put(key K, value V) error
	Keys() []K
}

// Stream embeds another package's interface and uses named results.
//
//doppel:mock
type Stream interface {
	io.Closer
	Read(ctx context.Context, p []byte) (n int, err error)
}

// Weird has unnamed and blank parameters, parameters named like identifiers
// the generated code uses, and a type from a package also named "mock".
//
//doppel:mock
type Weird interface {
	Do(string, int) error
	Apply(m map[string]int, r io.Reader, fn func() error, mock othermock.Thing)
	Blank(_ string, _ int) bool
	Ping(context context.Context) error
}

// Scheduler has methods named like the mock's own When and Calls accessors.
//
//doppel:mock
type Scheduler interface {
	When(at time.Time) bool
	Calls() int
}

// Collide has parameters whose field names collide once capitalized, so
// the generator must number them: A, A_, A__, A_2.
//
//doppel:mock
type Collide interface {
	Mix(a string, A int, a_ bool, A_ float64) string
}

// Builtins has parameters named like Go's built-in identifiers, which the
// generated code itself uses (len, nil, any).
//
//doppel:mock
type Builtins interface {
	Log(len int, nil string, args ...any) //nolint:predeclared // the names under test
	Wrap(error error, any any) error      //nolint:predeclared // the names under test
}

// Box has a parameter named like its type parameter.
//
//doppel:mock
type Box[K any] interface {
	Get(K string) K
}

// clock is unexported, has an unexported method, and a method whose
// lower-cased name is a Go keyword.
//
//doppel:mock
type clock interface {
	now() time.Time
	Type() string
}
