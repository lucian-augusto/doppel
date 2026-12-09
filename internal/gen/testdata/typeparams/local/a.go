// Package local has a type parameter named like a generated local.
package local

//doppel:mock
type Box[t any] interface{ Get() t }
