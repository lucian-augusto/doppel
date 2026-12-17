package mock

import (
	"github.com/lucian-augusto/doppel/match"

	"reflect"
	"sync"
	"testing"
)

// store is a hand-written mock, like greeter, of a method taking a slice
// and a map: Store(key string, data []byte, meta map[string]string) error.
type store struct {
	store *Method[storeArgs, storeRets]
}

type storeArgs struct {
	Key  string
	Data []byte
	Meta map[string]string
}

type storeRets struct{ R0 error }

func newStore(t testing.TB, opts ...Option) *store {
	b := NewBase(t, "MockStore", opts...)
	return &store{store: NewMethod[storeArgs, storeRets](b, "Store", []string{"key", "data", "meta"},
		func(a storeArgs) []any { return []any{a.Key, a.Data, a.Meta} })}
}

func (s *store) Store(key string, data []byte, meta map[string]string) error {
	s.store.T().Helper()
	return s.store.Invoke(storeArgs{key, data, meta}).R0
}

func (s *store) on(
	key Matcher[string],
	data Matcher[[]byte],
	meta Matcher[map[string]string],
) *Call[storeArgs, storeRets] {
	return s.store.Expect(ArgOf(key), ArgOf(data), ArgOf(meta))
}

func (s *store) verify(key Matcher[string], data Matcher[[]byte], meta Matcher[map[string]string]) *Verification {
	return s.store.Verify(ArgOf(key), ArgOf(data), ArgOf(meta))
}

// The caller reuses its buffer and map after the call, as Go code often
// does. Everything that reads the call afterwards sees it as it was.
func TestRecordedArgumentsKeepTheirContents(t *testing.T) {
	ft := &fakeT{}
	s := newStore(ft)
	data := Captor[[]byte]()
	s.on(match.Equal("k"), data, match.Any[map[string]string]()).Return(storeRets{})

	buf := []byte("first")
	meta := map[string]string{"v": "1"}
	_ = s.Store("k", buf, meta)
	copy(buf, "XXXXX")
	meta["v"] = "2"

	if got := string(data.Last()); got != "first" {
		t.Errorf("captor: got %q, want first", got)
	}
	call := s.store.Calls()[0]
	if string(call.Data) != "first" || call.Meta["v"] != "1" {
		t.Errorf("Calls: got %q %v, want first map[v:1]", call.Data, call.Meta)
	}
	s.verify(match.Equal("k"), match.Equal([]byte("first")), match.Equal(map[string]string{"v": "1"}))
	ft.finish()
	if errs := ft.errors(); len(errs) != 0 {
		t.Errorf("unexpected failures: %v", errs)
	}
}

func TestFailureReportShowsArgumentsAsCalled(t *testing.T) {
	ft := &fakeT{}
	s := newStore(ft)
	s.on(match.Equal("other"), match.Any[[]byte](), match.Any[map[string]string]()).Return(storeRets{})
	s.on(match.Equal("k"), match.Any[[]byte](), match.Any[map[string]string]()).Return(storeRets{})

	buf := []byte("first")
	_ = s.Store("k", buf, nil)
	copy(buf, "XXXXX")

	ft.finish()
	wantError(
		t,
		ft,
		`missing calls to MockStore.Store("other"`,
		`Store("k", []byte{0x66, 0x69, 0x72, 0x73, 0x74}, map[string]string(nil))`,
	)
}

// Stubs match and answer the arguments as passed: an answer can fill the
// caller's buffer, as an io.Reader would.
func TestAnswerReceivesArgumentsAsPassed(t *testing.T) {
	ft := &fakeT{}
	s := newStore(ft)
	s.on(match.Any[string](), match.Any[[]byte](), match.Any[map[string]string]()).Do(func(a storeArgs) storeRets {
		copy(a.Data, "filled")
		a.Meta["answered"] = "yes"
		return storeRets{}
	})

	buf := make([]byte, 6)
	meta := map[string]string{}
	_ = s.Store("k", buf, meta)
	ft.finish()

	if string(buf) != "filled" || meta["answered"] != "yes" {
		t.Errorf("caller sees %q %v, want the answer's writes", buf, meta)
	}
	if got := s.store.Calls()[0]; string(got.Data) != "\x00\x00\x00\x00\x00\x00" || len(got.Meta) != 0 {
		t.Errorf("recorded %q %v, want the arguments before the answer ran", got.Data, got.Meta)
	}
}

func TestRecordAsPassedSharesArguments(t *testing.T) {
	ft := &fakeT{}
	s := newStore(ft, RecordAsPassed())
	s.on(match.Any[string](), match.Any[[]byte](), match.Any[map[string]string]()).Return(storeRets{})

	buf := []byte("first")
	_ = s.Store("k", buf, nil)
	copy(buf, "XXXXX")
	ft.finish()

	if got := string(s.store.Calls()[0].Data); got != "XXXXX" {
		t.Errorf("Calls: got %q, want the caller's current contents", got)
	}
}

