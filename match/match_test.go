package match

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

// check reports whether m matches each value as expected, and describes
// itself as desc.
func check[T any](t *testing.T, m Matcher[T], desc string, matches []T, rejects []T) {
	t.Helper()
	if got := m.String(); got != desc {
		t.Errorf("String() = %s, want %s", got, desc)
	}
	for _, v := range matches {
		if !m.Matches(v) {
			t.Errorf("%s does not match %#v", desc, v)
		}
	}
	for _, v := range rejects {
		if m.Matches(v) {
			t.Errorf("%s matches %#v", desc, v)
		}
	}
}

func TestEq(t *testing.T) {
	utc := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	brt := utc.In(time.FixedZone("BRT", -3*60*60))
	check(t, Eq(utc), "time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)",
		[]time.Time{utc, brt}, []time.Time{utc.Add(time.Second)})
	check(t, Eq([]int{1, 2}), "[]int{1, 2}", [][]int{{1, 2}}, [][]int{nil, {2, 1}})
	check(t, Contains(utc), "Contains(time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC))",
		[][]time.Time{{brt}}, [][]time.Time{nil})
}

func TestSame(t *testing.T) {
	type config struct{ Name string }
	a := &config{Name: "a"}
	twin := &config{Name: "a"} // equal value, different object
	m := Same(a)
	if !m.Matches(a) {
		t.Error("Same(a) does not match a")
	}
	if m.Matches(twin) || m.Matches(nil) {
		t.Error("Same(a) matches another pointer")
	}
	if !Eq(a).Matches(twin) {
		t.Error("Eq(a) does not match an equal pointer") // the difference between Eq and Same
	}
	if !Same[config](nil).Matches(nil) {
		t.Error("Same(nil) does not match nil")
	}
	if got, want := m.String(), fmt.Sprintf("Same((*match.config)(%p))", a); got != want {
		t.Errorf("String() = %s, want %s", got, want)
	}
}

type orderID string

// TestStringMatchersOnOwnTypes covers string types of your own, as a mocked
// method's parameter can have: they need a Matcher[orderID].
func TestStringMatchersOnOwnTypes(t *testing.T) {
	func(Matcher[string]) {}(HasPrefix("o-")) // an untyped constant still gives a Matcher[string]
	check(t, HasPrefix[orderID]("o-"), `HasPrefix("o-")`, []orderID{"o-1"}, []orderID{"x-1"})
	check(t, HasPrefix(orderID("o-")), `HasPrefix("o-")`, []orderID{"o-1"}, []orderID{"x-1"})
	check(t, HasSuffix[orderID]("-9"), `HasSuffix("-9")`, []orderID{"o-9"}, []orderID{"o-1"})
	check(t, ContainsSubstring[orderID]("-"), `ContainsSubstring("-")`, []orderID{"o-1"}, []orderID{"o1"})
	check(t, MatchesRegexp[orderID](`^o-\d+$`), `MatchesRegexp("^o-\\d+$")`, []orderID{"o-1"}, []orderID{"o-"})
	check(t, Not(HasPrefix[orderID]("o-")), `Not(HasPrefix("o-"))`, []orderID{"x"}, []orderID{"o-1"})

	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), `MatchesRegexp("(")`) {
			t.Errorf("panic = %v, want one naming the pattern", r)
		}
	}()
	MatchesRegexp[orderID]("(")
}

func TestStringMatchers(t *testing.T) {
	check(
		t,
		HasPrefix("order-"),
		`HasPrefix("order-")`,
		[]string{"order-1", "order-"},
		[]string{"Order-1", "x-order-", ""},
	)
	check(t, HasSuffix(".go"), `HasSuffix(".go")`, []string{"a.go", ".go"}, []string{"a.go.txt", "go"})
	check(t, ContainsSubstring("ab"), `ContainsSubstring("ab")`, []string{"ab", "xaby"}, []string{"a b", "ba", ""})
	check(
		t,
		MatchesRegexp(`^o-\d+$`),
		`MatchesRegexp("^o-\\d+$")`,
		[]string{"o-1", "o-42"},
		[]string{"o-", "xo-1", "o-1x"},
	)
	check(t, MatchesRegexp(`\d`), `MatchesRegexp("\\d")`, []string{"a1b"}, []string{"abc"}) // unanchored: any match
}

func TestOrderedMatchers(t *testing.T) {
	check(t, GreaterThan(10), "GreaterThan(10)", []int{11, 100}, []int{10, 9, -1})
	check(t, GreaterThanOrEqual(10), "GreaterThanOrEqual(10)", []int{10, 11}, []int{9})
	check(t, LessThan(2.5), "LessThan(2.5)", []float64{2.4, -3}, []float64{2.5, 3})
	check(t, LessThanOrEqual(2.5), "LessThanOrEqual(2.5)", []float64{2.5, 0}, []float64{2.6})
	check(t, Between(1, 5), "Between(1, 5)", []int{1, 3, 5}, []int{0, 6})
	check(t, Between("b", "d"), `Between("b", "d")`, []string{"b", "c", "cz", "d"}, []string{"a", "da"})
}

