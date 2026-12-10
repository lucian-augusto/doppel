package mock

import (
	"fmt"
	"reflect"
	"sync"
)

// ArgCaptor is a Matcher that accepts any value and records the arguments
// of the calls that were answered by its stub.
//
//	saved := mock.Captor[Order]()
//	repo.When().SaveMatching(saved).Return(nil)
//	// ... exercise the code ...
//	saved.Last().Status // the order passed to the last Save call
//
// Captured values are copies of slices and maps, as the call received them:
// see "Recorded arguments" in the package documentation.
type ArgCaptor[T any] struct {
	mu   sync.Mutex
	vals []T
}

// Captor returns a new ArgCaptor for arguments of type T.
func Captor[T any]() *ArgCaptor[T] { return &ArgCaptor[T]{} }

// Matches always returns true: a captor never filters calls.
func (c *ArgCaptor[T]) Matches(T) bool { return true }

func (c *ArgCaptor[T]) String() string {
	return fmt.Sprintf("Captor[%s]", reflect.TypeFor[T]())
}

func (c *ArgCaptor[T]) record(v T) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.vals = append(c.vals, v)
}

// All returns every captured value, in call order.
func (c *ArgCaptor[T]) All() []T {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]T(nil), c.vals...)
}

// Last returns the most recently captured value, or the zero value of T if
// nothing was captured.
func (c *ArgCaptor[T]) Last() T {
	c.mu.Lock()
	defer c.mu.Unlock()
	var zero T
	if len(c.vals) == 0 {
		return zero
	}
	return c.vals[len(c.vals)-1]
}

// Len returns how many values were captured.
func (c *ArgCaptor[T]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.vals)
}
