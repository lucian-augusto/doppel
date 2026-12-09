// Package ignoredname declares, in a file only some builds include, a name
// the generated file would otherwise import a package under.
package ignoredname

//doppel:mock
type Store interface{ Get() string }
