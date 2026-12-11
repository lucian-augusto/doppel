package mock

import (
	"reflect"
	"sync"
)

// snapshot returns a copy of v that shares no slice or map with it, so a
// caller changing an argument after a call doesn't change what was
// recorded.
//
// It follows arrays, struct fields, interface values and the elements of
// slices and maps. Pointers, channels and funcs are kept as they are, and
// so are unexported fields of structs, which reflection can't set. A nil
// slice or map stays nil, and an empty one stays empty.
func snapshot[T any](v T) T {
	var seen map[visit]reflect.Value
	detach(reflect.ValueOf(&v).Elem(), &seen)
	return v
}

// visit identifies a slice or map already copied whose elements can hold
// slices or maps, so a value reaching itself (possible through
// interfaces) is copied once and the copy keeps the cycle.
type visit struct {
	ptr uintptr
	typ reflect.Type
	len int
}

var sharesCache sync.Map // reflect.Type -> bool

// mayShare reports whether values of t can hold a slice or map, directly or
// through arrays, struct fields or interfaces.
func mayShare(t reflect.Type) bool {
	if v, ok := sharesCache.Load(t); ok {
		return v.(bool)
	}
	r := computeMayShare(t, map[reflect.Type]bool{})
	sharesCache.Store(t, r)
	return r
}

func computeMayShare(t reflect.Type, seen map[reflect.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Slice, reflect.Map, reflect.Interface:
		return true
	case reflect.Array:
		return computeMayShare(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			if computeMayShare(t.Field(i).Type, seen) {
				return true
			}
		}
	}
	return false
}

// detach replaces the slices and maps reachable from v, a settable value,
// with copies. seen is allocated on the first slice or map copied.
func detach(v reflect.Value, seen *map[visit]reflect.Value) {
	if !mayShare(v.Type()) {
		return
	}
	switch v.Kind() {
	case reflect.Slice:
		if v.IsNil() {
			return
		}
		key := visit{v.Pointer(), v.Type(), v.Len()}
		if c, ok := (*seen)[key]; ok {
			v.Set(c)
			return
		}
		c := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		reflect.Copy(c, v)
		if mayShare(v.Type().Elem()) { // only then can it be reached again
			remember(seen, key, c)
			for i := range c.Len() {
				detach(c.Index(i), seen)
			}
		}
		v.Set(c)
	case reflect.Map:
		if v.IsNil() {
			return
		}
		key := visit{v.Pointer(), v.Type(), 0}
		if c, ok := (*seen)[key]; ok {
			v.Set(c)
			return
		}
		c := reflect.MakeMapWithSize(v.Type(), v.Len())
		if mayShare(v.Type().Elem()) {
			remember(seen, key, c)
		}
		for it := v.MapRange(); it.Next(); {
			e := reflect.New(v.Type().Elem()).Elem()
			e.Set(it.Value())
			detach(e, seen)
			c.SetMapIndex(it.Key(), e)
		}
		v.Set(c)
	case reflect.Interface:
		// Contexts and errors are usually pointers, or structs without
		// slices: then the value inside has nothing to copy.
		if v.IsNil() || !mayShare(v.Elem().Type()) {
			return
		}
		e := reflect.New(v.Elem().Type()).Elem()
		e.Set(v.Elem())
		detach(e, seen)
		v.Set(e)
	case reflect.Array:
		for i := range v.Len() {
			detach(v.Index(i), seen)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Field(i); f.CanSet() { // unexported fields can't be set
				detach(f, seen)
			}
		}
	}
}

func remember(seen *map[visit]reflect.Value, key visit, copied reflect.Value) {
	if *seen == nil {
		*seen = map[visit]reflect.Value{}
	}
	(*seen)[key] = copied
}
