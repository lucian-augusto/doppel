package svc

import (
	"context"
	"io"
	"net/http"
	"time"
)

//go:generate go tool doppel gen
//go:generate go tool doppel gen -o doppel_foreign_mocks_test.go -i net/http.RoundTripper

// Transport wraps an interface from another package, the alternative to
// generating a mock of it directly with -i, as the second go:generate does.
//
//doppel:mock
type Transport interface{ http.RoundTripper }

// File embeds several standard interfaces.
//
//doppel:mock
type File interface {
	io.ReadWriteCloser
	Name() string
}

// Repo is generic.
//
//doppel:mock
type Repo[K comparable, V any] interface {
	Get(ctx context.Context, key K) (V, bool, error)
	Put(ctx context.Context, key K, value V) error
}

// Bus has unusual signatures.
//
//doppel:mock
type Bus interface {
	Publish(topic string, payloads ...[]byte) (n int, err error)
	Subscribe(ctx context.Context, topic string) (<-chan []byte, func(), error)
	OnError(handler func(error))
	Stats() map[string]struct{ Sent, Dropped int }
	Ping()
}

// Client is code under test.
type Client struct {
	Transport Transport
	Repo      Repo[string, int]
	Timeout   time.Duration
}

// Fetch counts a fetch of url.
func (c *Client) Fetch(ctx context.Context, url string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.Transport.RoundTrip(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	n, _, err := c.Repo.Get(ctx, url)
	if err != nil {
		return 0, err
	}
	return n + 1, c.Repo.Put(ctx, url, n+1)
}
