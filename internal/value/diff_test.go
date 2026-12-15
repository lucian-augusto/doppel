package value

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"
)

type server struct {
	Name  string
	Ports []int
	Meta  map[string]string
	at    time.Time
	Next  *server
}

// version compares through its pointer, ignoring Minor.
type version struct{ Major, Minor int }

func (v *version) Equal(o *version) bool { return v.Major == o.Major }

func TestDiff(t *testing.T) {
	utc := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name             string
		actual, expected any
		want             []string
	}{
		{"equal", 1, 1, nil},
		{"ints", 9091, 9090, []string{": actual 9091, expected 9090"}},
		{"types", 1, int64(1), []string{": actual 1 (int), expected 1 (int64)"}},
		{"nil", nil, 1, []string{": actual nil, expected 1 (int)"}},
		{
			"struct fields in order",
			server{Name: "biling", Ports: []int{8080, 9091}},
			server{Name: "billing", Ports: []int{8080, 9090}},
			[]string{`.Name: actual "biling", expected "billing"`, ".Ports[1]: actual 9091, expected 9090"},
		},
		{
			"lengths",
			[]int{1, 2, 3},
			[]int{1, 5},
			[]string{": actual length 3, expected length 2", "[1]: actual 2, expected 5"},
		},
		{
			"maps sorted",
			map[string]int{"b": 1, "a": 1, "c": 3},
			map[string]int{"a": 2, "c": 3, "d": 4},
			[]string{
				`["a"]: actual 1, expected 2`,
				`["b"]: actual 1, expected no entry`,
				`["d"]: actual no entry, expected 4`,
			},
		},
		{
			"Equal method decides, also unexported",
			server{at: utc},
			server{at: utc.Add(time.Second)},
			[]string{
				".at: actual time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC), " +
					"expected time.Date(2026, time.December, 14, 12, 0, 1, 0, time.UTC)",
			},
		},
		{
			"NaN keys never match",
			map[float64]int{math.NaN(): 1},
			map[float64]int{math.NaN(): 2},
			[]string{"[NaN]: actual 1, expected no entry", "[NaN]: actual no entry, expected 2"},
		},
		{"same instant", server{at: utc}, server{at: utc.In(time.FixedZone("BRT", -3*60*60))}, nil},
		{"through pointers", &server{Next: &server{Name: "a"}}, &server{Next: &server{Name: "b"}},
			[]string{`.Next.Name: actual "a", expected "b"`}},
		{
			"nil pointer",
			&server{},
			&server{Next: &server{Name: "n"}},
			[]string{`.Next: actual (*value.server)(nil), expected &value.server{Name:"n"`},
		},
		{
			"pointer with an Equal method",
			struct{ P *version }{&version{1, 0}},
			struct{ P *version }{&version{2, 0}},
			[]string{".P: actual &value.version{Major:1, Minor:0}, expected &value.version{Major:2, Minor:0}"},
		},
		{"interfaces of different types", []any{1}, []any{"1"}, []string{`[0]: actual 1 (int), expected "1" (string)`}},
		{
			"multi-line strings",
			"line one\nline two\nline three",
			"line one\nline 2\nline three",
			[]string{`line 2: actual "line two", expected "line 2"`},
		},
		{
			"line of a nested string",
			struct{ Body string }{"a\nb"},
			struct{ Body string }{"a\nc"},
			[]string{`.Body line 2: actual "b", expected "c"`},
		},
		{"missing line", "a\nb", "a\nb\nc", []string{`line 3: actual no line, expected "c"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			diffs, more := Diff(tt.actual, tt.expected, 10)
			if more != 0 || len(diffs) != len(tt.want) {
				t.Fatalf("Diff = %v (and %d more), want %q", diffs, more, tt.want)
			}
			for i, d := range diffs {
				if got := fmt.Sprintf(
					"%s: actual %s, expected %s",
					d.Path,
					d.Actual,
					d.Expected,
				); !strings.HasPrefix(
					got,
					tt.want[i],
				) {
					t.Errorf("difference %d = %s, want %s", i, got, tt.want[i])
				}
			}
		})
	}
}

func TestDiffLimitAndCycles(t *testing.T) {
	a, b := make([]int, 25), make([]int, 25)
	for i := range b {
		b[i] = 1
	}
	if diffs, more := Diff(a, b, 10); len(diffs) != 10 || more != 15 {
		t.Errorf("Diff = %d differences and %d more, want 10 and 15", len(diffs), more)
	}

	r1 := &server{Name: "a"}
	r1.Next = r1
	r2 := &server{Name: "b"}
	r2.Next = r2
	if diffs, _ := Diff(r1, r2, 10); len(diffs) != 1 || diffs[0].Path != ".Name" {
		t.Errorf("Diff of cycles = %v, want .Name only", diffs)
	}

}

// note is compared with its Equal method, so a diff shows it whole.
type note struct{ Text string }

func (n note) Equal(o note) bool { return n.Text == o.Text }

// Long values are cut around their first difference, so the two sides never
// look the same.
func TestDiffLongValues(t *testing.T) {
	x40 := strings.Repeat("x", 40)
	x200 := strings.Repeat("x", 200)
	long := strings.Repeat("x", 500)
	json := (`{"items":[` + strings.Repeat(`"item",`, 100) + `"last"]}`)[:600]
	jsonB := json[:450] + "Z" + json[451:]
	nested := struct{ Body string }{"head\n" + json}
	nestedB := struct{ Body string }{"head\n" + jsonB}
	short := struct{ Body string }{strings.Repeat("y", 300)}
	shortB := struct{ Body string }{"z" + strings.Repeat("y", 299)}

	tests := []struct {
		name                             string
		actual, expected                 any
		path, actualShown, expectedShown string
	}{
		{"one longer", long, long + "y", "character 501", `…"` + x40 + `"`, `…"` + x40 + `y"`},
		{
			"late difference",
			json, jsonB,
			"character 451",
			"…" + strconv.Quote(json[419:575]) + "…", // 40 shown characters before Z: \" counts 2
			"…" + strconv.Quote(jsonB[419:575]) + "…",
		},
		{
			"line of a nested string",
			nested, nestedB,
			".Body line 2 character 451",
			"…" + strconv.Quote(json[419:575]) + "…", // 40 shown characters before Z: \" counts 2
			"…" + strconv.Quote(jsonB[419:575]) + "…",
		},
		{"invalid UTF-8", "a\xffb", "a\xfeb", "", `"a\xffb"`, `"a\xfeb"`},
		{
			"long binary, different at an invalid byte",
			strings.Repeat("\x00", 300) + "\xff",
			strings.Repeat("\x00", 300) + "\xfe",
			"character 301",
			"…" + strconv.Quote(strings.Repeat("\x00", 10)+"\xff"), // \x00 counts 4
			"…" + strconv.Quote(strings.Repeat("\x00", 10)+"\xfe"),
		},
		{
			// The strings first differ inside a character of b, € (\xe2\x82\xac),
			// whose start a shares as invalid bytes: b still shows €.
			"a character of one string starts in the shared prefix",
			x200 + "\xe2\x82" + x40,
			x200 + "€" + x40,
			"character 203",
			"…" + strconv.Quote(strings.Repeat("x", 32)+"\xe2\x82"+x40),
			"…" + strconv.Quote(strings.Repeat("x", 32)+"€"+x40),
		},
		{
			"only its first byte shared",
			x200 + "\xe2" + x40,
			x200 + "€" + x40,
			"character 202",
			"…" + strconv.Quote(strings.Repeat("x", 36)+"\xe2"+x40),
			"…" + strconv.Quote(strings.Repeat("x", 36)+"€"+x40),
		},
		{
			// Binary shown whole would be 4 times longer than the limit.
			"short binary, long once quoted",
			strings.Repeat("\x01", 100) + "a",
			strings.Repeat("\x01", 100) + "b",
			"character 101",
			"…" + strconv.Quote(strings.Repeat("\x01", 10)+"a"),
			"…" + strconv.Quote(strings.Repeat("\x01", 10)+"b"),
		},
		{
			"multi-byte characters before the difference",
			strings.Repeat("é", 260) + "a",
			strings.Repeat("é", 260) + "b",
			"character 261",
			"…" + strconv.Quote(strings.Repeat("é", 40)+"a"),
			"…" + strconv.Quote(strings.Repeat("é", 40)+"b"),
		},
		{
			"different in the second byte of a character",
			x40 + strings.Repeat("x", 260) + "é",
			x40 + strings.Repeat("x", 260) + "ê", // same first byte
			"character 301",
			"…" + strconv.Quote(x40+"é"),
			"…" + strconv.Quote(x40+"ê"),
		},
		{
			"early difference: cut at the end",
			short, shortB,
			".Body",
			strconv.Quote(strings.Repeat("y", 200)) + "…",
			strconv.Quote("z"+strings.Repeat("y", 199)) + "…",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			diffs, _ := Diff(tt.actual, tt.expected, 10)
			if len(diffs) != 1 {
				t.Fatalf("Diff = %v, want 1 difference", diffs)
			}
			d := diffs[0]
			if d.Path != tt.path || d.Actual != tt.actualShown || d.Expected != tt.expectedShown {
				t.Errorf("Diff = %q: %s / %s\nwant %q: %s / %s",
					d.Path, d.Actual, d.Expected, tt.path, tt.actualShown, tt.expectedShown)
			}
		})
	}

	// A long value that isn't a string is cut the same way, with no position.
	a, b := note{json}, note{jsonB}
	diffs, _ := Diff(a, b, 10)
	if len(diffs) != 1 || diffs[0].Path != "" || diffs[0].Actual == diffs[0].Expected ||
		!strings.HasPrefix(diffs[0].Actual, "…") || !strings.Contains(diffs[0].Expected, "Z") {
		t.Errorf("Diff of long notes = %v, want them cut around the difference", diffs)
	}
}

// Slices sharing an array are compared in full, not taken as compared
// already because a shorter view of the same array was.
func TestSharedArrays(t *testing.T) {
	type ints struct{ Head, All []int }
	bufA, bufB := []int{1, 2, 3}, []int{9, 2, 4}
	diffs, _ := Diff(ints{bufA[:1], bufA}, ints{bufB[:1], bufB}, 10)
	var paths []string
	for _, d := range diffs {
		paths = append(paths, d.Path)
	}
	if got := strings.Join(paths, " "); got != ".Head[0] .All[0] .All[2]" {
		t.Errorf("Diff paths = %s, want .Head[0] .All[0] .All[2]", got)
	}

	type times struct{ Head, All []time.Time } // not plain: compared by equal, not reflect.DeepEqual
	t0 := time.Unix(0, 0)
	tA, tB := []time.Time{t0, t0, t0}, []time.Time{t0, t0, t0.Add(1)}
	if Equal(times{tA[:1], tA}, times{tB[:1], tB}) {
		t.Error("Equal = true for slices differing past a shared prefix")
	}
	if diffs, _ := Diff(times{tA[:1], tA}, times{tB[:1], tB}, 10); len(diffs) != 1 || diffs[0].Path != ".All[2]" {
		t.Errorf("Diff = %v, want .All[2] only", diffs)
	}

	// A slice holding itself still ends.
	selfA, selfB := make([]any, 1), make([]any, 1)
	selfA[0], selfB[0] = selfA, selfB
	if !Equal(selfA, selfB) {
		t.Error("Equal = false for two slices holding themselves")
	}
}

func TestShort(t *testing.T) {
	if got := Short([]int{1, 2}); got != "[]int{1, 2}" {
		t.Errorf("Short = %s, want []int{1, 2}", got)
	}
	if got := Short(&server{Name: "a"}); !strings.HasPrefix(got, `&value.server{Name:"a"`) {
		t.Errorf("Short = %s, want the value behind the pointer", got)
	}
	if got := []rune(Short(strings.Repeat("x", 500))); len(got) != maxShown+1 || got[len(got)-1] != '…' {
		t.Errorf("Short of a long string = %s, want it cut", string(got))
	}
}
