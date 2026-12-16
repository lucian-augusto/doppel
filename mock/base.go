package mock

import (
	"slices"
	"sync"
	"testing"
)

// Option configures a mock, or Inject, Setup and Construct. Create one with
// Lenient, RecordAsPassed or Use:
//
//   - Lenient and RecordAsPassed configure mocks. Passed to Inject, Setup or
//     Construct, they apply to every mock those create, not to Use values.
//   - Use only applies to Inject, Setup and Construct: a mock's constructor
//     given one fails the test.
//
// The zero Option does nothing.
type Option struct {
	apply func(*config)
	use   bool // made by Use: for injection, not for a mock
}

type config struct {
	lenient        bool
	recordAsPassed bool
	uses           []any // values supplied with Use, for injection
}

// Lenient makes a mock behave like a Mockito mock: unexpected calls return
// zero values instead of failing, and stubs are optional unless Times or
// Once is set explicitly.
func Lenient() Option { return Option{apply: func(c *config) { c.lenient = true }} }

// RecordAsPassed makes a mock record its calls' arguments as passed, without
// copying their slices and maps. Calls, captors, Verify and failure messages
// then show an argument's current contents: if the code under test changes
// a slice after passing it, they show the change, as in Mockito.
//
// Use it only for a mock that receives large slices or maps in many calls,
// where copying them costs noticeable time or memory. See "Recorded
// arguments" in the package documentation.
func RecordAsPassed() Option { return Option{apply: func(c *config) { c.recordAsPassed = true }} }

// GeneratedCodeV1 marks the version of the engine for generated code that
// this package provides. Generated files refer to it, so that files
// generated for another version fail to compile with a clear message.
//
// For generated code: tests don't use it directly.
const GeneratedCodeV1 = true

// Base holds the state shared by all methods of one mock instance. Generated
// constructors create it with NewBase and pass it to NewMethod.
//
// For generated code: tests don't use it directly.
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
//
// For generated code: tests don't use it directly.
func NewBase(t testing.TB, name string, opts ...Option) *Base {
	t.Helper()
	b := &Base{t: t, name: name}
	for _, o := range opts {
		if o.use {
			t.Fatalf("doppel: %s: mock.Use only applies to mock.Inject, mock.Setup and mock.Construct, "+
				"not to a mock; pass the value to them", name)
		}
		if o.apply != nil {
			o.apply(&b.cfg)
		}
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
