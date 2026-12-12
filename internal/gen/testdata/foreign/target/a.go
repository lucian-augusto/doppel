// Package target is where the foreign-interface tests write their mocks.
package target

// Writer clashes with io.Writer's mock name.
//
//doppel:mock
type Writer interface{ Write(p []byte) (int, error) }
