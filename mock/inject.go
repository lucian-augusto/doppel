package mock

import (
	"context"
	"fmt"
	"reflect"
	"runtime"
	"slices"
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
// mock; call it yourself for an instantiation of a generic mock, in each
// test that needs it:
//
//	mock.Register[Store[string, int]](NewMockStore[string, int])
//
// Registering the same mock type for I again does nothing. Registering a
// different one panics.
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
		if prev.mock == mt {
			return // registered again, by another test or another -count run
		}
		panic(fmt.Sprintf("doppel: Register[%s]: already registered to %s, not %s", it, prev.mock, mt))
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
// mocks. It only applies to them: a mock's constructor given Use fails the
// test.
//
//	svc := mock.Inject[Service](t, mock.Use(slog.New(slog.DiscardHandler)))
func Use(v any) Option {
	if v == nil {
		panic("doppel: Use(nil): pass a typed value")
	}
	return Option{apply: func(c *config) { c.uses = append(c.uses, v) }, use: true}
}

func applyOptions(opts []Option) config {
	var c config
	for _, o := range opts {
		if o.apply != nil {
			o.apply(&c)
		}
	}
	return c
}

// mockOptions returns opts without the Use values, for the mocks that
// injection creates.
func mockOptions(opts []Option) []Option {
	return slices.DeleteFunc(slices.Clone(opts), func(o Option) bool { return o.use })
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

// Mocks holds the mocks Construct created. Retrieve one with Get.
type Mocks struct {
	list []any
}

// Get returns a mock of type M. from is either the field or value holding
// the mock (svc.Repo, not svc) or the *Mocks returned by Construct. It fails
// the test if no single mock of type M is found.
//
//	repo := mock.Get[*MockOrderRepo](t, svc.Repo)
func Get[M any](t testing.TB, from any) M {
	t.Helper()
	var zero M
	mt := reflect.TypeFor[M]()
	if ms, ok := from.(*Mocks); ok {
		var found []M
		var have []string
		for _, m := range ms.list {
			if v, ok := m.(M); ok {
				found = append(found, v)
			}
			have = append(have, reflect.TypeOf(m).String())
		}
		switch len(found) {
		case 1:
			return found[0]
		case 0:
			t.Fatalf("doppel: Get[%s]: no mock of that type was created (created: %s)", mt, strings.Join(have, ", "))
		default:
			t.Fatalf("doppel: Get[%s]: %d mocks of that type were created; use mock.Setup to name them", mt, len(found))
		}
		return zero
	}
	v, ok := from.(M)
	if !ok {
		hint := "was a mock injected there?"
		if fields := fieldsHolding(from, mt); len(fields) > 0 {
			hint = fmt.Sprintf("pass the field that holds the mock: mock.Get[%s](t, x.%s)", mt, fields[0])
		}
		t.Fatalf("doppel: Get[%s]: actual %T, expected a %s (%s)", mt, from, mt, hint)
		return zero
	}
	return v
}

// fieldsHolding returns the names of the fields of from, a struct or a
// pointer to one, whose current value has type mt.
func fieldsHolding(from any, mt reflect.Type) []string {
	v := reflect.ValueOf(from)
	if v.Kind() == reflect.Pointer && !v.IsNil() {
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil
	}
	var names []string
	for i := range v.NumField() {
		f := v.Field(i)
		if f.Kind() == reflect.Interface && !f.IsNil() {
			f = f.Elem()
		}
		if f.IsValid() && f.Type() == mt {
			names = append(names, v.Type().Field(i).Name)
		}
	}
	return names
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
	opts = mockOptions(opts)
	v := reflect.New(typ)
	if n := fillStruct(t, v.Elem(), cfg, opts, nil); n == 0 {
		t.Fatalf(
			"doppel: Inject[%s]: no field could be filled: no registered mock or Use value matches any field type",
			typ,
		)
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
	opts = mockOptions(opts)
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

var contextType = reflect.TypeFor[context.Context]()

// Construct calls ctor, a constructor function, providing every parameter:
// a matching Use value, t.Context() for a context.Context, or a new mock
// for a registered interface. Variadic parameters (such as functional
// options) are left empty. ctor must return T, or (T, error); an error
// fails the test.
//
//	svc, mocks := mock.Construct[*Refunds](t, NewRefunds, mock.Use(logger))
//	repo := mock.Get[*MockOrderRepo](t, mocks)
func Construct[T any](t testing.TB, ctor any, opts ...Option) (T, *Mocks) {
	t.Helper()
	var result T
	ms := &Mocks{}
	cv := reflect.ValueOf(ctor)
	if cv.Kind() != reflect.Func || cv.IsNil() {
		t.Fatalf("doppel: Construct: ctor is %T, not a function", ctor)
		return result, ms
	}
	ct := cv.Type()
	name := funcName(cv)
	want := reflect.TypeFor[T]()
	errorType := reflect.TypeFor[error]()
	if ct.NumOut() == 0 || ct.NumOut() > 2 || !ct.Out(0).AssignableTo(want) ||
		(ct.NumOut() == 2 && ct.Out(1) != errorType) {
		t.Fatalf(
			"doppel: Construct[%s]: %s has type %s, expected a function returning %s or (%s, error)",
			want,
			name,
			ct,
			want,
			want,
		)
		return result, ms
	}

	cfg := applyOptions(opts)
	opts = mockOptions(opts)
	n := ct.NumIn()
	if ct.IsVariadic() {
		n--
	}
	args := make([]reflect.Value, n)
	for i := range n {
		pt := ct.In(i)
		if u, ok := cfg.useFor(pt); ok {
			args[i] = u
		} else if pt == contextType {
			args[i] = reflect.ValueOf(t.Context())
		} else if r := lookupIface(pt); r != nil {
			m := r.new(t, opts...)
			ms.list = append(ms.list, m)
			args[i] = reflect.ValueOf(m)
		} else {
			t.Fatalf(
				"doppel: Construct[%s]: cannot provide parameter %d (%s) of %s: "+
					"pass mock.Use(value) or generate a mock for it",
				want,
				i+1,
				pt,
				name,
			)
			return result, ms
		}
	}

	var outs []reflect.Value
	if ct.IsVariadic() {
		// Pass a nil slice, exactly like a plain call with no variadic args.
		outs = cv.CallSlice(append(args, reflect.Zero(ct.In(n))))
	} else {
		outs = cv.Call(args)
	}
	if len(outs) == 2 && !outs[1].IsNil() {
		t.Fatalf("doppel: Construct[%s]: %s returned error: %v", want, name, outs[1].Interface())
		return result, ms
	}
	reflect.ValueOf(&result).Elem().Set(outs[0])
	return result, ms
}

func funcName(v reflect.Value) string {
	fn := runtime.FuncForPC(v.Pointer())
	if fn == nil {
		return v.Type().String()
	}
	name := fn.Name()
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return name
}
