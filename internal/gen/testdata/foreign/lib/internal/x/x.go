// Package x is internal to lib.
package x

// Opt is used by lib.UsesInternal.
type Opt struct{}

// Iface can't be mocked outside lib.
type Iface interface{ Do() }
