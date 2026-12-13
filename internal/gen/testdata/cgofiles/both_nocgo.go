//go:build !cgo

package cgofiles

// Both is declared here without cgo, in both_cgo.go with.
type Both interface{ Do() }
