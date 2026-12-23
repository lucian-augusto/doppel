package assert_test

import (
	"io/fs"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lucian-augusto/doppel/assert"
	"github.com/lucian-augusto/doppel/match"
)

// The examples in this package need a test's t, so they are compiled but not
// run. In a test, use the test function's t.

// The actual value comes first, then the expected one. A failure stops the
// test, as require does in testify.
func ExampleEqual() {
	var t *testing.T // your test's t

	assert.Equal(t, strings.ToUpper("o-1"), "O-1")
	assert.Equal(t, strings.Fields("a b"), []string{"a", "b"}) // deep equality
}

// That checks a value with any matcher of package match.
func ExampleThat() {
	var t *testing.T // your test's t

	assert.That(t, "order-17", match.HasPrefix("order-"))
	assert.That(t, 42, match.Between(1, 100))
}

// All reports every failure in the block, not only the first, like JUnit's
// assertAll.
func ExampleAll() {
	var t *testing.T // your test's t
	name, age := "Ann", 41

	assert.All(t, func(t testing.TB) {
		assert.Equal(t, name, "Ann")
		assert.That(t, age, match.Between(18, 65))
	})
}

func ExampleErrorIs() {
	var t *testing.T // your test's t

	_, err := os.Open("no-such-file")
	assert.ErrorIs(t, err, fs.ErrNotExist)
}

// ErrorAs returns the error it found, to check further.
func ExampleErrorAs() {
	var t *testing.T // your test's t

	_, err := strconv.Atoi("seven")
	numErr := assert.ErrorAs[*strconv.NumError](t, err)
	assert.Equal(t, numErr.Func, "Atoi")
}

// Eventually waits for background work. Inside clock.Test, the wait takes no
// real time.
func ExampleEventually() {
	var t *testing.T // your test's t
	var done atomic.Bool

	go func() {
		time.Sleep(10 * time.Millisecond)
		done.Store(true)
	}()
	assert.Eventually(t, done.Load, time.Second)
}

// Panics returns the panic's value, to check further.
func ExamplePanics() {
	var t *testing.T // your test's t

	v := assert.Panics(t, func() { panic("boom") })
	assert.Equal(t, v, any("boom"))
}
