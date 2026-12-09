//go:build go1.22 || purego

package goversion

// Either is in every build through its first alternative.
//
//doppel:mock
type Either interface{ E() }
