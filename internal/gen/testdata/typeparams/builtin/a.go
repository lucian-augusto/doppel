// Package builtin has a type parameter named like a built-in type.
package builtin

//doppel:mock
type Box[int any] interface{ Get() int }
