package mock

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
)

// registration links an interface to the generated mock that implements it.
type registration struct {
	iface reflect.Type
	mock  reflect.Type
	new   func(testing.TB, ...Option) any
}

var registry = struct {
	sync.RWMutex
	byIface map[reflect.Type]*registration
	byMock  map[reflect.Type]*registration
}{
	byIface: map[reflect.Type]*registration{},
	byMock:  map[reflect.Type]*registration{},
}

// Register tells Inject, Setup and Construct which mock to create for
// interface I. Generated code calls it from init for every non-generic
// mock; call it yourself for an instantiation of a generic mock:
//
//	mock.Register[Store[string, int]](NewMockStore[string, int])
func Register[I, M any](newMock func(testing.TB, ...Option) M) {
	it, mt := reflect.TypeFor[I](), reflect.TypeFor[M]()
	if it.Kind() != reflect.Interface {
		panic(fmt.Sprintf("doppel: Register[%s]: %s is not an interface", it, it))
	}
	if !mt.Implements(it) {
		panic(fmt.Sprintf("doppel: Register[%s]: %s does not implement %s", it, mt, it))
	}
	registry.Lock()
	defer registry.Unlock()
	if prev, ok := registry.byIface[it]; ok {
		panic(fmt.Sprintf("doppel: Register[%s]: already registered to %s", it, prev.mock))
	}
	r := &registration{iface: it, mock: mt, new: func(t testing.TB, opts ...Option) any { return newMock(t, opts...) }}
	registry.byIface[it] = r
	registry.byMock[mt] = r
}

func lookupIface(t reflect.Type) *registration {
	registry.RLock()
	defer registry.RUnlock()
	return registry.byIface[t]
}

// Use supplies a real value to Inject, Setup and Construct: it fills any
// field or constructor parameter of a matching type, taking precedence over
// mocks.
//
//	svc := mock.Inject[Service](t, mock.Use(slog.New(slog.DiscardHandler)))
func Use(v any) Option {
	if v == nil {
		panic("doppel: Use(nil): pass a typed value")
	}
	return func(c *config) { c.uses = append(c.uses, v) }
}

func applyOptions(opts []Option) config {
	var c config
	for _, o := range opts {
		o(&c)
	}
	return c
}

// useFor returns the first Use value of exactly type t, or failing that the
// first one assignable to t (for interfaces other than any).
func (c config) useFor(t reflect.Type) (reflect.Value, bool) {
	for _, u := range c.uses {
		if reflect.TypeOf(u) == t {
			return reflect.ValueOf(u), true
		}
	}
	if t.Kind() == reflect.Interface && t.NumMethod() > 0 {
		for _, u := range c.uses {
			if reflect.TypeOf(u).AssignableTo(t) {
				return reflect.ValueOf(u), true
			}
		}
	}
	return reflect.Value{}, false
}
