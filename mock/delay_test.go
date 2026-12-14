package mock

import (
	"github.com/lucian-augusto/doppel/match"

	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// fetcher is a hand-written mock, shaped like generated code, for
//
//	type Fetcher interface { Fetch(ctx context.Context, url string) (string, error) }
type fetcher struct {
	fetch *Method[fetchArgs, fetchRets]
}

type fetchArgs struct {
	Ctx context.Context
	URL string
}

type fetchRets struct {
	R0 string
	R1 error
}

func newFetcher(t testing.TB) *fetcher {
	b := NewBase(t, "MockFetcher")
	return &fetcher{fetch: NewMethod[fetchArgs, fetchRets](b, "Fetch", []string{"ctx", "url"},
		func(a fetchArgs) []any { return []any{a.Ctx, a.URL} }).
		WithContext(func(a fetchArgs) context.Context { return a.Ctx },
			func(err error) fetchRets { return fetchRets{R1: err} })}
}

func (f *fetcher) Fetch(ctx context.Context, url string) (string, error) {
	f.fetch.T().Helper()
	r := f.fetch.Invoke(fetchArgs{ctx, url})
	return r.R0, r.R1
}

func (f *fetcher) on(url string) *Call[fetchArgs, fetchRets] {
	return f.fetch.Expect(ArgOf(match.Any[context.Context]()), Value(url))
}

func TestDelayWaitsBeforeAnswering(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFetcher(t)
		f.on("/slow").Return(fetchRets{R0: "body"}).Delay(5 * time.Second)

		start := time.Now()
		body, err := f.Fetch(t.Context(), "/slow")
		if body != "body" || err != nil {
			t.Errorf("Fetch = %q, %v", body, err)
		}
		if elapsed := time.Since(start); elapsed != 5*time.Second {
			t.Errorf("took %s, want exactly 5s", elapsed)
		}
	})
}

func TestDelayEndsWhenContextIsCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFetcher(t)
		answered := false
		f.on("/slow").Do(func(fetchArgs) fetchRets {
			answered = true
			return fetchRets{R0: "body"}
		}).Delay(10 * time.Second)

		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		start := time.Now()
		body, err := f.Fetch(ctx, "/slow")

		if !errors.Is(err, context.DeadlineExceeded) || body != "" {
			t.Errorf("Fetch = %q, %v; want DeadlineExceeded", body, err)
		}
		if elapsed := time.Since(start); elapsed != 2*time.Second {
			t.Errorf("returned after %s, want 2s (the context deadline)", elapsed)
		}
		if answered {
			t.Error("the answer ran although the call was cancelled")
		}
		if n := len(f.fetch.Calls()); n != 1 {
			t.Errorf("recorded %d calls, want 1", n)
		}
	})
}

func TestDelayWithoutContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		g := newGreeter(t)
		g.on(match.Any[string](), match.Any[int]()).Return(ret("hi", nil)).Delay(time.Minute)

		start := time.Now()
		if got, _ := g.Greet("bob", 1); got != "hi" {
			t.Errorf("Greet = %q", got)
		}
		if elapsed := time.Since(start); elapsed != time.Minute {
			t.Errorf("took %s", elapsed)
		}
	})
}

func TestDelayedCallsRunConcurrently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFetcher(t)
		f.on("/a").Return(fetchRets{R0: "a"}).Delay(3 * time.Second)
		f.on("/b").Return(fetchRets{R0: "b"}).Delay(time.Second)

		start := time.Now()
		done := make(chan string, 2)
		for _, url := range []string{"/a", "/b"} {
			go func() {
				body, _ := f.Fetch(t.Context(), url)
				done <- body
			}()
		}
		if first := <-done; first != "b" {
			t.Errorf("first answer %q, want b (the shorter delay)", first)
		}
		<-done
		if elapsed := time.Since(start); elapsed != 3*time.Second {
			t.Errorf("both done after %s, want 3s", elapsed)
		}
	})
}
