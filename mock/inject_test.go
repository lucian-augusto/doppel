package mock

import (
	"github.com/lucian-augusto/doppel/match"

	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Greeter is the interface implemented by the greeter test mock.
type Greeter interface {
	Greet(name string, times int) (string, error)
}

// Store is a second interface, with no registered mock.
type Store interface{ Get(key string) string }

func init() { Register[Greeter](newGreeter) }

type realGreeter struct{}

func (realGreeter) Greet(string, int) (string, error) { return "real", nil }

type service struct {
	Greeter Greeter
	backup  Greeter // unexported
	Store   Store   // no mock registered
	Name    string
	Any     any
}

func TestInjectFillsExportedAndUnexportedFields(t *testing.T) {
	var svc *service
	ft := runFake(func(ft *fakeT) {
		svc = Inject[service](ft)
	})
	wantNoErrors(t, ft)
	if _, ok := svc.Greeter.(*greeter); !ok {
		t.Errorf("Greeter = %T", svc.Greeter)
	}
	if _, ok := svc.backup.(*greeter); !ok {
		t.Errorf("backup = %T", svc.backup)
	}
	if svc.Greeter == svc.backup {
		t.Error("both fields share one mock; want one mock per field")
	}
	if svc.Store != nil || svc.Name != "" || svc.Any != nil {
		t.Errorf("unrelated fields were set: %+v", svc)
	}
}

func TestInjectedMocksAreStrict(t *testing.T) {
	ft := runFake(func(ft *fakeT) {
		svc := Inject[service](ft)
		_, _ = svc.Greeter.Greet("bob", 1)
	})
	wantError(t, ft, `unexpected call to MockGreeter.Greet("bob", 1)`)
}

func TestInjectUse(t *testing.T) {
	var svc *service
	ft := runFake(func(ft *fakeT) {
		svc = Inject[service](
			ft,
			Use(realGreeter{}),
			Use("ignored: Name is not an interface... but exact type matches"),
		)
	})
	wantNoErrors(t, ft)
	if _, ok := svc.Greeter.(realGreeter); !ok {
		t.Errorf("Greeter = %T, want the Use value", svc.Greeter)
	}
	if !strings.HasPrefix(svc.Name, "ignored") {
		t.Errorf("Name = %q, want the exact-type Use value", svc.Name)
	}
}

func TestInjectErrors(t *testing.T) {
	ft := runFake(func(ft *fakeT) { Inject[int](ft) })
	wantError(t, ft, "Inject[int]: not a struct type")

	ft = runFake(func(ft *fakeT) { Inject[struct{ S Store }](ft) })
	wantError(t, ft, "no field could be filled")
}

func TestGet(t *testing.T) {
	ft := runFake(func(ft *fakeT) {
		svc := Inject[service](ft, Lenient())
		g := Get[*greeter](ft, svc.Greeter)
		g.on(match.Equal("bob"), match.Any[int]()).Return(ret("hi", nil))
		if got, _ := svc.Greeter.Greet("bob", 1); got != "hi" {
			ft.Errorf("Greet = %q", got)
		}
	})
	wantNoErrors(t, ft)

	ft = runFake(func(ft *fakeT) { Get[*greeter](ft, realGreeter{}) })
	wantError(t, ft, "Get[*mock.greeter]: actual mock.realGreeter, expected a *mock.greeter")
}

type handler struct{ g Greeter }

type fixture struct {
	G     *greeter
	Svc   *handler
	Value handler // a non-pointer subject
	Label string
}

func TestSetupWiresFixtureMocksIntoSubjects(t *testing.T) {
	var f *fixture
	ft := runFake(func(ft *fakeT) {
		f = Setup[fixture](ft, Use("label"))
	})
	wantNoErrors(t, ft)
	if f.G == nil || f.Svc == nil {
		t.Fatalf("fixture = %+v", f)
	}
	if f.Svc.g != Greeter(f.G) || f.Value.g != Greeter(f.G) {
		t.Error("subjects did not receive the fixture's mock")
	}
	if f.Label != "label" {
		t.Errorf("Label = %q", f.Label)
	}
}

func TestSetupResolvesAmbiguityByName(t *testing.T) {
	type twoMocks struct {
		Other *greeter
		G     *greeter
		Svc   *handler
	}
	var f *twoMocks
	ft := runFake(func(ft *fakeT) { f = Setup[twoMocks](ft) })
	wantNoErrors(t, ft)
	if f.Svc.g != Greeter(f.G) {
		t.Error("want the mock whose name matches the field (G)")
	}

	type ambiguous struct {
		A, B *greeter
		Svc  *handler
	}
	ft = runFake(func(ft *fakeT) { Setup[ambiguous](ft) })
	wantError(t, ft, "field mock.handler.g (mock.Greeter) matches several fixture mocks (A, B): name one of them g")
}

func TestSetupCreatesMissingMocksAndSkipsUnrelatedStructs(t *testing.T) {
	type onlySubject struct {
		Svc   *handler
		Other *struct{ S Store } // nothing to inject: left nil
	}
	var f *onlySubject
	ft := runFake(func(ft *fakeT) { f = Setup[onlySubject](ft) })
	wantNoErrors(t, ft)
	if _, ok := f.Svc.g.(*greeter); !ok {
		t.Errorf("Svc.g = %T, want a new mock", f.Svc.g)
	}
	if f.Other != nil {
		t.Error("Other was created although nothing could be injected")
	}
}

type ctorResult struct {
	g    Greeter
	ctx  context.Context
	size int
	opts []string
}

func newCtorResult(g Greeter, ctx context.Context, size int, opts ...string) (*ctorResult, error) {
	if size < 0 {
		return nil, errors.New("negative size")
	}
	return &ctorResult{g, ctx, size, opts}, nil
}

func TestConstruct(t *testing.T) {
	var r *ctorResult
	var g *greeter
	ft := runFake(func(ft *fakeT) {
		var ms *Mocks
		r, ms = Construct[*ctorResult](ft, newCtorResult, Use(3))
		g = Get[*greeter](ft, ms)
	})
	wantNoErrors(t, ft)
	if r.g != Greeter(g) || r.ctx == nil || r.size != 3 || r.opts != nil {
		t.Errorf("got %+v", r)
	}
}

func TestConstructErrors(t *testing.T) {
	tests := []struct {
		name string
		run  func(ft *fakeT)
		want string
	}{
		{"not a function", func(ft *fakeT) { Construct[*ctorResult](ft, 42) }, "ctor is int, not a function"},
		{
			"wrong result",
			func(ft *fakeT) { Construct[string](ft, newCtorResult, Use(1)) },
			"expected a function returning string or (string, error)",
		},
		{
			"missing parameter",
			func(ft *fakeT) { Construct[*ctorResult](ft, newCtorResult) },
			"cannot provide parameter 3 (int) of mock.newCtorResult",
		},
		{
			"constructor error",
			func(ft *fakeT) { Construct[*ctorResult](ft, newCtorResult, Use(-1)) },
			"mock.newCtorResult returned error: negative size",
		},
		{"Get without mock", func(ft *fakeT) {
			_, ms := Construct[*ctorResult](ft, newCtorResult, Use(1), Use(Greeter(realGreeter{})))
			Get[*greeter](ft, ms)
		}, "Get[*mock.greeter]: no mock of that type was created"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			wantError(t, runFake(tt.run), tt.want)
		})
	}
}

