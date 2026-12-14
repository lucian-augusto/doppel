package mock

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// Verification is a check on the calls a mock received, created by a
// generated mock's Verify() methods.
type Verification struct {
	t      testing.TB
	desc   string
	site   string
	seqs   []uint64
	actual []received // every call the method had received, for failure messages

	mu   sync.Mutex
	done bool
}

// received is a call kept for a failure message, formatted only if needed.
type received struct {
	name string
	vals []any
	site string
}

// Times fails the test unless exactly n matching calls were received.
func (v *Verification) Times(n int) {
	v.t.Helper()
	v.check(n, n)
}

// Once is Times(1).
func (v *Verification) Once() {
	v.t.Helper()
	v.check(1, 1)
}

// Never fails the test if any matching call was received.
func (v *Verification) Never() {
	v.t.Helper()
	v.check(0, 0)
}

// AtLeast fails the test unless n or more matching calls were received.
func (v *Verification) AtLeast(n int) {
	v.t.Helper()
	v.check(n, unlimited)
}

// AtMost fails the test if more than n matching calls were received.
func (v *Verification) AtMost(n int) {
	v.t.Helper()
	v.check(0, n)
}

func (v *Verification) markDone() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	was := v.done
	v.done = true
	return was
}

func (v *Verification) check(least, most int) {
	v.t.Helper()
	v.markDone()
	if n := len(v.seqs); n < least || n > most {
		v.t.Errorf("doppel: verification failed for %s\n    verified at %s\n    actual %s, expected %s%s",
			v.desc, v.site, pluralCalls(n), describeTimes(least, most), v.describeActual())
	}
}

func (v *Verification) finishDefault() {
	v.t.Helper()
	if v.markDone() {
		return
	}
	if len(v.seqs) == 0 {
		v.t.Errorf(
			"doppel: verification failed for %s\n"+
				"    verified at %s (no Times/Once/Never: defaults to at least once)\n"+
				"    actual 0 calls, expected at least 1 call%s",
			v.desc,
			v.site,
			v.describeActual(),
		)
	}
}

func (v *Verification) describeActual() string {
	if len(v.actual) == 0 {
		return "\n    the method received no calls"
	}
	lines := make([]string, len(v.actual))
	for i, r := range v.actual {
		lines[i] = describeCall(r.name, r.vals) + " from " + r.site
	}
	return "\n    calls received:\n        " + strings.Join(lines, "\n        ")
}

// InOrder fails the test unless the verified calls happened in the given
// order (other calls may happen in between). Each verification counts as
// finished.
func InOrder(t testing.TB, vs ...*Verification) {
	t.Helper()
	for _, v := range vs {
		v.markDone()
	}
	var last uint64
	for i, v := range vs {
		// The earliest call after the previous step. Calls are stored in
		// order, but take the minimum rather than rely on that.
		next, found := uint64(0), false
		for _, s := range v.seqs {
			if s > last && (!found || s < next) {
				next, found = s, true
			}
		}
		if !found {
			var expected strings.Builder
			for j, w := range vs {
				fmt.Fprintf(&expected, "\n        %d. %s", j+1, w.desc)
			}
			reason := "was never called"
			if len(v.seqs) > 0 {
				reason = fmt.Sprintf("was not called after step %d", i)
			}
			t.Errorf("doppel: calls out of order\n    expected order:%s\n    step %d (%s) %s",
				expected.String(), i+1, v.desc, reason)
			return
		}
		last = next
	}
}
