// Package taggedoutput has mocks generated earlier into its output file,
// which a build tag added later leaves out of the current build.
package taggedoutput

//doppel:mock
type Store interface{ Get() string }
