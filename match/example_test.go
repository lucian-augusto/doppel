package match_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lucian-augusto/doppel/assert"
	"github.com/lucian-augusto/doppel/match"
)

// A matcher decides whether a value is acceptable, and describes what it
// expects for failure messages. Stubs and verifications take one per
// argument, as do assert.That and assert.PanicsWith.
func Example() {
	m := match.HasPrefix("o-")
	fmt.Println(m.Matches("o-17"), m.Matches("x-17"))
	fmt.Println(m)
	// Output:
	// true false
	// HasPrefix("o-")
}

func ExampleEq() {
	type order struct {
		ID    string
		Items []string
	}
	m := match.Eq(order{ID: "o-1", Items: []string{"book"}})
	fmt.Println(m.Matches(order{ID: "o-1", Items: []string{"book"}})) // deeply equal
	fmt.Println(m.Matches(order{ID: "o-1"}))
	// Output:
	// true
	// false
}

func ExampleSame() {
	type order struct{ ID string }
	a, b := &order{ID: "o-1"}, &order{ID: "o-1"}
	fmt.Println(match.Eq(a).Matches(b))   // equal values
	fmt.Println(match.Same(a).Matches(b)) // not the same pointer
	fmt.Println(match.Same(a).Matches(a))
	// Output:
	// true
	// false
	// true
}

func ExampleCloseTo() {
	a, b := 0.1, 0.2
	m := match.CloseTo(0.3, 1e-9)
	fmt.Println(a+b == 0.3, m.Matches(a+b))
	// Output:
	// false true
}

func ExampleAnd() {
	m := match.And(match.GreaterThan(0), match.LessThanOrEqual(100))
	fmt.Println(m.Matches(42), m.Matches(0))
	fmt.Println(m)
	// Output:
	// true false
	// And(GreaterThan(0), LessThanOrEqual(100))
}

func ExampleNot() {
	m := match.Not(match.ContainsSubstring("secret"))
	fmt.Println(m.Matches("hello"), m.Matches("my secret"))
	// Output:
	// true false
}

func ExampleThat() {
	even := match.That("even", func(n int) bool { return n%2 == 0 })
	fmt.Println(even.Matches(4), even.Matches(5))
	fmt.Println(even)
	// Output:
	// true false
	// That("even")
}

func ExampleHasLength() {
	m := match.HasLength[[]string](2)
	fmt.Println(m.Matches([]string{"a", "b"}), m.Matches(nil))
	// Output:
	// true false
}

// upper matches strings written in capitals. Any type with these two
// methods is a Matcher.
type upper struct{}

func (upper) Matches(s string) bool { return s == strings.ToUpper(s) }
func (upper) String() string        { return "in capitals" }

func ExampleMatcher() {
	var m match.Matcher[string] = upper{}
	fmt.Println(m.Matches("OK"), m.Matches("ok"))
	fmt.Println(match.Not(m))
	// Output:
	// true false
	// Not(in capitals)
}

// DerivedFrom checks that code passes on the context it was given, rather
// than starting from context.Background(). With a mock, it goes in a stub or
// a verification: repo.Verify().GetMatching(match.DerivedFrom(ctx), ...).
// Unlike the others in this package, this example is test code, compiled but
// not run, since match.Context needs a test's t.
func ExampleDerivedFrom() {
	TestLoadPassesTheContext := func(t *testing.T) {
		var received context.Context // what a dependency of load would get
		load := func(ctx context.Context) {
			ctx, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			received = ctx
		}

		ctx := match.Context(t)
		load(ctx)
		assert.That(t, received, match.DerivedFrom(ctx))
	}
	_ = TestLoadPassesTheContext
}
