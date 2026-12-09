package clash

import (
	nethttp "net/http"
	stdtesting "testing"
	stdtime "time"

	doppel "github.com/lucian-augusto/doppel/mock"
)

// mock is a test helper whose name the generated file can't use for its
// import of doppel's mock package.
type mock struct{ name string }

func TestNamesTakenByThePackage(t *stdtesting.T) {
	f := NewMockFetcher(t)
	f.When().FetchMatching(doppel.Any[*nethttp.Request](), doppel.Eq(stdtime.Second)).Return("ok", nil)
	f.When().Fetch(nil, stdtime.Minute).Return("", nil).Delay(stdtime.Millisecond)

	req, err := nethttp.NewRequest(http, "http://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := f.Fetch(req, stdtime.Second); got != "ok" || err != nil {
		t.Errorf("Fetch = %q, %v", got, err)
	}
	_, _ = f.Fetch(nil, stdtime.Minute)
	if testing == "" || !time().IsZero() || (mock{name: "helper"}).name == "" {
		t.Error("the package's own names changed")
	}
}
