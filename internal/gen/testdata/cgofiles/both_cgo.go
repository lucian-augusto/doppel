package cgofiles

import "C"

// Both is declared here with cgo, in both_nocgo.go without.
type Both interface{ Do() }
