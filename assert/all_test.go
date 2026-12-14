package assert

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
)

// lineAfter returns the line after the one calling it, to locate failures.
func lineAfter() int {
	_, _, line, _ := runtime.Caller(1)
	return line + 1
}

func TestAllCollectsFailures(t *testing.T) {
	var first, second int
	reached := false
	f := run(func(t testing.TB) {
		All(t, func(t testing.TB) {
			first = lineAfter()
			Equal(t, 1, 2)
			True(t, true) // passes: not reported
			second = lineAfter()
			True(t, false)
			reached = true
		})
	})
	want := fmt.Sprintf("assert.All: 2 assertions failed\n"+
		"all_test.go:%d: assert.Equal: actual 1, expected 2\n"+
		"all_test.go:%d: assert.True: actual false", first, second)
	if f.msg != want {
		t.Errorf("failure:\n%s\nwant:\n%s", f.msg, want)
	}
	if !reached {
		t.Error("the block stopped at a failure")
	}
}

func TestAllPasses(t *testing.T) {
	f := run(func(t testing.TB) {
		All(t, func(t testing.TB) {
			Equal(t, 1, 1)
			NotEmpty(t, "x")
		})
	})
	if f.failed {
		t.Errorf("failed: %s", f.msg)
	}
}

// Multi-line failures are indented under their location.
func TestAllIndentsDiffs(t *testing.T) {
	var line int
	f := run(func(t testing.TB) {
		All(t, func(t testing.TB) {
			line = lineAfter()
			Equal(t, server{Name: "a", Ports: []int{1}}, server{Name: "b", Ports: []int{2}})
		})
	})
	want := fmt.Sprintf("assert.All: 1 assertion failed\n"+
		"all_test.go:%d: assert.Equal: values differ at 2 paths\n"+
		"    .Name: actual \"a\", expected \"b\"\n"+
		"    .Ports[0]: actual 1, expected 2", line)
	if f.msg != want {
		t.Errorf("failure:\n%s\nwant:\n%s", f.msg, want)
	}
}

// checkPort is a test helper: its failures belong to its caller.
func checkPort(t testing.TB, port int) {
	t.Helper()
	Equal(t, port, 8080)
}

func TestAllLocatesHelpersCallers(t *testing.T) {
	var line int
	f := run(func(t testing.TB) {
		All(t, func(t testing.TB) {
			line = lineAfter()
			checkPort(t, 9090)
		})
	})
	if want := fmt.Sprintf("all_test.go:%d: assert.Equal", line); !strings.Contains(f.msg, want) {
		t.Errorf("failure:\n%s\nwant it located at %s", f.msg, want)
	}
}

// Inside the block, t.Errorf records and goes on, as on testing.T; t.Fatal
// and FailNow record and stop the block, and All reports.
func TestAllTestingMethods(t *testing.T) {
	for _, tc := range []struct {
		name string
		stop func(t testing.TB)
		want string
	}{
		{"Fatal", func(t testing.TB) { t.Fatal("fatal", 1) }, ": fatal 1"},
		{"Fatalf", func(t testing.TB) { t.Fatalf("fatal %d", 1) }, ": fatal 1"},
		{"FailNow", func(t testing.TB) { t.FailNow() }, ": failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reached, stopped := false, true
			f := run(func(t testing.TB) {
				All(t, func(t testing.TB) {
					t.Errorf("error %d", 2)
					reached = true
					tc.stop(t)
					stopped = false
				})
			})
			if !strings.HasPrefix(f.msg, "assert.All: 2 assertions failed\n") ||
				!strings.Contains(f.msg, ": error 2\n") ||
				!strings.HasSuffix(f.msg, tc.want) {
				t.Errorf("failure:\n%s\nwant the error and %q", f.msg, tc.want)
			}
			if !reached || !stopped {
				t.Errorf("went on after Errorf = %v, stopped = %v; want true, true", reached, stopped)
			}
		})
	}
}

