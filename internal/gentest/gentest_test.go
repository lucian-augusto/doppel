package gentest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lucian-augusto/doppel/assert"
	dclock "github.com/lucian-augusto/doppel/clock"
	othermock "github.com/lucian-augusto/doppel/internal/gentest/other"
	"github.com/lucian-augusto/doppel/match"
	"github.com/lucian-augusto/doppel/mock"
)

func TestVariadicAndNoResults(t *testing.T) {
	l := NewMockLogger(t)

	l.When().Log(1, "plain")                 // no variadic args
	l.When().Log(2, "with args", "user", 42) // exact variadic args
	l.When().LogMatching(
		match.Eq(3),
		match.Any[string](),
		match.That("two args", func(a []any) bool { return len(a) == 2 }),
	)

	var seen []string
	l.When().LogMatching(match.Eq(4), match.Any[string](), match.Any[[]any]()).
		Do(func(level int, msg string, args ...any) { seen = append(seen, msg) })

	var lg Logger = l
	lg.Log(1, "plain")
	lg.Log(2, "with args", "user", 42)
	lg.Log(3, "matched", "a", "b")
	lg.Log(4, "done")

	if strings.Join(seen, ",") != "done" {
		t.Errorf("Do saw %v", seen)
	}
	l.Verify().Log(2, "with args", "user", 42).Once()
	if calls := l.Calls().Log(); len(calls) != 4 || len(calls[1].Args) != 2 {
		t.Errorf("calls = %+v", calls)
	}
}

func TestGenericInterface(t *testing.T) {
	s := NewMockStore[string, int](t)
	s.When().Get("a").Return(1, true)
	s.When().GetMatching(match.Any[string]()).Return(0, false)
	keys := mock.Captor[int]()
	s.When().PutMatching(match.Eq("b"), keys).Return(nil)
	s.When().Keys().Return([]string{"a", "b"})

	var st Store[string, int] = s
	if v, ok := st.Get("a"); v != 1 || !ok {
		t.Errorf("Get(a) = %d, %v", v, ok)
	}
	if _, ok := st.Get("zzz"); ok {
		t.Error("Get(zzz) found")
	}
	if err := st.Put("b", 7); err != nil {
		t.Error(err)
	}
	if keys.Last() != 7 || len(st.Keys()) != 2 {
		t.Errorf("captured %d, keys %v", keys.Last(), st.Keys())
	}
}

func TestEmbeddedInterfaceAndNamedResults(t *testing.T) {
	s := NewMockStream(t)
	s.When().ReadMatching(match.Any[context.Context](), match.Any[[]byte]()).
		Do(func(ctx context.Context, p []byte) (int, error) { return copy(p, "hello"), nil })
	s.When().Close().Return(nil).Once()

	var st Stream = s
	buf := make([]byte, 8)
	n, err := st.Read(context.Background(), buf)
	if err != nil || !bytes.Equal(buf[:n], []byte("hello")) {
		t.Errorf("Read = %q, %v", buf[:n], err)
	}
	if err := st.Close(); err != nil {
		t.Error(err)
	}
}

func TestUnnamedAndReservedParameterNames(t *testing.T) {
	w := NewMockWeird(t)
	boom := errors.New("boom")
	w.When().Do("x", 1).Return(boom)
	w.When().ApplyMatching(
		match.Any[map[string]int](),
		match.Any[io.Reader](),
		match.Any[func() error](),
		match.Eq(othermock.Thing{ID: 9}),
	)
	w.When().Blank("", 0).Return(true)
	w.When().PingMatching(match.Any[context.Context]()).Return(nil)

	var wi Weird = w
	if err := wi.Do("x", 1); !errors.Is(err, boom) {
		t.Errorf("Do = %v", err)
	}
	wi.Apply(nil, strings.NewReader(""), nil, othermock.Thing{ID: 9})
	if !wi.Blank("", 0) {
		t.Error("Blank = false")
	}
	if err := wi.Ping(context.Background()); err != nil {
		t.Error(err)
	}
	if got := w.Calls().Apply()[0].Mock.ID; got != 9 {
		t.Errorf("Apply arg = %d", got)
	}
}

