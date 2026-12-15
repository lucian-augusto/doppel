package value

import (
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// builder makes values from fuzz input: nested slices, maps, pointers and
// structs of scalars, including NaN, invalid UTF-8, unexported fields and
// cycles.
type builder struct {
	data     []byte
	depth    int
	hasEqual bool // a value has an Equal method, which reflect.DeepEqual ignores
}

func (g *builder) next() byte {
	if len(g.data) == 0 {
		return 0
	}
	c := g.data[0]
	g.data = g.data[1:]
	return c
}

func (g *builder) bytes() []byte {
	n := int(g.next() % 64)
	if n > len(g.data) {
		n = len(g.data)
	}
	b := append([]byte(nil), g.data[:n]...)
	g.data = g.data[n:]
	return b
}

type fuzzPair struct {
	A any
	b []int
}

type fuzzNode struct {
	Next *fuzzNode
	V    int
}

var fuzzFloats = []float64{0, 1, -1.5, math.NaN(), math.Inf(1), math.Inf(-1), math.MaxFloat64}

func (g *builder) value() any {
	if g.depth > 4 {
		return int(g.next())
	}
	g.depth++
	defer func() { g.depth-- }()
	switch g.next() % 14 {
	case 0:
		return nil
	case 1:
		return int(int8(g.next()))
	case 2:
		return fuzzFloats[int(g.next())%len(fuzzFloats)]
	case 3:
		return string(g.bytes()) // any bytes: invalid UTF-8, newlines, long strings
	case 4:
		return g.bytes()
	case 5:
		return g.next()%2 == 0
	case 6:
		s := make([]any, g.next()%5)
		for i := range s {
			s[i] = g.value()
		}
		return s
	case 7:
		m := map[string]any{}
		for range g.next() % 4 {
			m[string(g.bytes())] = g.value()
		}
		return m
	case 8:
		m := map[float64]int{}
		for range g.next() % 4 {
			m[fuzzFloats[int(g.next())%len(fuzzFloats)]] = int(g.next()) // NaN keys add entries
		}
		return m
	case 9:
		p := new(any)
		*p = g.value()
		return p
	case 10:
		return fuzzPair{A: g.value(), b: []int{int(g.next())}}
	case 11:
		g.hasEqual = true
		zone := time.UTC
		if g.next()%2 == 0 {
			zone = time.FixedZone("X", 3600)
		}
		return time.Unix(int64(g.next()), 0).In(zone)
	case 12:
		n := &fuzzNode{V: int(g.next())}
		n.Next = n // a cycle
		return n
	default:
		return strings.Repeat("line\n", int(g.next()%60)) + string(g.bytes()) // long and multi-line
	}
}

// values makes two values from data: different ones, or, when the first
// byte is odd, two built alike, so that equal values are common too.
func values(data []byte) (a, b any, hasEqual bool) {
	g := &builder{data: data}
	a = g.value()
	if len(data) > 0 && data[0]%2 == 1 {
		h := &builder{data: data}
		b = h.value()
		return a, b, g.hasEqual || h.hasEqual
	}
	b = g.value()
	return a, b, g.hasEqual
}

func FuzzEqualAndDiff(f *testing.F) {
	for _, seed := range []string{
		"", "\x01", "\x06\x04\x02\x03", "\x07\x03\x02\x08\x03\x02\x03", "\x09\x0c\x05", "\x01\x0a\x03\x02",
		"\x0b\x01\x05\x0b\x00\x05", "\x0d\x30abc\xff\xfe", "\x03\x05\xc3\x28\xe2\x82",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		a, b, hasEqual := values(data)
		equal := Equal(a, b)
		if !hasEqual {
			if deep := reflect.DeepEqual(a, b); equal != deep {
				t.Fatalf("Equal = %v, reflect.DeepEqual = %v, for\n%#v\n%#v", equal, deep, a, b)
			}
		}
		const limit = 10
		diffs, more := Diff(a, b, limit)
		if equal && (len(diffs) > 0 || more > 0) {
			t.Fatalf("Equal values differ at %d paths: %+v", len(diffs)+more, diffs)
		}
		if len(diffs) > limit {
			t.Fatalf("%d differences, over the limit of %d", len(diffs), limit)
		}
		for _, d := range diffs {
			checkValid(t, d.Path) // paths aren't cut: a map key shows whole
			checkShown(t, d.Actual)
			checkShown(t, d.Expected)
		}
		checkShown(t, Short(a))
		_ = Format(a)
	})
}

func FuzzDiffStrings(f *testing.F) {
	f.Add("abc", "abd")
	f.Add("a\nb\nc", "a\nB\nc")
	f.Add(strings.Repeat("x", 300)+"y", strings.Repeat("x", 300)+"z")
	f.Add("\xff\xfe", "\xff\xff")
	f.Add("é", "é")
	f.Add(strings.Repeat("é", 300)+"a", strings.Repeat("é", 300)+"b") // a cut lands next to multi-byte characters
	f.Add(strings.Repeat("x", 200)+"\xe2\x82x", strings.Repeat("x", 200)+"€x")
	f.Fuzz(func(t *testing.T, a, b string) {
		diffs, more := Diff(a, b, 10)
		if (a == b) != (len(diffs) == 0 && more == 0) {
			t.Fatalf("a == b is %v, but Diff found %d differences: %+v", a == b, len(diffs)+more, diffs)
		}
		for _, d := range diffs {
			checkValid(t, d.Path) // paths aren't cut: a map key shows whole
			checkShown(t, d.Actual)
			checkShown(t, d.Expected)
			if d.Actual == d.Expected {
				t.Fatalf("a difference shows the same text on both sides: %+v", d)
			}
			if d.Actual != "no line" && d.Expected != "no line" { // else the line is shown as a value
				checkWhole(t, a, d.Actual)
				checkWhole(t, b, d.Expected)
			}
		}
	})
}

// checkShown fails unless s, a value shown in a failure message, is valid
// UTF-8 and cut to maxShown characters, plus quotes and the … marking cuts.
func checkShown(t *testing.T, s string) {
	t.Helper()
	if !utf8.ValidString(s) {
		t.Fatalf("invalid UTF-8 in %q", s)
	}
	if n := utf8.RuneCountInString(s); n > maxShown+4 {
		t.Fatalf("%d characters shown, want %d at most: %q", n, maxShown+4, s)
	}
}

// checkValid fails unless s is valid UTF-8.
func checkValid(t *testing.T, s string) {
	t.Helper()
	if !utf8.ValidString(s) {
		t.Fatalf("invalid UTF-8 in %q", s)
	}
}

// checkWhole fails unless shown, a side of a difference between strings,
// is a piece of s that starts and ends where characters of s do: a cut
// never splits a character, even one the other string doesn't share.
func checkWhole(t *testing.T, s, shown string) {
	t.Helper()
	piece, err := strconv.Unquote(strings.TrimSuffix(strings.TrimPrefix(shown, "…"), "…"))
	if err != nil {
		t.Fatalf("%s is not a quoted string: %v", shown, err)
	}
	starts := map[int]bool{len(s): true} // where characters of s start, decoded from its start
	for i := 0; i < len(s); {
		starts[i] = true
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	for i := 0; i+len(piece) <= len(s); i++ {
		if s[i:i+len(piece)] == piece && starts[i] && starts[i+len(piece)] {
			return
		}
	}
	t.Fatalf("%s is not a piece of %q cut between characters", shown, s)
}
