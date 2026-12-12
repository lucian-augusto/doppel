//go:build !doppelnever

package lib

// Tagged is left out of builds with the doppelnever tag.
type Tagged interface{ Do() }
