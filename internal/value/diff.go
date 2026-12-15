package value

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Difference is one place where two values differ.
type Difference struct {
	Path     string // such as .Ports[1], ["key"] or line 2; empty for the values themselves
	Actual   string
	Expected string
}

const (
	// maxShown is the most characters of a value a Difference shows.
	maxShown = 200
	// lead is how many equal characters a Difference shows before the
	// first different one, when the values are cut to show it.
	lead = 40
)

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

// add records a difference, shortening the two descriptions together so
// they show where they first differ.
func (d *differ) add(path, actual, expected string) {
	ra, rb, start := window([]rune(actual), []rune(expected))
	d.addShown(path, cut(ra, start), cut(rb, start))
}

// addShown records a difference whose descriptions are short enough.
func (d *differ) addShown(path, actual, expected string) {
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
		d.addStrings(path, a, b)
		return
	}
	for i := range max(len(la), len(lb)) {
		p := strings.TrimSpace(fmt.Sprintf("%s line %d", path, i+1))
		switch {
		case i >= len(la):
			d.add(p, "no line", describe(lb[i]))
		case i >= len(lb):
			d.add(p, describe(la[i]), "no line")
		case la[i] != lb[i]:
			d.addStrings(p, la[i], lb[i])
		default:
			continue
		}
		return
	}
}

// addStrings records two different strings. Long ones are cut around their
// first different character, whose position the path then gives, counted
// in the strings themselves rather than in their quoted form. They are
// compared and cut as bytes, and quoted from the originals, so strings
// differing in invalid UTF-8, shown as \xff, don't look alike. Lengths are
// measured as shown: an escape such as \xff counts as 4 characters.
func (d *differ) addStrings(path, a, b string) {
	if shownWidth(a) <= maxShown && shownWidth(b) <= maxShown {
		d.addShown(path, strconv.Quote(a), strconv.Quote(b))
		return
	}
	same := 0
	for same < min(len(a), len(b)) && a[same] == b[same] {
		same++
	}
	for same > 0 && same < len(a) && !utf8.RuneStart(a[same]) {
		same-- // back to the start of the character that differs
	}
	start := 0
	if shownWidth(a[:same]) > maxShown-lead {
		start = back(a, same, lead)
		path = strings.TrimSpace(fmt.Sprintf("%s character %d", path, utf8.RuneCountInString(a[:same])+1))
	}
	d.addShown(path, cutString(a, start), cutString(b, start))
}

// shownWidth returns how many characters s takes once quoted, without the
// quotes.
func shownWidth(s string) int { return utf8.RuneCountInString(strconv.Quote(s)) - 2 }

// forward returns the byte offset after the characters of s from the byte
// offset from that fit in width shown characters. An invalid byte is one
// character, shown as one escape.
func forward(s string, from, width int) int {
	for from < len(s) {
		_, size := utf8.DecodeRuneInString(s[from:])
		if width -= shownWidth(s[from : from+size]); width < 0 {
			break
		}
		from += size
	}
	return from
}

// back returns the byte offset before the characters of s up to the byte
// offset to that fit in width shown characters.
func back(s string, to, width int) int {
	for to > 0 {
		_, size := utf8.DecodeLastRuneInString(s[:to])
		if width -= shownWidth(s[to-size : to]); width < 0 {
			break
		}
		to -= size
	}
	return to
}

// cutString quotes the characters of s from the byte offset start that fit
// in maxShown shown characters, with … where characters were left out.
func cutString(s string, start int) string {
	start = min(start, len(s))
	end := forward(s, start, maxShown)
	q := strconv.Quote(s[start:end])
	if start > 0 {
		q = "…" + q
	}
	if end < len(s) {
		q += "…"
	}
	return q
}

// window returns where to start showing a and b: at 0, unless they are too
// long to show whole and first differ too far in, then lead characters
// before the first difference.
func window(a, b []rune) ([]rune, []rune, int) {
	if len(a) <= maxShown && len(b) <= maxShown {
		return a, b, 0
	}
	same := 0
	for same < min(len(a), len(b)) && a[same] == b[same] {
		same++
	}
	if same <= maxShown-lead {
		return a, b, 0
	}
	return a, b, same - lead
}

// cut shows at most maxShown characters of r, formatted text, from start,
// with … where characters were left out.
func cut(r []rune, start int) string {
	start = min(start, len(r))
	end := min(len(r), start+maxShown)
	s := string(r[start:end])
	if start > 0 {
		s = "…" + s
	}
	if end < len(r) {
		s += "…"
	}
	return s
}

// describe formats v for a Difference. Unlike Format, it shows the value
// behind a non-nil pointer, not its address: an assertion's values belong
// to the test's goroutine.
func describe(v any) string {
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer && !rv.IsNil() {
		return "&" + Format(rv.Elem().Interface())
	}
	return Format(v)
}

// describeTyped is describe with the dynamic type, for values whose types
// differ: 1 and int64(1) look alike.
func describeTyped(v any) string {
	if v == nil {
		return "nil"
	}
	return fmt.Sprintf("%s (%T)", describe(v), v)
}

// Short describes v on its own, as a Difference would, cut to maxShown
// characters.
func Short(v any) string { return cut([]rune(describe(v)), 0) }
