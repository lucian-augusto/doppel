package mock

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/lucian-augusto/doppel/internal/value"
)

// callerSite returns "file.go:line" for the caller skip frames above the
// function calling callerSite.
func callerSite(skip int) string {
	_, file, line, ok := runtime.Caller(skip + 1)
	if !ok {
		return "unknown location"
	}
	return fmt.Sprintf("%s:%d", filepath.Base(file), line)
}

// formatValue describes an argument for failure messages.
func formatValue(v any) string { return value.Format(v) }

func describeCall(name string, vals []any) string {
	parts := make([]string, len(vals))
	for i, v := range vals {
		parts[i] = formatValue(v)
	}
	return name + "(" + strings.Join(parts, ", ") + ")"
}

func describeStub(name string, ms []ArgMatcher) string {
	parts := make([]string, len(ms))
	for i, m := range ms {
		parts[i] = m.String()
	}
	return name + "(" + strings.Join(parts, ", ") + ")"
}

func describeTimes(least, most int) string {
	switch {
	case least == most:
		return "exactly " + pluralCalls(least)
	case most == unlimited:
		return "at least " + pluralCalls(least)
	case least == 0:
		return "at most " + pluralCalls(most)
	default:
		return fmt.Sprintf("between %d and %d calls", least, most)
	}
}

func pluralCalls(n int) string {
	if n == 1 {
		return "1 call"
	}
	return fmt.Sprintf("%d calls", n)
}