// fatalIfErr is a helper like many: it can't go on after a failure.
func fatalIfErr(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Assertions go on inside the block; a helper's Fatal doesn't.
func TestAllStopsAtHelpersFatal(t *testing.T) {
	var line int
	reached := false
	f := run(func(t testing.TB) {
		All(t, func(t testing.TB) {
			Equal(t, 1, 2)
			line = lineAfter()
			fatalIfErr(t, errors.New("broken"))
			reached = true
		})
	})
	want := fmt.Sprintf("all_test.go:%d: broken", line)
	if !strings.HasPrefix(f.msg, "assert.All: 2 assertions failed\n") || !strings.HasSuffix(f.msg, want) {
		t.Errorf("failure:\n%s\nwant the Equal, then %q", f.msg, want)
	}
	if reached {
		t.Error("the block went on after the helper's Fatal")
	}
}

// A panic in the block is reported after the failures found before it.
func TestAllPanic(t *testing.T) {
	var recovered any
	f := run(func(t testing.TB) {
		defer func() { recovered = recover() }()
		All(t, func(t testing.TB) {
			Equal(t, 1, 2)
			panic("boom")
		})
	})
	if recovered == nil || recovered != "boom" {
		t.Errorf("recovered %v, want the block's panic", recovered)
	}
	if len(f.errors) != 2 || !strings.Contains(f.errors[0], "assert.All: all_test.go:") ||
		!strings.Contains(f.errors[0], "assert.Equal: actual 1, expected 2") {
		t.Errorf("errors = %q, want the failure before the panic", f.errors)
	}
	// The block runs on a goroutine of its own: its stack locates the panic.
	if len(f.errors) == 2 && (!strings.HasPrefix(f.errors[1], "assert.All: the block panicked: boom\n") ||
		!strings.Contains(f.errors[1], "all_test.go:")) {
		t.Errorf("errors[1] = %q, want the panic with the block's stack", f.errors[1])
	}
}

// FailNow from a goroutine the block started stops that goroutine only, as
// testing.T's does, instead of crashing the test binary.
func TestAllFailNowOnAnotherGoroutine(t *testing.T) {
	reached, stopped := false, true
	f := run(func(t testing.TB) {
		All(t, func(t testing.TB) {
			done := make(chan struct{})
			failNow := t.FailNow // what this test checks, which vet reports when called directly
			go func() {
				defer close(done)
				failNow()
				stopped = false
			}()
			<-done
			reached = true
		})
	})
	if !strings.HasPrefix(f.msg, "assert.All: 1 assertion failed\n") || !strings.HasSuffix(f.msg, ": failed") {
		t.Errorf("failure:\n%s\nwant the FailNow", f.msg)
	}
	if !reached || !stopped {
		t.Errorf("block went on = %v, goroutine stopped = %v; want true, true", reached, stopped)
	}
}

// Panics doesn't take FailNow for a panic: the block stops, with the failure.
func TestAllFailNowInsidePanics(t *testing.T) {
	reached := false
	f := run(func(t testing.TB) {
		All(t, func(t testing.TB) {
			Panics(t, func() { t.FailNow() })
			reached = true
		})
	})
	if !strings.HasPrefix(f.msg, "assert.All: 1 assertion failed\n") || !strings.HasSuffix(f.msg, ": failed") {
		t.Errorf("failure:\n%s\nwant only the FailNow", f.msg)
	}
	if reached {
		t.Error("the block went on after FailNow")
	}
}

// Skip in the block skips the test.
func TestAllSkip(t *testing.T) {
	var sub *testing.T
	reached := false
	t.Run("skip", func(t *testing.T) {
		sub = t
		All(t, func(t testing.TB) {
			t.Skip("not today")
			reached = true
		})
	})
	if !sub.Skipped() || sub.Failed() || reached {
		t.Errorf("skipped = %v, failed = %v, went on = %v; want true, false, false",
			sub.Skipped(), sub.Failed(), reached)
	}
}

// A failure in a cleanup the block registered runs after All has reported:
// it goes to the test.
func TestAllCleanupFailure(t *testing.T) {
	var line int
	f := run(func(t testing.TB) {
		All(t, func(t testing.TB) {
			t.Cleanup(func() {
				line = lineAfter()
				Equal(t, 1, 2)
			})
		})
	})
	if f.failed {
		t.Fatalf("failed before the cleanup: %s", f.msg)
	}
	f.cleanup()
	want := fmt.Sprintf("assert.All: all_test.go:%d: assert.Equal: actual 1, expected 2", line)
	if len(f.errors) != 1 || f.errors[0] != want {
		t.Errorf("errors = %q, want %q", f.errors, want)
	}
}

// So does a failure from a goroutine the block started and left running,
// without a race with All.
func TestAllFailureAfterAll(t *testing.T) {
	failed := make(chan struct{})
	release := make(chan struct{})
	f := run(func(t testing.TB) {
		All(t, func(t testing.TB) {
			go func() {
				<-release
				t.Error("late")
				close(failed)
			}()
		})
		close(release)
		<-failed
	})
	if len(f.errors) != 1 || !strings.HasSuffix(f.errors[0], ": late") {
		t.Errorf("errors = %q, want the late failure", f.errors)
	}
}

func TestAllNested(t *testing.T) {
	f := run(func(t testing.TB) {
		All(t, func(t testing.TB) {
			All(t, func(t testing.TB) {
				False(t, true)
				False(t, true)
			})
			True(t, false)
		})
	})
	if !strings.HasPrefix(f.msg, "assert.All: 2 assertions failed\nall_test.go:") ||
		!strings.Contains(f.msg, ": assert.All: 2 assertions failed\n    all_test.go:") {
		t.Errorf("failure:\n%s\nwant the inner All's failures nested in the outer one", f.msg)
	}
}

// The real thing: All on a *testing.T reports through Fatal.
func TestAllOnTestingT(t *testing.T) {
	All(t, func(t testing.TB) {
		Equal(t, 1, 1)
	})
}
