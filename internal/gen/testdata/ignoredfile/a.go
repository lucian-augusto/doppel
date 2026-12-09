// Package ignoredfile marks an interface in a file no build includes.
package ignoredfile

// Plain is fine.
//
//doppel:mock
type Plain interface{ A() }
