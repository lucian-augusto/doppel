package mock

import (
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
		svc.Greeter.Greet("bob", 1)
	})
	wantError(t, ft, `unexpected call to MockGreeter.Greet("bob", 1)`)
}

func TestInjectUse(t *testing.T) {
	var svc *service
	ft := runFake(func(ft *fakeT) {
		svc = Inject[service](ft, Use(realGreeter{}), Use("ignored: Name is not an interface... but exact type matches"))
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
		g.on(Eq("bob"), Any[int]()).Return(ret("hi", nil))
		if got, _ := svc.Greeter.Greet("bob", 1); got != "hi" {
			ft.Errorf("Greet = %q", got)
		}
	})
	wantNoErrors(t, ft)

	ft = runFake(func(ft *fakeT) { Get[*greeter](ft, realGreeter{}) })
	wantError(t, ft, "Get[*mock.greeter]: got mock.realGreeter, not a *mock.greeter")
}

func TestRegisterPanics(t *testing.T) {
	tests := []struct {
		name string
		reg  func()
		want string
	}{
		{"not an interface", func() { Register[int](newGreeter) }, "int is not an interface"},
		{"does not implement", func() { Register[Store](newGreeter) }, "*mock.greeter does not implement mock.Store"},
		{"duplicate", func() { Register[Greeter](newGreeter) }, "already registered to *mock.greeter"},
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
