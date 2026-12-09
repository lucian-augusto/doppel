// Package declared already has a type with the mock's name.
package declared

//doppel:mock
type Store interface{ F() }

type MockStore struct{}
