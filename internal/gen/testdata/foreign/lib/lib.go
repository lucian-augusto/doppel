// Package lib has interfaces of another package for the foreign-interface
// tests: some can be mocked elsewhere, some can't.
package lib

import "github.com/lucian-augusto/doppel/internal/gen/testdata/foreign/lib/internal/x"

type hidden struct{}

// UsesHidden uses an unexported type: no other package can implement it.
type UsesHidden interface{ Do(h hidden) }

// UsesInternal uses a type from an internal package of lib.
type UsesInternal interface{ Do(o x.Opt) }

// UsesUnexportedField uses a struct type with a field unexported in lib.
type UsesUnexportedField interface{ Do(s struct{ n int }) }

type unexported interface{ Do() }

// Store is generic.
type Store[K comparable, V any] interface {
	Get(key K) (V, bool)
}

// Alias is an alias of an interface.
type Alias = Store[string, int]

var _ unexported = nil
