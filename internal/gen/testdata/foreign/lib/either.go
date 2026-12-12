//go:build !doppelalt

package lib

// Either is declared here or in either_alt.go: in every build.
type Either interface{ Do() }