func TestRegisterPanics(t *testing.T) {
	tests := []struct {
		name string
		reg  func()
		want string
	}{
		{"not an interface", func() { Register[int](newGreeter) }, "int is not an interface"},
		{"does not implement", func() { Register[Store](newGreeter) }, "*mock.greeter does not implement mock.Store"},
		{
			"another mock for the same interface",
			func() { Register[Greeter](func(testing.TB, ...Option) realGreeter { return realGreeter{} }) },
			"Register[mock.Greeter]: already registered to *mock.greeter, not mock.realGreeter",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), tt.want) {
					t.Errorf("recover() = %v, want %q", r, tt.want)
				}
			}()
			tt.reg()
		})
	}
}

func TestGetNamesTheFieldToPass(t *testing.T) {
	ft := runFake(func(ft *fakeT) {
		svc := Inject[service](ft)
		Get[*greeter](ft, svc)
	})
	wantError(t, ft, "actual *mock.service, expected a *mock.greeter (pass the field that holds the mock: "+
		"mock.Get[*mock.greeter](t, x.Greeter))")

	ft = runFake(func(ft *fakeT) { Get[*greeter](ft, realGreeter{}) })
	wantError(t, ft, "actual mock.realGreeter, expected a *mock.greeter (was a mock injected there?)")
}

