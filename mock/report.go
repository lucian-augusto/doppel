package mock

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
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

// formatValue describes an argument for failure messages. It never follows
// a top-level pointer: the value behind it may be in use by another
// goroutine (a context being cancelled, say), and reading it would race.
func formatValue(v any) string {
	switch x := v.(type) {
	case nil:
		return "nil"
	case context.Context:
		return "context.Context"
	case error:
		return fmt.Sprintf("error(%q)", x.Error())
	case string:
		return strconv.Quote(x)
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return fmt.Sprintf("(%T)(nil)", v)
		}
		return fmt.Sprintf("(%T)(%p)", v, v)
	}
	return fmt.Sprintf("%#v", v)
}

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
