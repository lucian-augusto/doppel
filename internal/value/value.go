// Package value compares and describes values for doppel's matchers,
// assertions and failure messages.
package value

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"sync"
	"unsafe"
)

// Format describes v for failure messages. It never follows a top-level
// pointer: the value behind it may be in use by another goroutine (a context
// being cancelled, say), and reading it would race.
func Format(v any) string {
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && rv.IsNil() {
		return fmt.Sprintf("(%T)(nil)", v) // before calling methods such as Error on it
	}
	switch x := v.(type) {
	case nil:
		return "nil"
	case context.Context:
		return "context.Context"
	case error:
		return formatError(x)
	case string:
		return strconv.Quote(x)
	}
	if reflect.ValueOf(v).Kind() == reflect.Pointer {
		return fmt.Sprintf("(%T)(%p)", v, v)
	}
	return fmt.Sprintf("%#v", v)
}

// formatError describes err without letting its Error method crash the
// failure message: it isn't called on a nil map, slice, func or channel,
// which would usually panic, and a panic is reported instead.
func formatError(err error) (s string) {
	switch rv := reflect.ValueOf(err); rv.Kind() {
	case reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		if rv.IsNil() {
			return fmt.Sprintf("(%T)(nil)", err)
		}
	}
	defer func() {
		if r := recover(); r != nil {
			s = fmt.Sprintf("%T(<Error panicked: %v>)", err, r)
		}
	}()
	return fmt.Sprintf("error(%q)", err.Error())
}

// Equal reports whether a and b hold the same value. It compares like
// reflect.DeepEqual, except that a value whose type has a method
//
//	func (T) Equal(T) bool
//
// is compared with that method, at every level: a struct holding a
// time.Time, even in an unexported field, compares the times with
// time.Time.Equal.
func Equal(a, b any) bool {
	if a == nil || b == nil {
		return a == b
	}
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Type() != vb.Type() {
		return false
	}
	return equal(addressable(va), addressable(vb), map[visit]bool{})
}

// visit is a pair of references being compared, so cyclic values end and
// shared ones are compared once. A slice is a view of its array, so its
// length is part of it: a longer slice of the same array is another
// comparison.
type visit struct {
	a, b       unsafe.Pointer
	typ        reflect.Type
	aLen, bLen int
}

// visitOf returns the visit for a and b, pointers, maps or slices of the
// same type.
func visitOf(a, b reflect.Value) visit {
	v := visit{a: a.UnsafePointer(), b: b.UnsafePointer(), typ: a.Type()}
	if a.Kind() == reflect.Slice {
		v.aLen, v.bLen = a.Len(), b.Len()
	}
	return v
}

// equal compares two values of the same type. Both are addressable and
// were not reached through unexported fields, so their methods can be called.
func equal(a, b reflect.Value, seen map[visit]bool) bool {
	info := infoOf(a.Type())
	if info.plain {
		switch a.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map, reflect.Struct, reflect.Func:
			return reflect.DeepEqual(a.Interface(), b.Interface())
		}
		return a.Equal(b) // basic kinds, channels and unsafe pointers: no need to box them
	}
	if info.method >= 0 && !nilPointer(a) && !nilPointer(b) {
		recv := a
		if info.onPointer {
			recv = a.Addr()
		}
		return recv.Type().Method(info.method).Func.Call([]reflect.Value{recv, b})[0].Bool()
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		if a.Kind() == reflect.Slice && a.Len() != b.Len() {
			return false
		}
		v := visitOf(a, b)
		if v.a == v.b || seen[v] {
			return true
		}
		seen[v] = true
	}
	switch a.Kind() {
	case reflect.Pointer:
		return equal(a.Elem(), b.Elem(), seen)
	case reflect.Interface:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		ea, eb := a.Elem(), b.Elem()
		return ea.Type() == eb.Type() && equal(addressable(ea), addressable(eb), seen)
	case reflect.Array, reflect.Slice:
		if a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			if !equal(a.Index(i), b.Index(i), seen) {
				return false
			}
		}
		return true
	case reflect.Struct:
		for i := range a.NumField() {
			if !equal(exported(a.Field(i)), exported(b.Field(i)), seen) {
				return false
			}
		}
		return true
	case reflect.Map:
		if a.Len() != b.Len() {
			return false
		}
		for k, va := range a.Seq2() {
			vb := b.MapIndex(k)
			if !vb.IsValid() || !equal(addressable(va), addressable(vb), seen) {
				return false
			}
		}
		return true
	case reflect.Func:
		return a.IsNil() && b.IsNil()
	default: // basic kinds, channels and unsafe pointers compare with ==
		return a.Equal(b)
	}
}

// typeInfo is what equal needs to know about a type, worked out once.
type typeInfo struct {
	method    int  // index of the type's method Equal(T) bool, or -1
	onPointer bool // the method has a pointer receiver
	plain     bool // no Equal method can be reached: reflect.DeepEqual compares it the same way
}

var infos sync.Map // reflect.Type to typeInfo

func infoOf(t reflect.Type) typeInfo {
	if info, ok := infos.Load(t); ok {
		return info.(typeInfo)
	}
	info := typeInfo{method: -1}
	for _, recv := range []reflect.Type{t, reflect.PointerTo(t)} {
		if i, ok := equalMethod(recv, t); ok {
			info.method, info.onPointer = i, recv != t
			break
		}
	}
	info.plain = info.method < 0 && plain(t, map[reflect.Type]bool{})
	infos.Store(t, info)
	return info
}

// equalMethod returns the index of recv's method Equal(t) bool, if it has one.
func equalMethod(recv, t reflect.Type) (int, bool) {
	if recv.Kind() == reflect.Interface {
		return 0, false
	}
	m, ok := recv.MethodByName("Equal")
	if !ok {
		return 0, false
	}
	mt := m.Type // the receiver is its first parameter
	if mt.NumIn() != 2 || mt.In(1) != t || mt.NumOut() != 1 || mt.Out(0).Kind() != reflect.Bool {
		return 0, false
	}
	return m.Index, true
}

// plain reports whether no value of type t can hold, at any level, a value
// compared with an Equal method. Interfaces aren't plain: they can hold
// anything. Map keys don't count: they are looked up with ==, as in
// reflect.DeepEqual. Types in seen are being checked further up, and are
// taken as plain: a recursive type adds no type of its own.
func plain(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return true
	}
	seen[t] = true
	if t.Kind() == reflect.Interface {
		return false
	}
	for _, recv := range []reflect.Type{t, reflect.PointerTo(t)} {
		if _, ok := equalMethod(recv, t); ok {
			return false
		}
	}
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
		return plain(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			if !plain(t.Field(i).Type, seen) {
				return false
			}
		}
	}
	return true
}

func nilPointer(v reflect.Value) bool { return v.Kind() == reflect.Pointer && v.IsNil() }

// addressable returns an addressable copy of v, unless v already is.
func addressable(v reflect.Value) reflect.Value {
	if v.CanAddr() {
		return v
	}
	c := reflect.New(v.Type()).Elem()
	c.Set(v)
	return c
}

// exported returns v, an addressable struct field, as if it were exported,
// so its value can be read and its methods called.
func exported(v reflect.Value) reflect.Value {
	if v.CanInterface() {
		return v
	}
	return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
}