// Registering the same mock for the same interface again, as two tests of
// a generic mock do, or one test run with -count=2, changes nothing.
func TestRegisterSamePairAgain(t *testing.T) {
	Register[Greeter](newGreeter)
	Register[Greeter](newGreeter)

	svc := Inject[service](t)
	if _, ok := svc.Greeter.(*greeter); !ok {
		t.Errorf("Greeter = %T, want *greeter", svc.Greeter)
	}
	svc.Greeter.(*greeter).on(match.Any[string](), match.Any[int]()).AnyTimes()
	svc.backup.(*greeter).on(match.Any[string](), match.Any[int]()).AnyTimes()
}

// Setup called in each subtest of a table test gives every case its own
// mocks, checked when that case ends: per-case fixtures, like JUnit's
// @BeforeEach.
func TestSetupPerSubtest(t *testing.T) {
	var mocks []*greeter
	for _, tc := range []struct {
		name string
		call bool
	}{
		{"called", true},
		{"not called", false},
	} {
		ft := runFake(func(ft *fakeT) { // the case's t; runFake ends it, running its cleanups
			f := Setup[fixture](ft)
			mocks = append(mocks, f.G)
			f.G.on(match.Equal("bob"), match.Equal(1)).Return(ret("hi", nil)).Once()
			if tc.call {
				_, _ = f.Svc.g.Greet("bob", 1)
			}
		})
		if tc.call {
			wantNoErrors(t, ft)
		} else {
			wantError(t, ft, "missing calls to MockGreeter.Greet")
		}
	}
	if mocks[0] == mocks[1] {
		t.Error("both cases got the same mock")
	}
}

type mapStore map[string]string

func (s mapStore) Get(key string) string { return s[key] }

func TestUseIsOnlyForInjection(t *testing.T) {
	ft := runFake(func(ft *fakeT) { newGreeter(ft, Use(mapStore{})) })
	wantError(t, ft, "MockGreeter: mock.Use only applies to mock.Inject, mock.Setup and mock.Construct, not to a mock")
}

// TestInjectionOptions checks that Inject, Setup and Construct give the mocks
// they create the mock options, and keep Use for themselves.
func TestInjectionOptions(t *testing.T) {
	type fixture struct {
		G   *greeter
		Svc *service
	}
	newHandler := func(g Greeter, s Store) *service { return &service{Greeter: g, Store: s} }
	opts := []Option{Use(mapStore{"k": "v"}), Lenient(), {}} // the zero Option does nothing
	for name, create := range map[string]func(ft *fakeT) *service{
		"Inject": func(ft *fakeT) *service { return Inject[service](ft, opts...) },
		"Setup":  func(ft *fakeT) *service { return Setup[fixture](ft, opts...).Svc },
		"Construct": func(ft *fakeT) *service {
			svc, _ := Construct[*service](ft, newHandler, opts...)
			return svc
		},
	} {
		t.Run(name, func(t *testing.T) {
			ft := runFake(func(ft *fakeT) {
				svc := create(ft)
				if got := svc.Store.Get("k"); got != "v" {
					ft.Errorf("Store.Get = %q: the Use value wasn't injected", got)
				}
				// Lenient: an unexpected call returns zero values.
				if got, err := svc.Greeter.Greet("bob", 1); got != "" || err != nil {
					ft.Errorf("Greet = %q, %v", got, err)
				}
			})
			wantNoErrors(t, ft)
		})
	}
}

func TestZeroOption(t *testing.T) {
	ft := runFake(func(ft *fakeT) {
		g := newGreeter(ft, Option{})
		g.on(match.Equal("bob"), match.Any[int]()).Return(ret("hi", nil))
		if got, _ := g.Greet("bob", 1); got != "hi" {
			ft.Errorf("Greet = %q", got)
		}
	})
	wantNoErrors(t, ft)
}
