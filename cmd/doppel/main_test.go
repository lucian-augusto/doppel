package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lucian-augusto/doppel/internal/gen"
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
	for _, args := range [][]string{nil, {"generate"}, {"gen", "-unknown"}, {"clean", "-unknown"}} {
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

func TestGenCheck(t *testing.T) {
	dir := module(t)
	path := filepath.Join(dir, "doppel_mocks_test.go")

	code, out, errOut := runCLI("gen", "-check")
	if code != 1 || out != "doppel: doppel_mocks_test.go is missing (MockGreeter)\n" ||
		errOut != "doppel: 1 of 1 files need regenerating: run go generate ./... or doppel gen\n" {
		t.Errorf("missing: code %d, stdout %q, stderr %q", code, out, errOut)
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("-check wrote the file")
	}

	if code, _, errOut := runCLI("gen"); code != 0 {
		t.Fatalf("gen: code %d, stderr %q", code, errOut)
	}
	code, out, errOut = runCLI("gen", "-check")
	if code != 0 || out != "doppel: doppel_mocks_test.go is up to date (MockGreeter)\n" || errOut != "" {
		t.Errorf("up to date: code %d, stdout %q, stderr %q", code, out, errOut)
	}

	stale := []byte(gen.Header + "\n\npackage svc\n")
	if err := os.WriteFile(path, stale, 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCLI("gen", "-check")
	if code != 1 || out != "doppel: doppel_mocks_test.go is out of date (MockGreeter)\n" {
		t.Errorf("out of date: code %d, stdout %q", code, out)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, stale) {
		t.Error("-check rewrote the file")
	}
}

func TestClean(t *testing.T) {
	dir := module(t)
	if code, _, errOut := runCLI("gen", "-i", "Store", "-o", "store_mocks_test.go"); code != 0 {
		t.Fatalf("gen: code %d, stderr %q", code, errOut)
	}
	if code, _, errOut := runCLI("gen"); code != 0 {
		t.Fatalf("gen: code %d, stderr %q", code, errOut)
	}
	// Mocks that no longer compile are still found: the interface is gone.
	if err := os.WriteFile(filepath.Join(dir, "svc.go"), []byte("package svc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	kept := map[string]string{
		// A test that quotes the header after its package clause.
		"svc_test.go":   "package svc\n\n" + gen.Header + "\n",
		"other_test.go": "// Code generated by another tool. DO NOT EDIT.\n\npackage svc\n",
	}
	for name, content := range kept {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	want := "doppel: would remove doppel_mocks_test.go\ndoppel: would remove store_mocks_test.go\n"
	if code, out, errOut := runCLI("clean", "-n"); code != 0 || out != want {
		t.Errorf("clean -n: code %d, stdout %q, stderr %q, want stdout %q", code, out, errOut, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "doppel_mocks_test.go")); err != nil {
		t.Errorf("clean -n removed a file: %v", err)
	}

	want = "doppel: removed doppel_mocks_test.go\ndoppel: removed store_mocks_test.go\n"
	if code, out, errOut := runCLI("clean", "."); code != 0 || out != want {
		t.Errorf("clean: code %d, stdout %q, stderr %q, want stdout %q", code, out, errOut, want)
	}
	for _, name := range []string{"doppel_mocks_test.go", "store_mocks_test.go"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s was not removed", name)
		}
	}
	for name := range kept {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s was removed: %v", name, err)
		}
	}

	if code, out, _ := runCLI("clean"); code != 0 || out != "doppel: no generated files found\n" {
		t.Errorf("second clean: code %d, stdout %q", code, out)
	}
}

func TestCleanErrors(t *testing.T) {
	module(t)
	if code, _, errOut := runCLI("clean", "-x"); code != 2 || errOut == "" {
		t.Errorf("unknown flag: code %d, stderr %q", code, errOut)
	}
	if code, _, errOut := runCLI("clean", "./missing"); code != 1 || !strings.HasPrefix(errOut, "doppel: ") {
		t.Errorf("missing package: code %d, stderr %q", code, errOut)
	}
}

// TestLeftoverFiles covers a package whose last marked interface lost its
// marker while another package still has one.
func TestLeftoverFiles(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/tmp\n\ngo 1.26\n",
		"x/x.go": "package x\n\n//doppel:mock\ntype A interface{ Do() }\n\ntype B interface{ Run() }\n",
		"y/y.go": "package y\n\n//doppel:mock\ntype C interface{ Get() int }\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	// Paths are printed with the OS separator: compare them with slashes.
	genCmd := func(args ...string) (int, string, string) {
		code, out, errOut := runCLI(append([]string{"gen"}, args...)...)
		return code, filepath.ToSlash(out), errOut
	}
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}

	if code, _, errOut := genCmd("./..."); code != 0 {
		t.Fatalf("gen: code %d, stderr %q", code, errOut)
	}
	// A second go:generate line's file, with another name, is never a leftover.
	if code, _, errOut := genCmd("-i", "B", "-o", "other_mocks_test.go", "./x"); code != 0 {
		t.Fatalf("gen -o: code %d, stderr %q", code, errOut)
	}
	if err := os.WriteFile(filepath.Join(dir, "x/x.go"), []byte("package x\n\ntype A interface{ Do() }\n\n"+
		"type B interface{ Run() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, errOut := genCmd("-check", "./...")
	want := "doppel: x/doppel_mocks_test.go is no longer generated\n" +
		"doppel: y/doppel_mocks_test.go is up to date (MockC)\n"
	if code != 1 || out != want || !strings.Contains(errOut, "1 of 2 files") {
		t.Errorf("-check: code %d, stdout %q, stderr %q, want stdout %q", code, out, errOut, want)
	}
	if !exists("x/doppel_mocks_test.go") {
		t.Fatal("-check removed the leftover file")
	}

	code, out, errOut = genCmd("./...")
	want = "doppel: removed x/doppel_mocks_test.go (no longer generated)\n" +
		"doppel: y/doppel_mocks_test.go is up to date (MockC)\n"
	if code != 0 || out != want {
		t.Errorf("gen: code %d, stdout %q, stderr %q, want stdout %q", code, out, errOut, want)
	}
	if exists("x/doppel_mocks_test.go") || !exists("x/other_mocks_test.go") {
		t.Error("gen removed the wrong files")
	}
	if code, _, _ := genCmd("-check", "./..."); code != 0 {
		t.Errorf("-check after gen: code %d", code)
	}

	// With the last marker gone, the leftover is removed instead of an error.
	if err := os.WriteFile(filepath.Join(dir, "y/y.go"), []byte("package y\n\ntype C interface{ Get() int }\n"),
		0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errOut = genCmd("./...")
	if code != 0 || out != "doppel: removed y/doppel_mocks_test.go (no longer generated)\n" {
		t.Errorf("gen with only a leftover: code %d, stdout %q, stderr %q", code, out, errOut)
	}
	code, _, errOut = genCmd("./...")
	if code != 1 || !strings.Contains(errOut, "no interfaces to mock") {
		t.Errorf("gen with nothing left: code %d, stderr %q", code, errOut)
	}
}
