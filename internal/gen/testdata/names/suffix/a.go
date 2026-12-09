// Package suffix has two interfaces whose mocks share a type name.
package suffix

//doppel:mock
type Store interface{ F() }

//doppel:mock
type StoreWhen interface{ G() }
