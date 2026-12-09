package gen

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckedInMocksAreUpToDate fails when a generated file in the repo no
// longer matches what the generator produces. Fix it with `go generate ./...`.
func TestCheckedInMocksAreUpToDate(t *testing.T) {
	for _, dir := range []string{"../gentest", "../../examples/checkout", "../../examples/backoff"} {
		t.Run(dir, func(t *testing.T) {
			files, err := Generate(Config{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 1 {
				t.Fatalf("got %d files, want 1", len(files))
			}
			want, err := os.ReadFile(files[0].Path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(files[0].Content, want) {
				t.Errorf("%s is stale: run go generate ./...", filepath.Base(files[0].Path))
			}
		})
	}
}

func TestSelectByName(t *testing.T) {
	files, err := Generate(Config{Dir: "../gentest", Interfaces: []string{"Logger"}, Output: "x_test.go"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(files[0].Mocks, ","); got != "MockLogger" {
		t.Errorf("mocks = %s", got)
	}
	if filepath.Base(files[0].Path) != "x_test.go" {
		t.Errorf("path = %s", files[0].Path)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		iface string
		want  string
	}{
		{"Constraint", "is a type constraint"},
		{"Clash", "methods Find and FindMatching would generate the same helper FindMatching"},
		{"CaseClash", "would generate the same type names"},
		{"Empty", "has no methods"},
		{"Alias", "is a type alias: mock the interface it refers to"},
		{"Missing", "interface Missing not found"},
		{"NotAnInterface", "interface NotAnInterface not found"},
	}
	for _, tt := range tests {
		t.Run(tt.iface, func(t *testing.T) {
			_, err := Generate(Config{Dir: "testdata/errs", Interfaces: []string{tt.iface}})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestNoInterfacesSelected(t *testing.T) {
	_, err := Generate(Config{Dir: "testdata/errs"})
	if err == nil || !strings.Contains(err.Error(), "no interfaces to mock") {
		t.Errorf("err = %v", err)
	}
}

func TestDirectiveSelection(t *testing.T) {
	files, err := Generate(Config{Dir: "testdata/selection"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(files[0].Mocks, ","); got != "MockGrouped,MockSolo" {
		t.Errorf("mocks = %s, want MockGrouped,MockSolo", got)
	}
}

func TestLoadErrors(t *testing.T) {
	_, err := Generate(Config{Dir: "testdata/broken"})
	if err == nil || !strings.Contains(err.Error(), "load packages") || !strings.Contains(err.Error(), "Missing") {
		t.Errorf("err = %v, want a load error naming Missing", err)
	}

	_, err = Generate(Config{Dir: "testdata/does-not-exist"})
	if err == nil {
		t.Error("loading a missing directory succeeded")
	}
}
