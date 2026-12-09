//go:build !purego

package purego

// Fast is left out of builds with -tags purego.
//
//doppel:mock
type Fast interface{ F() }