func TestAccessorNameClash(t *testing.T) {
	s := NewMockScheduler(t)
	at := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	s.DoppelWhen().When(at).Return(true)
	s.DoppelWhen().Calls().Return(3)

	var sc Scheduler = s
	if !sc.When(at) || sc.Calls() != 3 {
		t.Error("unexpected answers")
	}
	s.Verify().When(at).Once()
	if got := s.DoppelCalls().When(); len(got) != 1 || !got[0].At.Equal(at) {
		t.Errorf("calls = %+v", got)
	}
}

func TestUnexportedInterface(t *testing.T) {
	c := NewMockClock(t)
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c.When().now().Return(at)
	c.When().Type().Return("fake")

	var cl clock = c
	if !cl.now().Equal(at) || cl.Type() != "fake" {
		t.Error("unexpected answers")
	}
}

// Generic mocks aren't registered automatically; register an instantiation.
func init() { mock.Register[Store[string, int]](NewMockStore[string, int]) }

func TestInjectGenericMock(t *testing.T) {
	type cache struct{ store Store[string, int] }
	c := mock.Inject[cache](t)
	s := mock.Get[*MockStore[string, int]](t, c.store)
	s.When().Get("a").Return(1, true)
	if v, ok := c.store.Get("a"); v != 1 || !ok {
		t.Errorf("Get = %d, %v", v, ok)
	}
}

func TestGeneratedDelayHonoursContext(t *testing.T) {
	dclock.Test(t, func(t *testing.T) {
		s := NewMockStream(t)
		s.When().ReadMatching(match.Any[context.Context](), match.Any[[]byte]()).Return(5, nil).Delay(time.Minute)

		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		start := time.Now()
		n, err := s.Read(ctx, nil)
		if n != 0 || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Read = %d, %v; want 0, DeadlineExceeded", n, err)
		}
		if elapsed := time.Since(start); elapsed != 10*time.Second {
			t.Errorf("returned after %s, want 10s", elapsed)
		}
	})
}

func TestCollidingParameterNames(t *testing.T) {
	c := NewMockCollide(t)
	c.When().Mix("s", 1, true, 2.5).Return("ok")

	if got := c.Mix("s", 1, true, 2.5); got != "ok" {
		t.Errorf("Mix = %q", got)
	}
	args := c.Calls().Mix()[0]
	if args.A != "s" || args.A_ != 1 || !args.A__ || args.A_2 != 2.5 {
		t.Errorf("args = %+v", args)
	}
}

func TestParametersNamedLikeBuiltins(t *testing.T) {
	b := NewMockBuiltins(t)
	b.When().Log(3, "n")
	b.When().Log(1, "n", "a", 2)
	b.When().WrapMatching(match.Any[error](), match.Eq[any](7)).Return(io.EOF)

	b.Log(3, "n")
	b.Log(1, "n", "a", 2)
	if err := b.Wrap(errors.New("x"), 7); !errors.Is(err, io.EOF) {
		t.Errorf("Wrap = %v, want io.EOF", err)
	}
	if got := b.Calls().Log()[1]; got.Len != 1 || got.Nil != "n" || len(got.Args) != 2 {
		t.Errorf("Log call = %+v", got)
	}
}

func TestParameterNamedLikeTypeParameter(t *testing.T) {
	b := NewMockBox[int](t)
	b.When().Get("k").Return(7)
	if got := b.Get("k"); got != 7 {
		t.Errorf("Get = %d, want 7", got)
	}
	if got := b.Calls().Get()[0].K; got != "k" {
		t.Errorf("recorded K = %q", got)
	}
}

