// Package selection checks which interfaces the //doppel:mock directive selects.
package selection

// Plain has a doc comment but no directive.
type Plain interface{ A() }

type (
	// Grouped is marked on its own spec, inside a group.
	//
	//doppel:mock
	Grouped interface{ B() }

	Unmarked interface{ C() }
)

// A directive on a group of several types applies to none of them: mark
// each one.
//
//doppel:mock
type (
	InGroupA interface{ D() }
	InGroupB interface{ E() }
)

// Solo is the only type in a parenthesized declaration, so the
// declaration's doc comment is its own.
//
//doppel:mock
type (
	Solo interface{ F() }
)

// NotAnInterface is marked but is a struct, so it is ignored.
//
//doppel:mock
type NotAnInterface struct{}
