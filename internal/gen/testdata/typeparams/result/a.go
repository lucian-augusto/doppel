// Package result has a type parameter named like a generated result variable.
package result

//doppel:mock
type Box[r0 any] interface{ Get() r0 }
