// Package imports has a type parameter named like a generated import.
package imports

//doppel:mock
type Box[mock any] interface{ Get() mock }
