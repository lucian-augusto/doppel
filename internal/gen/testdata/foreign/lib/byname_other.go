//go:build !linux

package lib

// ByName is declared here except on Linux, in byname_linux.go there.
type ByName interface{ Do() }
