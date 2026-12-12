// Package spy already has a function with the spy constructor's name.
package spy

//doppel:mock
type Store interface{ F() }

func NewSpyStore() {}
