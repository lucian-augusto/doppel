package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/lucian-augusto/doppel/internal/gen"
)

// moduleFiles are the files module writes.
var moduleFiles = map[string]string{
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

// module creates a temporary module holding one package with a marked
// interface and an unmarked one, and makes it the working directory.
func module(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range moduleFiles {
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

// -package svc_test writes the mocks into the external test package, in a
// file of its own, so the package's own mocks stay; check regenerates each
// file in its package, as the file records.
func TestGenIntoExternalTestPackage(t *testing.T) {
	dir := module(t)

	if code, _, errOut := runCLI("gen"); code != 0 {
		t.Fatalf("gen: code %d, stderr %q", code, errOut)
	}
	code, out, errOut := runCLI("gen", "-package", "svc_test", "-i", "Store") // Greeter is registered in svc
	if code != 0 || out != "doppel: wrote doppel_external_mocks_test.go (MockStore)\n" {
		t.Fatalf("gen -package svc_test: code %d, stdout %q, stderr %q", code, out, errOut)
	}
	for file, want := range map[string]string{
		"doppel_mocks_test.go":          "\npackage svc\n",
		"doppel_external_mocks_test.go": "\npackage svc_test\n",
	} {
		src, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil || !strings.Contains(string(src), want) {
			t.Errorf("%s: %v, want it to contain %q:\n%s", file, err, want, src)
		}
	}
	code, out, errOut = runCLI("check")
	if code != 0 || out != "doppel: doppel_external_mocks_test.go is up to date (MockStore)\n"+
		"doppel: doppel_mocks_test.go is up to date (MockGreeter)\n" {
		t.Errorf("check: code %d, stdout %q, stderr %q", code, out, errOut)
	}

	// Naming the other package's file with -o doesn't replace it, either way.
	for _, args := range [][]string{
		{"gen", "-package", "svc_test", "-i", "Store", "-o", "doppel_mocks_test.go"},
		{"gen", "-i", "Store", "-o", "doppel_external_mocks_test.go"},
	} {
		code, _, errOut = runCLI(args...)
		if code != 1 || !strings.Contains(errOut, "would replace them: choose another file with -o") {
			t.Errorf("%q: code %d, stderr %q", args, code, errOut)
		}
	}

	code, _, errOut = runCLI("gen", "-package", "other")
	if code != 1 || !strings.Contains(errOut, "doppel: -package other: package example.com/tmp is named svc") {
		t.Errorf("gen -package other: code %d, stderr %q", code, errOut)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		nil, {"generate"}, {"gen", "-unknown"}, {"clean", "-unknown"}, {"check", "-unknown"},
	} {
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

func TestCheck(t *testing.T) {
	dir := module(t)
	path := filepath.Join(dir, "doppel_mocks_test.go")
	check := func(wantCode int, wantOut string) {
		t.Helper()
		code, out, errOut := runCLI("check")
		if code != wantCode || out != wantOut {
			t.Errorf("check: code %d, stdout %q, stderr %q; want code %d, stdout %q", code, out, errOut, wantCode,
				wantOut)
		}
	}

	check(1, "doppel: .: no mock for Greeter, marked //doppel:mock\n")
	if _, err := os.Stat(path); err == nil {
		t.Fatal("check wrote the missing file")
	}

	if code, _, errOut := runCLI("gen"); code != 0 {
		t.Fatalf("gen: code %d, stderr %q", code, errOut)
	}
	check(0, "doppel: doppel_mocks_test.go is up to date (MockGreeter)\n")

	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	edited := append(slices.Clip(src), "\nvar _ = 1\n"...)
	if err := os.WriteFile(path, edited, 0o644); err != nil {
		t.Fatal(err)
	}
	check(1, "doppel: doppel_mocks_test.go is out of date (MockGreeter)\n")
	if got, _ := os.ReadFile(path); !bytes.Equal(got, edited) {
		t.Error("check rewrote the file")
	}

	old := []byte(gen.Header + "\n\npackage svc\n") // as doppel v0.5.0 wrote it
	if err := os.WriteFile(path, old, 0o644); err != nil {
		t.Fatal(err)
	}
	check(1, "doppel: doppel_mocks_test.go was written by an older doppel: regenerate it\n")

	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	unmarked := strings.Replace(moduleFiles["svc.go"], "//doppel:mock\n", "", 1)
	if err := os.WriteFile(filepath.Join(dir, "svc.go"), []byte(unmarked), 0o644); err != nil {
		t.Fatal(err)
	}
	check(1, "doppel: doppel_mocks_test.go generates nothing anymore: delete it, or the go:generate line that "+
		"writes it\n")
	if got, _ := os.ReadFile(path); !bytes.Equal(got, src) {
		t.Error("check changed the file")
	}
}

// TestCheckTwoGenerateLines is a module whose root runs doppel gen ./... on
// the markers, and whose package p, without markers, runs doppel gen -i Repo.
func TestCheckTwoGenerateLines(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":  "module example.com/tmp\n\ngo 1.26\n",
		"root.go": "package root\n\n//doppel:mock\ntype A interface{ Do() }\n",
		"p/p.go":  "package p\n\ntype Repo interface{ Get() int }\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	for _, args := range [][]string{{"gen", "./..."}, {"gen", "-i", "Repo", "./p"}} {
		if code, _, errOut := runCLI(args...); code != 0 {
			t.Fatalf("%q: code %d, stderr %q", args, code, errOut)
		}
	}
	read := func() map[string]string {
		got := map[string]string{}
		for _, name := range []string{"doppel_mocks_test.go", "p/doppel_mocks_test.go"} {
			src, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err) // removed
			}
			got[name] = string(src)
		}
		return got
	}
	before := read()

	// Each line, run again from the root, leaves the other line's file alone.
	for _, args := range [][]string{{"gen", "./..."}, {"gen", "-i", "Repo", "./..."}} {
		if code, _, errOut := runCLI(args...); code != 0 {
			t.Fatalf("%q: code %d, stderr %q", args, code, errOut)
		}
	}
	if !maps.Equal(read(), before) {
		t.Error("gen changed the other go:generate line's file")
	}

	want := "doppel: doppel_mocks_test.go is up to date (MockA)\n" +
		"doppel: p/doppel_mocks_test.go is up to date (MockRepo)\n"
	if code, out, errOut := runCLI("check", "./..."); code != 0 || filepath.ToSlash(out) != want {
		t.Errorf("check from the root: code %d, stdout %q, stderr %q, want %q", code, out, errOut, want)
	}
	t.Chdir(filepath.Join(dir, "p"))
	want = "doppel: doppel_mocks_test.go is up to date (MockRepo)\n"
	if code, out, errOut := runCLI("check"); code != 0 || out != want {
		t.Errorf("check from p: code %d, stdout %q, stderr %q, want %q", code, out, errOut, want)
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

// TestCRLFCheckout is a checkout with Git's core.autocrlf, the default on
// Windows: generated files have \r\n line endings.
func TestCRLFCheckout(t *testing.T) {
	dir := module(t)
	path := filepath.Join(dir, "doppel_mocks_test.go")
	if code, _, errOut := runCLI("gen"); code != 0 {
		t.Fatalf("gen: code %d, stderr %q", code, errOut)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	crlf := bytes.ReplaceAll(src, []byte("\n"), []byte("\r\n"))
	if err := os.WriteFile(path, crlf, 0o644); err != nil {
		t.Fatal(err)
	}

	want := "doppel: doppel_mocks_test.go is up to date (MockGreeter)\n"
	if code, out, errOut := runCLI("check"); code != 0 || out != want {
		t.Errorf("check: code %d, stdout %q, stderr %q, want %q", code, out, errOut, want)
	}
	if code, out, errOut := runCLI("gen"); code != 0 || out != want {
		t.Errorf("gen: code %d, stdout %q, stderr %q, want %q", code, out, errOut, want)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, crlf) {
		t.Error("gen rewrote the file")
	}
}

func TestCheckMissingMocks(t *testing.T) {
	dir := module(t)
	marked := func(src string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "svc.go"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	genCmd := func(args ...string) {
		t.Helper()
		if code, _, errOut := runCLI(append([]string{"gen"}, args...)...); code != 0 {
			t.Fatalf("gen %q: code %d, stderr %q", args, code, errOut)
		}
	}
	check := func(wantCode int, wantOut string) {
		t.Helper()
		code, out, errOut := runCLI("check")
		if code != wantCode || out != wantOut {
			t.Errorf("check: code %d, stdout %q, stderr %q; want code %d, stdout %q", code, out, errOut, wantCode,
				wantOut)
		}
	}

	// Generated from the markers into another file name.
	genCmd("-o", "mocks_test.go")
	check(0, "doppel: mocks_test.go is up to date (MockGreeter)\n")
	if err := os.Remove(filepath.Join(dir, "mocks_test.go")); err != nil {
		t.Fatal(err)
	}

	// Generated by name, one of them under another mock name.
	marked(moduleFiles["svc.go"] + "\n//doppel:mock\ntype Clock interface{ Now() int }\n")
	genCmd("-i", "Greeter=Hello,Clock")
	check(0, "doppel: doppel_mocks_test.go is up to date (MockHello, MockClock)\n")

	// A marked interface added after.
	marked(moduleFiles["svc.go"] + "\n//doppel:mock\ntype Clock interface{ Now() int }\n" +
		"\n//doppel:mock\ntype Pinger interface{ Ping() }\n\n//doppel:mock\ntype Ponger interface{ Pong() }\n")
	check(1, "doppel: .: no mock for Pinger, Ponger, marked //doppel:mock\n"+
		"doppel: doppel_mocks_test.go is up to date (MockHello, MockClock)\n")

	// A package that doesn't parse is reported, and the rest still checked.
	marked("package svc\n\ntype Broken interface {\n")
	code, out, _ := runCLI("check")
	if code != 1 || !strings.HasPrefix(out, "doppel: . can't be checked: ") ||
		!strings.Contains(out, "doppel: doppel_mocks_test.go can't be checked: ") {
		t.Errorf("check with a broken file: code %d, stdout %q", code, out)
	}
}

// TestCheckReportsEachPackage has three packages generated by one command,
// one of which can no longer be mocked.
func TestCheckReportsEachPackage(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/tmp\n\ngo 1.26\n")
	for _, p := range []string{"a", "b", "c"} {
		write(p+"/"+p+".go", "package "+p+"\n\n//doppel:mock\ntype I interface{ Do() }\n")
	}
	t.Chdir(dir)
	if code, _, errOut := runCLI("gen", "./..."); code != 0 {
		t.Fatalf("gen: code %d, stderr %q", code, errOut)
	}
	// Declared for this OS only, c's interface can't be mocked anymore.
	if err := os.Remove(filepath.Join(dir, "c/c.go")); err != nil {
		t.Fatal(err)
	}
	write("c/c.go", "package c\n")
	write("c/c_"+runtime.GOOS+".go", "package c\n\n//doppel:mock\ntype I interface{ Do() }\n")

	code, out, errOut := runCLI("check", "./...")
	out = filepath.ToSlash(out)
	if code != 1 {
		t.Errorf("code %d, want 1", code)
	}
	for _, want := range []string{
		"doppel: a/doppel_mocks_test.go is up to date (MockI)\n",
		"doppel: b/doppel_mocks_test.go is up to date (MockI)\n",
		"doppel: c/doppel_mocks_test.go can't be checked: ",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout %q doesn't contain %q (stderr %q)", out, want, errOut)
		}
	}
	if strings.Count(out, "can't be checked") != 1 {
		t.Errorf("stdout %q: want one failure, for c only", out)
	}
}

// TestRecordedCommandPerPackage generates mocks for interfaces named with -i
// in several packages with one command.
func TestRecordedCommandPerPackage(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/tmp\n\ngo 1.26\n")
	write("a/a.go", "package a\n\ntype Repo interface{ Get() int }\n")
	write("b/b.go", "package b\n\ntype Store interface{ Put(int) }\n")
	write("c/c.go", "package c\n\ntype Cache interface{ Del() }\n")
	t.Chdir(dir)
	if code, _, errOut := runCLI("gen", "-i", "Repo,Store=Shop,Cache", "./..."); code != 0 {
		t.Fatalf("gen: code %d, stderr %q", code, errOut)
	}

	for pkg, want := range map[string]string{
		"a": "// doppel gen -i Repo", "b": "// doppel gen -i Store=Shop", "c": "// doppel gen -i Cache",
	} {
		path := filepath.Join(dir, pkg, "doppel_mocks_test.go")
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Split(string(src), "\n")[1]; got != want {
			t.Errorf("%s records %q, want %q", pkg, got, want)
		}
		// The recorded command, run in the package alone, writes the same file.
		cfg, ok, err := gen.Recorded(src)
		if !ok || err != nil {
			t.Fatalf("%s: Recorded: %v, %v", pkg, ok, err)
		}
		cfg.Dir = filepath.Join(dir, pkg)
		files, err := gen.Generate(cfg)
		if err != nil || len(files) != 1 || files[0].Path != path || !bytes.Equal(files[0].Content, src) {
			t.Errorf("%s: regenerating alone: %d files, err %v; want the same file", pkg, len(files), err)
		}
	}

	// c can no longer be mocked: a and b are still checked on their own.
	write("c/c.go", "package c\n")
	write("c/c_"+runtime.GOOS+".go", "package c\n\ntype Cache interface{ Del() }\n")
	code, out, errOut := runCLI("check", "./...")
	out = filepath.ToSlash(out)
	if code != 1 || !strings.Contains(out, "doppel: a/doppel_mocks_test.go is up to date (MockRepo)\n") ||
		!strings.Contains(out, "doppel: b/doppel_mocks_test.go is up to date (MockShop)\n") ||
		!strings.Contains(out, "doppel: c/doppel_mocks_test.go can't be checked: ") ||
		strings.Count(out, "can't be checked") != 1 {
		t.Errorf("check: code %d, stdout %q, stderr %q", code, out, errOut)
	}
}
