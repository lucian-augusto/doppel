// Package clash declares names that a generated file would otherwise use
// for its imports: testing, time and http here, and mock in a test file.
package clash

import (
	nethttp "net/http"
	stdtime "time"
)

//go:generate go run github.com/lucian-augusto/doppel/cmd/doppel gen

var testing = "not the testing package"

var http = nethttp.MethodGet

func time() stdtime.Time { return stdtime.Time{} }

// Fetcher uses packages whose names this package took.
//
//doppel:mock
type Fetcher interface {
	Fetch(req *nethttp.Request, timeout stdtime.Duration) (string, error)
}