// Generated mocks record a copy of slice and map arguments: changing them
// after the call doesn't change Calls, Verify or captors, while a stub's
// answer still writes into the caller's own buffer.
func TestGeneratedMocksRecordArgumentsAsCalled(t *testing.T) {
	t.Run("variadic", func(t *testing.T) {
		l := NewMockLogger(t)
		l.When().LogMatching(match.Any[int](), match.Any[string](), match.Any[[]any]())

		args := []any{"user", 42}
		var lg Logger = l
		lg.Log(1, "login", args...) // the variadic slice is the caller's own
		args[0] = "changed"

		if got := l.Calls().Log()[0].Args[0]; got != "user" {
			t.Errorf("Calls: got %v, want user", got)
		}
		l.Verify().Log(1, "login", "user", 42)
	})

	t.Run("reused buffer", func(t *testing.T) {
		s := NewMockStream(t)
		read := mock.Captor[[]byte]()
		s.When().ReadMatching(match.Any[context.Context](), read).
			Do(func(ctx context.Context, p []byte) (int, error) { return copy(p, "hello"), nil })

		var st Stream = s
		buf := make([]byte, 5)
		for range 2 {
			if n, _ := st.Read(context.Background(), buf); string(buf[:n]) != "hello" {
				t.Fatalf("Read filled %q, want hello: the answer writes into the caller's buffer", buf[:n])
			}
		}
		// Recorded before the answer ran, then kept as they were: the second
		// call's buffer held the first call's data.
		if got := read.All(); string(got[0]) != "\x00\x00\x00\x00\x00" || string(got[1]) != "hello" {
			t.Errorf("captor: got %q, want the buffer as each call received it", got)
		}
	})

	t.Run("map", func(t *testing.T) {
		w := NewMockWeird(t)
		w.When().ApplyMatching(
			match.Any[map[string]int](),
			match.Any[io.Reader](),
			match.Any[func() error](),
			match.Any[othermock.Thing](),
		)
		m := map[string]int{"a": 1}
		w.Apply(m, nil, nil, othermock.Thing{})
		m["a"] = 2

		if got := w.Calls().Apply()[0].M["a"]; got != 1 {
			t.Errorf("Calls: got %d, want 1", got)
		}
	})

	t.Run("RecordAsPassed", func(t *testing.T) {
		l := NewMockLogger(t, mock.RecordAsPassed())
		l.When().LogMatching(match.Any[int](), match.Any[string](), match.Any[[]any]())

		args := []any{"user"}
		l.Log(1, "login", args...)
		args[0] = "changed"

		if got := l.Calls().Log()[0].Args[0]; got != "changed" {
			t.Errorf("Calls: got %v, want the caller's current contents", got)
		}
	})
}

// mapStore is a real Store for the spy tests.
type mapStore struct{ m map[string]int }

func (s *mapStore) Get(key string) (int, bool) { v, ok := s.m[key]; return v, ok }
func (s *mapStore) Put(key string, value int) error {
	s.m[key] = value
	return nil
}
func (s *mapStore) Keys() []string { return slices.Sorted(maps.Keys(s.m)) }

// lines is a real Logger for the spy tests.
type lines struct{ got []string }

func (l *lines) Log(level int, msg string, args ...any) {
	l.got = append(l.got, fmt.Sprint(level, msg, args))
}

// stream is a real Stream for the spy tests.
type stream struct{}

func (stream) Read(_ context.Context, p []byte) (int, error) { return copy(p, "real"), nil }
func (stream) Close() error                                  { return nil }

