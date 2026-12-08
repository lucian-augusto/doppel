// Package mock (in directory other) has the same name as doppel's mock
// package, to check that generated imports get distinct aliases.
package mock

type Thing struct{ ID int }
