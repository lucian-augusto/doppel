// Package constrained marks an interface in a file with build constraints
// that every build includes.
package constrained

// Plain is fine.
//
//doppel:mock
type Plain interface{ A() }
