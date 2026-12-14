package svc

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lucian-augusto/doppel/clock"
	"github.com/lucian-augusto/doppel/match"
	"github.com/lucian-augusto/doppel/mock"
)

func TestFetchWithInjectedMocks(t *testing.T) {
	mock.Register[Repo[string, int]](NewMockRepo[string, int])
	c := mock.Inject[Client](t, mock.Use(time.Second))
	tr := mock.Get[*MockTransport](t, c.Transport)
	repo := mock.Get[*MockRepo[string, int]](t, c.Repo)

	tr.When().RoundTripMatching(match.Any[*http.Request]()).
		Return(&http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(""))}, nil)
	repo.When().GetMatching(match.Any[context.Context](), match.Eq("u")).Return(41, true, nil)
	saved := mock.Captor[int]()
	repo.When().PutMatching(match.Any[context.Context](), match.Eq("u"), saved).Return(nil)

	n, err := c.Fetch(t.Context(), "u")
	if n != 42 || err != nil || saved.Last() != 42 || c.Timeout != time.Second {
		t.Fatalf("Fetch = %d, %v; saved %d; timeout %s", n, err, saved.Last(), c.Timeout)
	}
	if got := tr.Calls().RoundTrip()[0].P0.URL.String(); got != "u" {
		t.Errorf("url = %q", got)
	}
}

func TestEmbeddedAndOddSignatures(t *testing.T) {
	f := NewMockFile(t)
	f.When().Read(nil).Do(func(p []byte) (int, error) { return 0, io.EOF })
	f.When().Close().Return(errors.New("busy")).Once()
	if _, err := f.Read(nil); err != io.EOF {
		t.Error(err)
	}
	if err := f.Close(); err == nil {
		t.Error("Close succeeded")
	}

	b := NewMockBus(t)
	b.When().Publish("t", []byte("a"), []byte("b")).Return(2, nil)
	b.When().Publish("t").Return(0, nil)
	ch := make(chan []byte)
	b.When().SubscribeMatching(match.Any[context.Context](), match.Eq("t")).Return(ch, func() {}, nil)
	b.When().OnErrorMatching(match.Any[func(error)]())
	b.When().Ping().Times(2)
	if n, _ := b.Publish("t", []byte("a"), []byte("b")); n != 2 {
		t.Error(n)
	}
	_, _ = b.Publish("t")
	got, cancel, _ := b.Subscribe(t.Context(), "t")
	cancel()
	if got != (<-chan []byte)(ch) {
		t.Error("wrong channel")
	}
	b.OnError(func(error) {})
	b.Ping()
	b.Ping()
	b.Verify().Ping().Times(2)
}

func TestDelayUnderClock(t *testing.T) {
	clock.Test(t, func(t *testing.T) {
		repo := NewMockRepo[string, int](t)
		repo.When().GetMatching(match.Any[context.Context](), match.Eq("slow")).Return(1, true, nil).Delay(time.Hour)
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		start := time.Now()
		_, _, err := repo.Get(ctx, "slow")
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Minute {
			t.Errorf("err %v after %s", err, time.Since(start))
		}
	})
}

// A mock of http.RoundTripper itself, generated with -i: injected into a
// field of that type, which a wrapper interface's mock can't be.
func TestForeignInterfaceMock(t *testing.T) {
	type client struct{ RT http.RoundTripper }
	c := mock.Inject[client](t)
	rt := mock.Get[*MockRoundTripper](t, c.RT)
	rt.When().RoundTripMatching(match.Any[*http.Request]()).
		Return(&http.Response{StatusCode: http.StatusNoContent, Body: http.NoBody}, nil)

	resp, err := (&http.Client{Transport: c.RT}).Get("http://example.invalid/")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("status = %d, want 204", resp.StatusCode)
	}
	rt.Verify().RoundTripMatching(match.That("GET", func(r *http.Request) bool { return r.Method == "GET" })).Once()
}
