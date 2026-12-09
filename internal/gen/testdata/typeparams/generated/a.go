// Package generated has a type parameter named like its own mock.
package generated

//doppel:mock
type Box[MockBox any] interface{ Get() MockBox }
