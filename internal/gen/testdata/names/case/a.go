// Package casing has two interfaces whose names differ only in case.
package casing

//doppel:mock
type repo interface{ F() }

//doppel:mock
type Repo interface{ G() }
