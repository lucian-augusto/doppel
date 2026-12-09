//go:build !doppel_never

package constrained

// Built is in every build, but only because of a constraint.
//
//doppel:mock
type Built interface{ B() }
