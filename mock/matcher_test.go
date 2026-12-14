package mock

import (
	"errors"
	"testing"

	"github.com/lucian-augusto/doppel/match"
)

// The deprecated matchers are the ones in package match.
func TestDeprecatedMatchers(t *testing.T) {
	tests := []struct{ old, moved Matcher[string] }{
		{Eq("a"), match.Eq("a")},
		{Any[string](), match.Any[string]()},
		{That("x", func(string) bool { return true }), match.That("x", func(string) bool { return true })},
		{Not(Eq("a")), match.Not(match.Eq("a"))},
		{HasPrefix("a"), match.HasPrefix("a")},
		{HasSuffix("a"), match.HasSuffix("a")},
		{ContainsSubstring("a"), match.ContainsSubstring("a")},
		{MatchesRegexp("a"), match.MatchesRegexp("a")},
		{GreaterThan("a"), match.GreaterThan("a")},
		{GreaterThanOrEqual("a"), match.GreaterThanOrEqual("a")},
		{LessThan("a"), match.LessThan("a")},
		{LessThanOrEqual("a"), match.LessThanOrEqual("a")},
		{Between("a", "b"), match.Between("a", "b")},
		{HasLength[string](1), match.HasLength[string](1)},
		{And(Eq("a"), Eq("b")), match.And(match.Eq("a"), match.Eq("b"))},
		{Or(Eq("a"), Eq("b")), match.Or(match.Eq("a"), match.Eq("b"))},
	}
	for _, tt := range tests {
		if tt.old.String() != tt.moved.String() {
			t.Errorf("%s is described as %s in package match", tt.old, tt.moved)
		}
		for _, v := range []string{"", "a", "b", "ab"} {
			if tt.old.Matches(v) != tt.moved.Matches(v) {
				t.Errorf("%s and match.%s disagree on %q", tt.old, tt.moved, v)
			}
		}
	}
	errTest := errors.New("test")
	if !Contains("a").Matches([]string{"a"}) || !ErrorIs(errTest).Matches(errTest) {
		t.Error("Contains or ErrorIs does not match like package match")
	}
}

// The new matchers work in stubs and show in failure messages like the
// built-in ones.
func TestMatchersInStubs(t *testing.T) {
	ft := &fakeT{}
	g := newGreeter(ft)
	g.on(match.HasPrefix("b"), match.Between(1, 3)).Return(ret("hi", nil))

	if got, _ := g.Greet("bob", 2); got != "hi" {
		t.Errorf("Greet(bob, 2) = %q, want hi", got)
	}
	_, _ = g.Greet("bob", 4)
	ft.finish()
	wantError(t, ft, `unexpected call to MockGreeter.Greet("bob", 4)`, `Greet(HasPrefix("b"), Between(1, 3))`)
}
