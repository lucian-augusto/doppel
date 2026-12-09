package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// module creates a temporary module holding one package with a marked
// interface and an unmarked one, and makes it the working directory.
func module(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/tmp\n\ngo 1.26\n",
		"svc.go": `package svc

//doppel:mock
type Greeter interface {
	Greet(name string) (string, error)
}

type Store interface {
	Get(key string) string
}
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	return dir
}

func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestGenWritesThenReportsUpToDate(t *testing.T) {
	dir := module(t)

	code, out, errOut := runCLI("gen")
	if code != 0 || out != "doppel: wrote doppel_mocks_test.go (MockGreeter)\n" {
		t.Fatalf("first run: code %d, stdout %q, stderr %q", code, out, errOut)
	}
	src, err := os.ReadFile(filepath.Join(dir, "doppel_mocks_test.go"))
	if err != nil || !strings.Contains(string(src), "type MockGreeter struct") {
		t.Fatalf("generated file: %v\n%s", err, src)
	}

	code, out, _ = runCLI("gen")
	if code != 0 || out != "doppel: doppel_mocks_test.go is up to date (MockGreeter)\n" {
		t.Errorf("second run: code %d, stdout %q", code, out)
	}
}

func TestGenWithInterfaceNamesAndOutputFile(t *testing.T) {
	dir := module(t)

	code, out, errOut := runCLI("gen", "-i", " Store , Greeter,", "-o", "mocks_test.go")
	if code != 0 || out != "doppel: wrote mocks_test.go (MockGreeter, MockStore)\n" {
		t.Fatalf("code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "mocks_test.go")); err != nil {
		t.Error(err)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{nil, {"generate"}, {"gen", "-unknown"}} {
		code, out, errOut := runCLI(args...)
		if code != 2 || out != "" || errOut == "" {
			t.Errorf("run(%q): code %d, stdout %q, stderr %q; want code 2 and a message", args, code, out, errOut)
		}
	}
	if _, _, errOut := runCLI(); !strings.HasPrefix(errOut, "usage: doppel gen") {
		t.Errorf("usage message = %q", errOut)
	}
}

func TestGenerationErrors(t *testing.T) {
	module(t)

	code, _, errOut := runCLI("gen", "-o", "mocks.go")
	if code != 1 || !strings.Contains(errOut, "doppel: output mocks.go must be the name of a _test.go file") {
		t.Errorf("non-test output: code %d, stderr %q", code, errOut)
	}
	if _, err := os.Stat("mocks.go"); err == nil {
		t.Error("mocks.go was written")
	}

	code, _, errOut = runCLI("gen", "-i", "Missing")
	if code != 1 || !strings.Contains(errOut, "doppel: interface Missing not found") {
		t.Errorf("unknown interface: code %d, stderr %q", code, errOut)
	}

	// The output path is a directory, so writing it fails.
	if err := os.Mkdir("doppel_mocks_test.go", 0o755); err != nil {
		t.Fatal(err)
	}
	code, _, errOut = runCLI("gen")
	if code != 1 || !strings.Contains(errOut, "doppel_mocks_test.go") {
		t.Errorf("write failure: code %d, stderr %q", code, errOut)
	}
}

func TestEveryProblemIsReportedOnItsOwnLine(t *testing.T) {
	module(t)
	code, _, errOut := runCLI("gen", "-i", "Missing,AlsoMissing")
	want := "doppel: interface Missing not found in .\ndoppel: interface AlsoMissing not found in .\n"
	if code != 1 || errOut != want {
		t.Errorf("code %d, stderr %q, want %q", code, errOut, want)
	}
}
