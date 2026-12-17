package mock

import (
	"testing"

	"github.com/lucian-augusto/doppel/match"
)

// Matcher is match.Matcher: generated mocks take the matchers of package
// match as they are.
var _ Matcher[string] = match.Equal("a")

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