// Run with -race: the caller keeps writing to its buffer while the test
// reads the recorded call, and doppel reads only its own copy.
func TestCallerChangingArgumentsIsNoRace(t *testing.T) {
	ft := &fakeT{}
	s := newStore(ft)
	data := Captor[[]byte]()
	s.on(match.Equal("k"), data, match.Any[map[string]string]()).Return(storeRets{})

	buf := []byte("first")
	meta := map[string]string{"v": "1"}
	_ = s.Store("k", buf, meta)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				buf[i%len(buf)]++
				meta["v"] = string(rune('a' + i%26))
			}
		}
	})
	// Read the contents as tests do: through a captor, Calls, Verify with
	// Equal, and a failing Verify, whose message lists the calls received.
	for range 50 {
		_ = string(data.Last())
		_ = string(s.store.Calls()[0].Data)
		s.verify(match.Equal("k"), match.Equal([]byte("first")), match.Equal(map[string]string{"v": "1"}))
		s.verify(match.Equal("absent"), match.Any[[]byte](), match.Any[map[string]string]())
	}
	ft.finish()
	close(stop)
	wg.Wait()
	if errs := ft.errors(); len(errs) != 50 { // only the "absent" verifications
		t.Errorf("got %d failures, want 50: %v", len(errs), errs[:min(len(errs), 2)])
	}
}

func TestSnapshot(t *testing.T) {
	type inner struct{ Tags []string }
	type outer struct {
		Items  []inner
		ByName map[string][]int
		Grid   [2][]int
		Any    any
		Ptr    *inner
		Fn     func()
		hidden []int
	}
	ptr := &inner{Tags: []string{"p"}}
	orig := outer{
		Items:  []inner{{Tags: []string{"a", "b"}}},
		ByName: map[string][]int{"x": {1, 2}},
		Grid:   [2][]int{{1}, {2}},
		Any:    []string{"in", "interface"},
		Ptr:    ptr,
		hidden: []int{9},
	}
	got := snapshot(orig)
	if !reflect.DeepEqual(got, orig) {
		t.Fatalf("snapshot differs:\n got %#v\nwant %#v", got, orig)
	}

	orig.Items[0].Tags[0] = "changed"
	orig.ByName["x"][0] = 100
	orig.Grid[0][0] = 100
	orig.Any.([]string)[0] = "changed"
	if got.Items[0].Tags[0] != "a" || got.ByName["x"][0] != 1 || got.Grid[0][0] != 1 || got.Any.([]string)[0] != "in" {
		t.Errorf("snapshot shares data with the original: %#v", got)
	}
	if got.Ptr != ptr {
		t.Error("pointer not kept: pointers are shared, not copied")
	}
	orig.hidden[0] = 100
	if got.hidden[0] != 100 {
		t.Error("unexported field copied: reflection can't, and the docs say they stay shared")
	}
}

func TestSnapshotKeepsNilAndEmptyApart(t *testing.T) {
	type args struct {
		NilSlice, EmptySlice []int
		NilMap, EmptyMap     map[string]int
		NilAny               any
	}
	got := snapshot(args{EmptySlice: []int{}, EmptyMap: map[string]int{}})
	if got.NilSlice != nil || got.EmptySlice == nil || got.NilMap != nil || got.EmptyMap == nil || got.NilAny != nil {
		t.Errorf("nil and empty not kept apart: %#v", got)
	}
}

func TestSnapshotKeepsCycles(t *testing.T) {
	cycle := []any{nil}
	cycle[0] = cycle // reachable only through an interface
	got := snapshot(cycle)
	inner, ok := got[0].([]any)
	if !ok || &inner[0] != &got[0] {
		t.Errorf("cycle not preserved in the copy: %#v", got)
	}
}

// Only methods whose arguments can hold a slice or map pay for a copy.
func TestMayShare(t *testing.T) {
	type plain struct {
		ID    string
		Total int
		Next  *plain
	}
	type withSlice struct{ Items []int }
	type viaArray struct{ Grid [2]withSlice }
	tests := []struct {
		typ  reflect.Type
		want bool
	}{
		{reflect.TypeFor[greetArgs](), false},
		{reflect.TypeFor[plain](), false},
		{reflect.TypeFor[[16]byte](), false},
		{reflect.TypeFor[chan []int](), false},
		{reflect.TypeFor[func([]int)](), false},
		{reflect.TypeFor[storeArgs](), true},
		{reflect.TypeFor[viaArray](), true},
		{reflect.TypeFor[any](), true},
		{reflect.TypeFor[error](), true},
	}
	for _, tt := range tests {
		if got := mayShare(tt.typ); got != tt.want {
			t.Errorf("mayShare(%s) = %v, want %v", tt.typ, got, tt.want)
		}
	}
	if newGreeter(t).greet.copyArgs {
		t.Error("greeter copies its arguments, though they hold no slice or map")
	}
}
