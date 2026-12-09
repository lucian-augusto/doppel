// Package helpers sits next to files that are never part of it.
package helpers

// Store is the interface to mock.
type Store interface{ Get(key string) string }
