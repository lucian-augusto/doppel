package gentest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	dclock "github.com/lucian-augusto/doppel/clock"
	othermock "github.com/lucian-augusto/doppel/internal/gentest/other"
	"github.com/lucian-augusto/doppel/mock"
)

func TestVariadicAndNoResults(t *testing.T) {
	l := NewMockLogger(t)

	l.When().Log(1, "plain")                 // no variadic args
	l.When().Log(2, "with args", "user", 42) // exact variadic args
	l.When().LogMatching(
		mock.Eq(3),
		mock.Any[string](),
		mock.That("two args", func(a []any) bool { return len(a) == 2 }),
	)

	var seen []string
	l.When().LogMatching(mock.Eq(4), mock.Any[string](), mock.Any[[]any]()).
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
	s.When().GetMatching(mock.Any[string]()).Return(0, false)
	keys := mock.Captor[int]()
	s.When().PutMatching(mock.Eq("b"), keys).Return(nil)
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
	s.When().ReadMatching(mock.Any[context.Context](), mock.Any[[]byte]()).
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
		mock.Any[map[string]int](),
		mock.Any[io.Reader](),
		mock.Any[func() error](),
		mock.Eq(othermock.Thing{ID: 9}),
	)
	w.When().Blank("", 0).Return(true)
	w.When().PingMatching(mock.Any[context.Context]()).Return(nil)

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
		s.When().ReadMatching(mock.Any[context.Context](), mock.Any[[]byte]()).Return(5, nil).Delay(time.Minute)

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
	b.When().WrapMatching(mock.Any[error](), mock.Eq[any](7)).Return(io.EOF)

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
