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

// The examples in this package are test code: each one's body is a test
// function, which needs a test's t. They are compiled but not run, and Run on
// pkg.go.dev prints nothing.

// The actual value comes first, then the expected one. A failure stops the
// test, as require does in testify.
func ExampleEqual() {
	TestOrderID := func(t *testing.T) {
		assert.Equal(t, strings.ToUpper("o-1"), "O-1")
		assert.Equal(t, strings.Fields("a b"), []string{"a", "b"}) // deep equality
	}
	_ = TestOrderID
}

// That checks a value with any matcher of package match.
func ExampleThat() {
	TestOrderNumber := func(t *testing.T) {
		assert.That(t, "order-17", match.HasPrefix("order-"))
		assert.That(t, 42, match.Between(1, 100))
	}
	_ = TestOrderNumber
}

// All reports every failure in the block, not only the first, like JUnit's
// assertAll.
func ExampleAll() {
	TestUser := func(t *testing.T) {
		name, age := "Ann", 41

		assert.All(t, func(t testing.TB) {
			assert.Equal(t, name, "Ann")
			assert.That(t, age, match.Between(18, 65))
		})
	}
	_ = TestUser
}

func ExampleErrorIs() {
	TestMissingFile := func(t *testing.T) {
		_, err := os.Open("no-such-file")
		assert.ErrorIs(t, err, fs.ErrNotExist)
	}
	_ = TestMissingFile
}

// ErrorAs returns the error it found, to check further.
func ExampleErrorAs() {
	TestParse := func(t *testing.T) {
		_, err := strconv.Atoi("seven")
		numErr := assert.ErrorAs[*strconv.NumError](t, err)
		assert.Equal(t, numErr.Func, "Atoi")
	}
	_ = TestParse
}

// Eventually waits for background work. Inside clock.Test, the wait takes no
// real time.
func ExampleEventually() {
	TestWorker := func(t *testing.T) {
		var done atomic.Bool

		go func() {
			time.Sleep(10 * time.Millisecond)
			done.Store(true)
		}()
		assert.Eventually(t, done.Load, time.Second)
	}
	_ = TestWorker
}

// Panics returns the panic's value, to check further.
func ExamplePanics() {
	TestPanic := func(t *testing.T) {
		v := assert.Panics(t, func() { panic("boom") })
		assert.Equal(t, v, any("boom"))
	}
	_ = TestPanic
}
