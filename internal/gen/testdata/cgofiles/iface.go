// Package cgofiles is never built by the tests: they only parse its files,
// to check that a file importing "C" counts as limited to cgo builds.
package cgofiles

import "C"

// CgoOnly exists only in builds with cgo enabled.
type CgoOnly interface{ Do() }
