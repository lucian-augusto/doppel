package mock

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"unsafe"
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

func lookupMock(t reflect.Type) *registration {
	registry.RLock()
	defer registry.RUnlock()
	return registry.byMock[t]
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

// Get returns the mock of type M held in from, typically a field a mock was
// injected into. It fails the test if from does not hold an M.
//
//	repo := mock.Get[*MockOrderRepo](t, svc.Repo)
func Get[M any](t testing.TB, from any) M {
	t.Helper()
	v, ok := from.(M)
	if !ok {
		t.Fatalf("doppel: Get[%s]: got %T, not a %s (was a mock injected there?)", reflect.TypeFor[M](), from, reflect.TypeFor[M]())
	}
	return v
}

// Inject creates a T and fills every interface field (exported or not)
// with a new mock of that interface, or with a matching Use value. Other
// fields keep their zero value.
//
//	svc := mock.Inject[Checkout](t)
//	repo := mock.Get[*MockOrderRepo](t, svc.Repo)
func Inject[T any](t testing.TB, opts ...Option) *T {
	t.Helper()
	typ := reflect.TypeFor[T]()
	if typ.Kind() != reflect.Struct {
		t.Fatalf("doppel: Inject[%s]: not a struct type", typ)
		return nil
	}
	cfg := applyOptions(opts)
	v := reflect.New(typ)
	if n := fillStruct(t, v.Elem(), cfg, opts, nil); n == 0 {
		t.Fatalf("doppel: Inject[%s]: no field could be filled: no registered mock or Use value matches any field type", typ)
	}
	return v.Interface().(*T)
}

// fixtureMock is a mock created for a field of a Setup fixture.
type fixtureMock struct {
	name string
	v    reflect.Value
}

// fillStruct fills the zero-valued fields of sv and returns how many it set.
// Fixture mocks are preferred, then Use values, then new mocks.
func fillStruct(t testing.TB, sv reflect.Value, cfg config, opts []Option, fixture []fixtureMock) int {
	t.Helper()
	st := sv.Type()
	n := 0
	for i := range st.NumField() {
		sf := st.Field(i)
		fv := settable(sv.Field(i))
		if !fv.IsZero() {
			continue
		}
		var candidates []fixtureMock
		for _, m := range fixture {
			if m.v.Type().AssignableTo(sf.Type) && (sf.Type.Kind() != reflect.Interface || sf.Type.NumMethod() > 0) {
				candidates = append(candidates, m)
			}
		}
		if len(candidates) > 1 {
			var named []fixtureMock
			for _, c := range candidates {
				if strings.EqualFold(c.name, sf.Name) {
					named = append(named, c)
				}
			}
			if len(named) != 1 {
				var names []string
				for _, c := range candidates {
					names = append(names, c.name)
				}
				t.Fatalf("doppel: field %s.%s (%s) matches several fixture mocks (%s): name one of them %s",
					st, sf.Name, sf.Type, strings.Join(names, ", "), sf.Name)
				return n
			}
			candidates = named
		}
		switch {
		case len(candidates) == 1:
			fv.Set(candidates[0].v)
		default:
			if u, ok := cfg.useFor(sf.Type); ok {
				fv.Set(u)
			} else if r := lookupIface(sf.Type); r != nil {
				fv.Set(reflect.ValueOf(r.new(t, opts...)))
			} else {
				continue
			}
		}
		n++
	}
	return n
}

// settable makes a struct field settable even when it is unexported.
func settable(f reflect.Value) reflect.Value {
	if f.CanSet() {
		return f
	}
	return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
}

// Setup creates a test fixture, in the spirit of Mockito's @Mock and
// @InjectMocks:
//
//	type fixture struct {
//		Repo *MockOrderRepo
//		Pay  *MockPaymentGateway
//		Svc  *Checkout
//	}
//	f := mock.Setup[fixture](t)
//
// The fixture's fields are filled in three steps:
//
//   - every field whose type is a generated mock gets a new mock;
//   - every other field gets a matching Use value, if there is one;
//   - every remaining struct or pointer-to-struct field is a subject: it is
//     created and its fields are filled with the fixture's mocks (matched by
//     type, then by field name), Use values, or new mocks. A subject into
//     which nothing could be injected is left untouched.
func Setup[F any](t testing.TB, opts ...Option) *F {
	t.Helper()
	typ := reflect.TypeFor[F]()
	if typ.Kind() != reflect.Struct {
		t.Fatalf("doppel: Setup[%s]: not a struct type", typ)
		return nil
	}
	cfg := applyOptions(opts)
	f := reflect.New(typ)
	fv := f.Elem()

	var mocks []fixtureMock
	for i := range typ.NumField() {
		sf := typ.Field(i)
		if r := lookupMock(sf.Type); r != nil {
			m := reflect.ValueOf(r.new(t, opts...))
			settable(fv.Field(i)).Set(m)
			mocks = append(mocks, fixtureMock{name: sf.Name, v: m})
		}
	}
	for i := range typ.NumField() {
		sf := typ.Field(i)
		field := settable(fv.Field(i))
		if !field.IsZero() {
			continue
		}
		if u, ok := cfg.useFor(sf.Type); ok {
			field.Set(u)
			continue
		}
		st := sf.Type
		isPtr := st.Kind() == reflect.Pointer
		if isPtr {
			st = st.Elem()
		}
		if st.Kind() != reflect.Struct {
			continue
		}
		subject := reflect.New(st)
		if fillStruct(t, subject.Elem(), cfg, opts, mocks) == 0 {
			continue
		}
		if isPtr {
			field.Set(subject)
		} else {
			field.Set(subject.Elem())
		}
	}
	return f.Interface().(*F)
}
