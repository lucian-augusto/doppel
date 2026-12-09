// Package mock is the generic core of doppel's test doubles.
//
// Generated mocks are thin, fully typed wrappers around Method; all
// matching, counting, capturing, verification and failure reporting lives
// here. Mocks are strict by default: an unexpected call, or a stub that was
// never called, fails the test. Expectations are checked automatically when
// the test finishes, so there is no Finish or AssertExpectations to call.
package mock

import (
	"slices"
	"sync"
	"testing"
)

// Option configures a mock, or Inject, Setup and Construct. Create one with
// Lenient or Use.
type Option struct {
	apply func(*config)
}

type config struct {
	lenient bool
	uses    []any // values supplied with Use, for injection
}

// Lenient makes a mock behave like a Mockito mock: unexpected calls return
// zero values instead of failing, and stubs are optional unless Times or
// Once is set explicitly.
func Lenient() Option { return Option{func(c *config) { c.lenient = true }} }

// Base holds the state shared by all methods of one mock instance. Generated
// constructors create it with NewBase and pass it to NewMethod.
type Base struct {
	t    testing.TB
	name string
	cfg  config

	mu      sync.Mutex
	methods []checker
	verifs  []*Verification
}

type checker interface {
	unmet() []string
}

// NewBase creates the shared state for a mock named name (e.g.
// "MockOrderRepo") and registers its expectation checks with t.Cleanup.
func NewBase(t testing.TB, name string, opts ...Option) *Base {
	t.Helper()
	b := &Base{t: t, name: name}
	for _, o := range opts {
		o.apply(&b.cfg)
	}
	t.Cleanup(b.finish)
	return b
}

func (b *Base) addMethod(c checker) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.methods = append(b.methods, c)
}

func (b *Base) addVerification(v *Verification) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.verifs = append(b.verifs, v)
}

func (b *Base) finish() {
	b.t.Helper()
	b.mu.Lock()
	methods := slices.Clone(b.methods)
	verifs := slices.Clone(b.verifs)
	b.mu.Unlock()

	for _, m := range methods {
		for _, msg := range m.unmet() {
			b.t.Errorf("%s", msg)
		}
	}
	for _, v := range verifs {
		v.finishDefault()
	}
}
