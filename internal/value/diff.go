package value

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// Difference is one place where two values differ.
type Difference struct {
	Path     string // such as .Ports[1], ["key"] or line 2; empty for the values themselves
	Actual   string
	Expected string
}

// maxShown is the most characters of a value a Difference shows.
const maxShown = 200

// Diff lists where actual and expected differ, comparing like Equal, in the
// order a reader would scan them: struct fields in declaration order, list
// elements by index, map keys sorted. It lists at most limit differences, and
// reports how many it left out.
func Diff(actual, expected any, limit int) (diffs []Difference, more int) {
	d := &differ{limit: limit, seen: map[visit]bool{}}
	if actual == nil || expected == nil || reflect.TypeOf(actual) != reflect.TypeOf(expected) {
		if !Equal(actual, expected) {
			d.add("", describeTyped(actual), describeTyped(expected))
		}
		return d.diffs, d.more
	}
	d.walk("", addressable(reflect.ValueOf(actual)), addressable(reflect.ValueOf(expected)))
	return d.diffs, d.more
}

type differ struct {
	limit int
	diffs []Difference
	more  int
	seen  map[visit]bool
}

func (d *differ) add(path, actual, expected string) {
	if len(d.diffs) < d.limit {
		d.diffs = append(d.diffs, Difference{Path: path, Actual: actual, Expected: expected})
	} else {
		d.more++
	}
}

func (d *differ) leaf(path string, a, b reflect.Value) {
	d.add(path, describe(a.Interface()), describe(b.Interface()))
}

// walk lists the differences between a and b, two values of the same type,
// addressable and readable, like equal's arguments.
func (d *differ) walk(path string, a, b reflect.Value) {
	if equal(a, b, map[visit]bool{}) {
		return
	}
	info := infoOf(a.Type())
	if info.method >= 0 && !nilPointer(a) && !nilPointer(b) {
		d.leaf(path, a, b) // the type decides what equal means: show the values
		return
	}
	switch a.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice:
		if a.IsNil() || b.IsNil() {
			d.leaf(path, a, b)
			return
		}
		v := visitOf(a, b)
		if d.seen[v] {
			return
		}
		d.seen[v] = true
	}
	switch a.Kind() {
	case reflect.Pointer:
		d.walk(path, a.Elem(), b.Elem())
	case reflect.Interface:
		ea, eb := a.Elem(), b.Elem()
		if !ea.IsValid() || !eb.IsValid() || ea.Type() != eb.Type() {
			d.add(path, describeTyped(a.Interface()), describeTyped(b.Interface()))
			return
		}
		d.walk(path, addressable(ea), addressable(eb))
	case reflect.Struct:
		for i := range a.NumField() {
			d.walk(path+"."+a.Type().Field(i).Name, exported(a.Field(i)), exported(b.Field(i)))
		}
	case reflect.Array, reflect.Slice:
		if a.Len() != b.Len() {
			d.add(path, fmt.Sprintf("length %d", a.Len()), fmt.Sprintf("length %d", b.Len()))
		}
		for i := range min(a.Len(), b.Len()) {
			d.walk(fmt.Sprintf("%s[%d]", path, i), a.Index(i), b.Index(i))
		}
	case reflect.Map:
		d.walkMap(path, a, b)
	case reflect.String:
		d.walkString(path, a.String(), b.String())
	default:
		d.leaf(path, a, b)
	}
}

func (d *differ) walkMap(path string, a, b reflect.Value) {
	// Each map's own values are read by iterating, never by looking a key up:
	// a key not equal to itself, like NaN, can't be found even in its own map.
	type entry struct {
		key, val reflect.Value
		inA      bool
	}
	var entries []entry
	for k, v := range a.Seq2() {
		entries = append(entries, entry{k, v, true})
	}
	for k, v := range b.Seq2() {
		if !a.MapIndex(k).IsValid() {
			entries = append(entries, entry{k, v, false})
		}
	}
	slices.SortStableFunc(entries, func(x, y entry) int {
		return strings.Compare(Format(x.key.Interface()), Format(y.key.Interface()))
	})
	for _, e := range entries {
		p := path + "[" + Format(e.key.Interface()) + "]"
		if !e.inA {
			d.add(p, "no entry", describe(e.val.Interface()))
			continue
		}
		vb := b.MapIndex(e.key)
		if !vb.IsValid() {
			d.add(p, describe(e.val.Interface()), "no entry")
			continue
		}
		d.walk(p, addressable(e.val), addressable(vb))
	}
}

// walkString shows the first differing line of multi-line strings, and
// whole single-line strings.
func (d *differ) walkString(path, a, b string) {
	la, lb := strings.Split(a, "\n"), strings.Split(b, "\n")
	if len(la) == 1 && len(lb) == 1 {
		d.add(path, describe(a), describe(b))
		return
	}
	for i := range max(len(la), len(lb)) {
		line := func(ls []string) string {
			if i < len(ls) {
				return describe(ls[i])
			}
			return "no line"
		}
		if i >= len(la) || i >= len(lb) || la[i] != lb[i] {
			d.add(strings.TrimSpace(fmt.Sprintf("%s line %d", path, i+1)), line(la), line(lb))
			return
		}
	}
}

// describe formats v for a Difference, shortened to maxShown characters.
// Unlike Format, it shows the value behind a non-nil pointer, not its
// address: an assertion's values belong to the test's goroutine.
func describe(v any) string {
	s := Format(v)
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && !rv.IsNil() {
		s = "&" + Format(rv.Elem().Interface())
	}
	if r := []rune(s); len(r) > maxShown {
		return string(r[:maxShown]) + "…"
	}
	return s
}

// describeTyped is describe with the dynamic type, for values whose types
// differ: 1 and int64(1) look alike.
func describeTyped(v any) string {
	if v == nil {
		return "nil"
	}
	return fmt.Sprintf("%s (%T)", describe(v), v)
}
