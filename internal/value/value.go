// Package value compares and describes values for doppel's matchers,
// assertions and failure messages.
package value

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"unsafe"
)

// Format describes v for failure messages. It never follows a top-level
// pointer: the value behind it may be in use by another goroutine (a context
// being cancelled, say), and reading it would race.
func Format(v any) string {
	switch x := v.(type) {
	case nil:
		return "nil"
	case context.Context:
		return "context.Context"
	case error:
		return fmt.Sprintf("error(%q)", x.Error())
	case string:
		return strconv.Quote(x)
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return fmt.Sprintf("(%T)(nil)", v)
		}
		return fmt.Sprintf("(%T)(%p)", v, v)
	}
	return fmt.Sprintf("%#v", v)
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

// visit is a pair of references being compared, so cyclic values end.
type visit struct {
	a, b unsafe.Pointer
	typ  reflect.Type
}

// equal compares two values of the same type. Both are addressable and
// were not reached through unexported fields, so their methods can be called.
func equal(a, b reflect.Value, seen map[visit]bool) bool {
	if eq, ok := equalMethod(a); ok && !nilPointer(a) && !nilPointer(b) {
		return eq(b)
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice:
		if a.IsNil() || b.IsNil() {
			return a.IsNil() == b.IsNil()
		}
		if a.Kind() == reflect.Slice && a.Len() != b.Len() {
			return false
		}
		v := visit{a.UnsafePointer(), b.UnsafePointer(), a.Type()}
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

// equalMethod returns v's method Equal(T) bool, where T is v's type, if it
// has one. The method may have a pointer receiver: v is addressable.
func equalMethod(v reflect.Value) (func(reflect.Value) bool, bool) {
	t := v.Type()
	if t.Kind() == reflect.Interface {
		return nil, false
	}
	for _, recv := range []reflect.Value{v, v.Addr()} {
		m := recv.MethodByName("Equal")
		if !m.IsValid() {
			continue
		}
		mt := m.Type()
		if mt.NumIn() == 1 && mt.In(0) == t && mt.NumOut() == 1 && mt.Out(0).Kind() == reflect.Bool {
			return func(other reflect.Value) bool { return m.Call([]reflect.Value{other})[0].Bool() }, true
		}
	}
	return nil, false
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
