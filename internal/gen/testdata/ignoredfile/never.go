//go:build doppel_never

package ignoredfile

// Never is in no build at all.
//
//doppel:mock
type Never interface{ N() }
