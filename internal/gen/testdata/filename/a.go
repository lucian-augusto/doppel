// Package filename marks interfaces in files limited to some platforms by
// their names alone, with no build line.
package filename

// Plain is fine.
//
//doppel:mock
type Plain interface{ A() }