func TestCloseTo(t *testing.T) {
	inf, nan := math.Inf(1), math.NaN()
	check(
		t,
		CloseTo(0.3, 1e-9),
		"CloseTo(0.3, 1e-09)",
		[]float64{0.1 + 0.2, 0.3, 0.3 + 5e-10},
		[]float64{0.31, 0.3 + 2e-9, nan},
	)
	check(t, CloseTo(1.0, 0.5), "CloseTo(1, 0.5)", []float64{0.5, 1.5}, []float64{0.4, 1.6}) // both ends included
	check(t, CloseTo(1.0, 0), "CloseTo(1, 0)", []float64{1}, []float64{math.Nextafter(1, 2)})
	check(t, CloseTo(inf, 1), "CloseTo(+Inf, 1)", []float64{inf}, []float64{-inf, math.MaxFloat64, nan})
	check(t, CloseTo(0.0, inf), "CloseTo(0, +Inf)", []float64{-math.MaxFloat64, math.MaxFloat64}, []float64{nan})
	check(t, CloseTo(float32(0.5), 0.1), "CloseTo(0.5, 0.1)", []float32{0.45, 0.55}, []float32{0.3, 0.7})

	type celsius float64
	check(t, CloseTo[celsius](20, 0.5), "CloseTo(20, 0.5)", []celsius{19.5, 20.5}, []celsius{21})
}

// TestContainsOwnSliceType checks the pattern Contains documents for a slice
// type of your own.
func TestContainsOwnSliceType(t *testing.T) {
	type item struct {
		ID   string
		Tags []string // not comparable with ==: That keeps Contains's deep comparison
	}
	type items []item
	want := item{ID: "o-1", Tags: []string{"x"}}
	m := That("holds o-1", func(v items) bool { return Contains(want).Matches(v) })
	check(t, m, `That("holds o-1")`, []items{{{ID: "o-1", Tags: []string{"x"}}}}, []items{nil, {{ID: "o-1"}}})
}

func TestCollectionMatchers(t *testing.T) {
	check(t, HasLength[[]string](2), "HasLength(2)", [][]string{{"a", "b"}}, [][]string{nil, {"a"}})
	check(t, HasLength[map[string]int](1), "HasLength(1)", []map[string]int{{"a": 1}}, []map[string]int{{}})
	check(t, HasLength[string](3), "HasLength(3)", []string{"abc"}, []string{"ab"})
	check(t, Contains("urgent"), `Contains("urgent")`, [][]string{{"a", "urgent"}}, [][]string{nil, {"Urgent"}})

	type order struct {
		ID   string
		Tags []string // not comparable with ==, so Contains compares deeply
	}
	check(t, Contains(order{ID: "o-1", Tags: []string{"x"}}), `Contains(match.order{ID:"o-1", Tags:[]string{"x"}})`,
		[][]order{{{ID: "o-1", Tags: []string{"x"}}}}, [][]order{{{ID: "o-1"}}})
}

func TestErrorIs(t *testing.T) {
	errNotFound := errors.New("not found")
	check(t, ErrorIs(errNotFound), `ErrorIs(error("not found"))`,
		[]error{errNotFound, fmt.Errorf("load order: %w", errNotFound)},
		[]error{nil, errors.New("not found")}) // equal text is not the same error
}

type ctxKey struct{}

func TestDerivedFrom(t *testing.T) {
	ctx := Context(t)
	timeout, cancel := context.WithTimeout(context.WithValue(ctx, ctxKey{}, 1), time.Minute)
	defer cancel()
	sibling := context.WithValue(ctx, ctxKey{}, 2)
	check(t, DerivedFrom(ctx), "DerivedFrom(match.Context of TestDerivedFrom)",
		[]context.Context{ctx, timeout, sibling, context.WithoutCancel(ctx)}, // WithoutCancel: a documented limit
		[]context.Context{nil, context.Background(), context.TODO(), t.Context(), Context(t),
			context.WithValue(context.Background(), ctxKey{}, ctx)}) // holding ctx as a value isn't deriving from it
	// Built from a derived context, it matches the same contexts.
	check(t, DerivedFrom(timeout), "DerivedFrom(match.Context of TestDerivedFrom)",
		[]context.Context{ctx, sibling}, []context.Context{context.Background()})
	t.Run("sub", func(t *testing.T) {
		check(t, DerivedFrom(Context(t)), "DerivedFrom(match.Context of TestDerivedFrom/sub)", nil,
			[]context.Context{ctx})
	})
}

func TestAndOr(t *testing.T) {
	check(t, And(HasPrefix("o-"), Not(HasSuffix("-0"))), `And(HasPrefix("o-"), Not(HasSuffix("-0")))`,
		[]string{"o-1"}, []string{"o-0", "x-1"})
	check(t, Or(Eq("a"), Eq("b")), `Or("a", "b")`, []string{"a", "b"}, []string{"c"})
	check(t, And(GreaterThan(0)), "And(GreaterThan(0))", []int{1}, []int{0})
}

func TestMatcherMisusePanics(t *testing.T) {
	tests := []struct {
		name string
		fn   func()
		want string
	}{
		{"bad regexp", func() { MatchesRegexp("(") }, `doppel: MatchesRegexp("("): error parsing regexp`},
		{"Between reversed", func() { Between(5, 1) }, "doppel: Between(5, 1): low is greater than high"},
		{"CloseTo negative delta", func() { CloseTo(1.0, -0.1) }, "doppel: CloseTo(1, -0.1): delta must be 0 or more"},
		{"CloseTo NaN delta", func() { CloseTo(1.0, math.NaN()) }, "doppel: CloseTo(1, NaN): delta must be 0 or more"},
		{"HasLength of int", func() { HasLength[int](1) }, "doppel: HasLength[int]: int has no length"},
		{"DerivedFrom another context", func() { DerivedFrom(t.Context()) },
			"doppel: DerivedFrom: the context doesn't come from match.Context: create it with match.Context(t)"},
		{"DerivedFrom nil", func() { var none context.Context; DerivedFrom(none) },
			"doppel: DerivedFrom: the context doesn't come from"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), tt.want) {
					t.Errorf("recover() = %v, want %q", r, tt.want)
				}
			}()
			tt.fn()
		})
	}
}