func TestGeneratedSpies(t *testing.T) {
	t.Run("generic: stubbed and forwarded calls", func(t *testing.T) {
		impl := &mapStore{m: map[string]int{"a": 1}}
		s := NewSpyStore[string, int](t, impl)
		s.When().Get("missing").Return(42, true)

		var st Store[string, int] = s
		_ = st.Put("b", 2)
		if v, _ := st.Get("missing"); v != 42 {
			t.Errorf("Get(missing) = %d, want the stub's 42", v)
		}
		if v, ok := st.Get("b"); v != 2 || !ok {
			t.Errorf("Get(b) = %d, %v; want the real 2, true", v, ok)
		}
		if got := st.Keys(); !slices.Equal(got, []string{"a", "b"}) {
			t.Errorf("Keys = %v, want the real [a b]", got)
		}
		s.Verify().Put("b", 2).Once()
		if n := len(s.Calls().Get()); n != 2 {
			t.Errorf("recorded %d Get calls, want 2: stubbed and forwarded", n)
		}
	})

	t.Run("variadic", func(t *testing.T) {
		impl := &lines{}
		l := NewSpyLogger(t, impl)
		l.Log(1, "login", "user", 42)
		l.Log(2, "plain")
		if !slices.Equal(impl.got, []string{"1login[user 42]", "2plain[]"}) {
			t.Errorf("real logger got %q", impl.got)
		}
		l.Verify().Log(1, "login", "user", 42).Once()
	})

	t.Run("fail once, then the real implementation", func(t *testing.T) {
		errDown := errors.New("down")
		s := NewSpyStream(t, stream{})
		s.When().ReadMatching(match.Any[context.Context](), match.Any[[]byte]()).Return(0, errDown).Once()

		buf := make([]byte, 4)
		if _, err := s.Read(context.Background(), buf); !errors.Is(err, errDown) {
			t.Fatalf("first Read: err = %v, want the stubbed error", err)
		}
		if n, err := s.Read(context.Background(), buf); err != nil || string(buf[:n]) != "real" {
			t.Fatalf("second Read = %q, %v; want the real answer", buf[:n], err)
		}
		if err := s.Close(); err != nil { // never stubbed: forwarded
			t.Error(err)
		}
	})

	t.Run("delayed stub honours the context", func(t *testing.T) {
		dclock.Test(t, func(t *testing.T) {
			s := NewSpyStream(t, stream{})
			s.When().ReadMatching(
				match.Any[context.Context](),
				match.Any[[]byte](),
			).Return(
				5,
				nil,
			).Delay(
				time.Minute,
			).Once()

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			if _, err := s.Read(ctx, nil); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Read: err = %v, want DeadlineExceeded", err)
			}
		})
	})

	t.Run("injected with Use", func(t *testing.T) {
		type service struct{ Log Logger }
		impl := &lines{}
		spy := NewSpyLogger(t, impl)
		svc := mock.Inject[service](t, mock.Use(spy))
		svc.Log.Log(1, "via the service")
		spy.Verify().Log(1, "via the service").Once()
		if len(impl.got) != 1 {
			t.Errorf("real logger got %q, want the forwarded call", impl.got)
		}
	})
}

// Mocks of other packages' interfaces, generated with -i path.Name into
// doppel_foreign_mocks_test.go.
func TestForeignInterfaceMocks(t *testing.T) {
	t.Run("http.RoundTripper", func(t *testing.T) {
		rt := NewMockRoundTripper(t)
		rt.When().RoundTripMatching(match.Any[*http.Request]()).Return(&http.Response{
			StatusCode: http.StatusTeapot,
			Body:       io.NopCloser(strings.NewReader("short and stout")),
		}, nil)

		client := &http.Client{Transport: rt}
		resp, err := client.Get("http://example.invalid/tea")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusTeapot {
			t.Errorf("status = %d, want 418", resp.StatusCode)
		}
		if got := rt.Calls().RoundTrip()[0].P0.URL.Path; got != "/tea" {
			t.Errorf("request path = %q, want /tea", got)
		}
	})

	t.Run("renamed with =, as a spy", func(t *testing.T) {
		var buf bytes.Buffer
		w := NewSpyIOWriter(t, &buf)
		w.When().Write([]byte("fail")).Return(0, io.ErrShortWrite).Once()

		if _, err := fmt.Fprint(w, "fail"); !errors.Is(err, io.ErrShortWrite) {
			t.Errorf("first write: err = %v, want the stubbed error", err)
		}
		_, _ = fmt.Fprint(w, "ok")
		if buf.String() != "ok" {
			t.Errorf("real writer got %q, want ok", buf.String())
		}
	})

	t.Run("generic, from a package named mock", func(t *testing.T) {
		src := NewMockSource[string](t)
		src.When().Next().Return("first", nil).Once()
		src.When().Next().Return("", io.EOF)

		var s othermock.Source[string] = src
		if v, _ := s.Next(); v != "first" {
			t.Errorf("Next = %q, want first", v)
		}
		if _, err := s.Next(); !errors.Is(err, io.EOF) {
			t.Errorf("Next: err = %v, want EOF", err)
		}
	})

	t.Run("injected into a field of the original interface", func(t *testing.T) {
		type client struct{ Transport http.RoundTripper }
		c := mock.Inject[client](t)
		rt := mock.Get[*MockRoundTripper](t, c.Transport)
		rt.When().RoundTripMatching(match.Any[*http.Request]()).Return(nil, errors.New("offline"))
		if _, err := c.Transport.RoundTrip(&http.Request{}); err == nil {
			t.Error("want the stubbed error")
		}
	})
}

