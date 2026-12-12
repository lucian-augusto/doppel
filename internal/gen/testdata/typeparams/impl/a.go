// Package impl has a type parameter named like the spy constructor's
// parameter.
package impl

//doppel:mock
type Box[impl any] interface{ Get() impl }
