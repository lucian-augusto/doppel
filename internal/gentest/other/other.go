// Package mock (in directory other) has the same name as doppel's mock
// package, to check that generated imports get distinct aliases.
package mock

// Thing is a type from another package.
type Thing struct{ ID int }

// Source is a generic interface of another package, mocked with
// doppel gen -i into gentest.
type Source[T any] interface {
	Next() (T, error)
}