// DerivedFrom works as an argument matcher: a call with a context built from
// the test's passes, and one with a fresh context is unexpected.
func TestDerivedFromThroughAMock(t *testing.T) {
	ctx := match.Context(t)
	w := NewMockWeird(t)
	w.When().PingMatching(match.DerivedFrom(ctx)).Return(nil)
	callCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if err := Weird(w).Ping(callCtx); err != nil {
		t.Fatal(err)
	}
	w.Verify().PingMatching(match.DerivedFrom(ctx)).Once()

	ct := &cleanupT{TB: t}
	dropped := NewMockWeird(ct)
	dropped.When().PingMatching(match.DerivedFrom(ctx)).Return(nil).AnyTimes()
	_ = Weird(dropped).Ping(context.Background())
	want := "expected DerivedFrom(match.Context of TestDerivedFromThroughAMock)"
	if len(ct.errors) != 1 || !strings.Contains(ct.errors[0], want) {
		t.Errorf("errors = %q, want an unexpected call, with %q", ct.errors, want)
	}
}

// cleanupT records failures and keeps cleanups for the test to run.
type cleanupT struct {
	testing.TB
	errors   []string
	cleanups []func()
}

func (c *cleanupT) Helper()           {}
func (c *cleanupT) Error(args ...any) { c.errors = append(c.errors, fmt.Sprint(args...)) }
func (c *cleanupT) Errorf(format string, args ...any) {
	c.errors = append(c.errors, fmt.Sprintf(format, args...))
}
func (c *cleanupT) Cleanup(f func())  { c.cleanups = append(c.cleanups, f) }
func (c *cleanupT) Fatal(args ...any) { c.Error(args...) }

// A mock made inside assert.All checks its expectations at cleanup, after
// All has reported: an unmet one still fails the test.
func TestUnmetExpectationInsideAll(t *testing.T) {
	ct := &cleanupT{TB: t}
	var line int
	assert.All(ct, func(t testing.TB) {
		_, _, line, _ = runtime.Caller(0)
		s := NewMockStream(t)               // the line the failure is reported at
		s.When().Close().Return(nil).Once() // never called
	})
	if len(ct.errors) != 0 {
		t.Fatalf("errors before cleanup: %q", ct.errors)
	}
	for i := len(ct.cleanups) - 1; i >= 0; i-- {
		ct.cleanups[i]()
	}
	want := fmt.Sprintf("assert.All: gentest_test.go:%d: doppel: ", line+1)
	if len(ct.errors) != 1 || !strings.HasPrefix(ct.errors[0], want) || !strings.Contains(ct.errors[0], "Close") {
		t.Errorf("errors = %q, want the unmet Close, at %q", ct.errors, want)
	}
}

// A mock helper that can't go on, such as Get with the wrong type, stops
// assert.All's block with its own message, instead of handing back a nil
// mock to panic on.
func TestMockFatalInsideAll(t *testing.T) {
	ct := &cleanupT{TB: t}
	reached := false
	assert.All(ct, func(t testing.TB) {
		s := mock.Get[*MockStream](t, 42)
		reached = true
		s.When().Close().Return(nil)
	})
	if reached || len(ct.errors) != 1 ||
		!strings.Contains(ct.errors[0], "doppel: Get[*gentest.MockStream]: actual int") {
		t.Errorf("went on = %v, errors = %q; want doppel's Get failure only", reached, ct.errors)
	}
}
