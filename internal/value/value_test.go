package value

import (
	"errors"
	"math"
	"net"
	"reflect"
	"testing"
	"time"
)

type withTime struct {
	At   time.Time
	when time.Time // unexported: Equal is still used
}

// money has an Equal method on its pointer.
type money struct{ cents int }

func (m *money) Equal(o money) bool { return m.cents/100 == o.cents/100 } // whole units only

// loose has an Equal method of the wrong shape, which is ignored.
type loose struct{ n int }

func (loose) Equal(any) bool { return true }

type node struct {
	Val  int
	Next *node
}

func TestEqual(t *testing.T) {
	utc := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	brt := utc.In(time.FixedZone("BRT", -3*60*60)) // the same instant
	later := utc.Add(time.Second)

	ring1 := &node{Val: 1}
	ring1.Next = ring1
	ring2 := &node{Val: 1}
	ring2.Next = ring2
	ring3 := &node{Val: 2}
	ring3.Next = ring3

	err := errors.New("x")
	nan := math.NaN()
	shared := []float64{nan}

	tests := []struct {
		name string
		a, b any
		want bool
	}{
		{"same ints", 1, 1, true},
		{"different ints", 1, 2, false},
		{"different types", 1, int64(1), false},
		{"nil and nil", nil, nil, true},
		{"nil and value", nil, 0, false},
		{"time in other zone", utc, brt, true},
		{"different times", utc, later, false},
		{"time in struct", withTime{At: utc}, withTime{At: brt}, true},
		{"time in unexported field", withTime{when: utc}, withTime{when: brt}, true},
		{"different unexported times", withTime{when: utc}, withTime{when: later}, false},
		{"times in slice", []time.Time{utc}, []time.Time{brt}, true},
		{"times in map", map[string]time.Time{"a": utc}, map[string]time.Time{"a": brt}, true},
		{"times in any", []any{utc}, []any{brt}, true},
		{"time pointers", &utc, &brt, true},
		{"IP forms", net.ParseIP("10.0.0.1"), net.IPv4(10, 0, 0, 1).To4(), true},
		{"pointer-receiver Equal", money{150}, money{199}, true},
		{"pointer-receiver Equal, different", money{150}, money{250}, false},
		{"Equal of the wrong shape is ignored", loose{1}, loose{2}, false},
		{"nil and empty slice", []int(nil), []int{}, false},
		{"slices", []int{1, 2}, []int{1, 2}, true},
		{"slices of different length", []int{1}, []int{1, 2}, false},
		{"maps", map[string]int{"a": 1}, map[string]int{"a": 1}, true},
		{"maps with different keys", map[string]int{"a": 1}, map[string]int{"b": 1}, false},
		{"cycles", ring1, ring2, true},
		{"different cycles", ring1, ring3, false},
		{"same error", err, err, true},
		{"errors with the same text", err, errors.New("x"), true}, // like reflect.DeepEqual: same contents
		{"NaN", nan, nan, false},
		{"the same slice holding NaN", shared, shared, true},
		{"nil funcs", (func())(nil), (func())(nil), true},
		{"non-nil funcs", func() {}, func() {}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Equal(tt.a, tt.b); got != tt.want {
				t.Errorf("Equal(%#v, %#v) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}

func TestFormat(t *testing.T) {
	var p *int
	tests := []struct {
		v    any
		want string
	}{
		{nil, "nil"},
		{"a", `"a"`},
		{errors.New("boom"), `error("boom")`},
		{p, "(*int)(nil)"},
		{[]int{1}, "[]int{1}"},
	}
	for _, tt := range tests {
		if got := Format(tt.v); got != tt.want {
			t.Errorf("Format(%#v) = %s, want %s", tt.v, got, tt.want)
		}
	}
}

type plainRecord struct {
	ID    int
	Name  string
	Tags  []string
	Score float64
}

type timedRecord struct {
	ID int
	At time.Time
}

// benchmarkEqual compares two equal values with Equal and, for reference,
// reflect.DeepEqual.
func benchmarkEqual(b *testing.B, x, y any) {
	b.Run("Equal", func(b *testing.B) {
		for b.Loop() {
			if !Equal(x, y) {
				b.Fatal("not equal")
			}
		}
	})
	b.Run("DeepEqual", func(b *testing.B) {
		for b.Loop() {
			reflect.DeepEqual(x, y)
		}
	})
}

func BenchmarkEqual(b *testing.B) {
	const n = 10_000
	plain := func() []plainRecord {
		s := make([]plainRecord, n)
		for i := range s {
			s[i] = plainRecord{ID: i, Name: "record", Tags: []string{"a", "b"}, Score: 1.5}
		}
		return s
	}
	timed := func() []timedRecord {
		s := make([]timedRecord, n)
		for i := range s {
			s[i] = timedRecord{ID: i, At: time.Unix(int64(i), 0)}
		}
		return s
	}
	boxed := func() []any {
		s := make([]any, n)
		for i := range s {
			s[i] = i
		}
		return s
	}
	b.Run("bytes 1MiB", func(b *testing.B) { benchmarkEqual(b, make([]byte, 1<<20), make([]byte, 1<<20)) })
	b.Run("plain structs", func(b *testing.B) { benchmarkEqual(b, plain(), plain()) })
	b.Run("structs with time", func(b *testing.B) { benchmarkEqual(b, timed(), timed()) })
	b.Run("interfaces", func(b *testing.B) { benchmarkEqual(b, boxed(), boxed()) })
}
