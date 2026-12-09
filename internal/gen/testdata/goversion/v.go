//go:build go1.22

package goversion

// Versioned is behind a Go version the module already requires.
//
//doppel:mock
type Versioned interface{ V() }
