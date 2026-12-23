package gen

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"
)

// TestCheckedInMocksAreUpToDate fails when a generated file in the repo no
// longer matches what the generator produces. Fix it with `go generate ./...`.
func TestCheckedInMocksAreUpToDate(t *testing.T) {
	for _, cfg := range []Config{
		{Dir: "../gentest"},
		{Dir: "../gentest", Output: "doppel_foreign_mocks_test.go", Interfaces: []string{ // as its go:generate line
			"net/http.RoundTripper",
			"io.Writer=IOWriter",
			"github.com/lucian-augusto/doppel/internal/gentest/other.Source",
		}},
		{Dir: "../gentest", Package: "gentest_test", Interfaces: []string{"Store", "Box"}},
		{Dir: "../gentest/clash"},
		{Dir: "../../examples/checkout"},
		{Dir: "../../examples/backoff"},
		{Dir: "../../mock", Output: "example_mocks_test.go", Package: "mock_test", Interfaces: []string{
			"github.com/lucian-augusto/doppel/examples/checkout.OrderRepo",
			"github.com/lucian-augusto/doppel/examples/checkout.PaymentGateway",
		}},
	} {
		t.Run(cfg.Dir+"/"+cfg.Output, func(t *testing.T) {
			files, err := Generate(cfg)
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
	files, err := Generate(Config{Dir: "testdata/selection", Interfaces: []string{"Plain"}, Output: "x_test.go"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(files[0].Mocks, ","); got != "MockPlain" {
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

func TestInterfacesInUnusableFiles(t *testing.T) {
	tests := []struct {
		dir, iface string // iface is passed with -i when set
		want       string
	}{
		{"constrained", "", "constrained.Built is declared in built.go, a file with build constraints"},
		{"ignoredfile", "", "ignoredfile.Never is declared in never.go, a file with build constraints"},
		{"ignoredfile", "Never", "ignoredfile.Never is declared in never.go, a file with build constraints"},
		{"testfile", "", "testfile.TestOnly is declared in helpers_test.go, a test file"},
		{"testfile", "TestOnly", "testfile.TestOnly is declared in helpers_test.go, a test file"},
	}
	for _, tt := range tests {
		t.Run(tt.dir+"/"+tt.iface, func(t *testing.T) {
			cfg := Config{Dir: "testdata/" + tt.dir}
			if tt.iface != "" {
				cfg.Interfaces = []string{tt.iface}
			}
			_, err := Generate(cfg)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}

	// Naming only the interfaces in usable files still works.
	files, err := Generate(Config{Dir: "testdata/testfile", Interfaces: []string{"Plain"}})
	if err != nil || len(files) != 1 || files[0].Mocks[0] != "MockPlain" {
		t.Errorf("Generate(-i Plain) = %v, %v", files, err)
	}
}

// A file name like repo_linux.go limits a file to some platforms just like
// a build line does, whichever platform the generator runs on.
func TestInterfacesInPlatformNamedFiles(t *testing.T) {
	tests := []struct{ iface, file string }{
		{"Repo", "repo_linux.go"},
		{"Conn", "conn_windows_amd64.go"},
		{"", ".go, a file limited to some platforms by its name"}, // directive mode: either file
	}
	for _, tt := range tests {
		t.Run(tt.iface, func(t *testing.T) {
			cfg := Config{Dir: "testdata/filename"}
			if tt.iface != "" {
				cfg.Interfaces = []string{tt.iface}
			}
			_, err := Generate(cfg)
			want := tt.file + ", a file limited to some platforms by its name"
			if tt.iface == "" {
				want = tt.file
			}
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("err = %v, want it to contain %q", err, want)
			}
		})
	}
}

func TestPlatformNamed(t *testing.T) {
	for name, want := range map[string]bool{
		"repo_linux.go":               true,
		"conn_windows_amd64.go":       true,
		"x_arm64.go":                  true,
		"repo_darwin_test.go":         true,
		"repo.go":                     false,
		"repo_test.go":                false,
		"repo_unix.go":                false, // unix is a build tag, not a file name suffix
		"linux.go":                    false, // the suffix needs a leading underscore
		"store_linuxish.go":           false,
		"doppel_mocks_linux_tests.go": false,
	} {
		if got := platformNamed(filepath.Join("dir", name)); got != want {
			t.Errorf("platformNamed(%s) = %v, want %v", name, got, want)
		}
	}
}

// Files that are never part of the package, like //go:build ignore helper
// scripts, don't count as constrained declarations.
func TestFilesOutsideThePackageAreSkipped(t *testing.T) {
	files, err := Generate(Config{Dir: "testdata/helpers", Interfaces: []string{"Store"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(files[0].Mocks, ","); got != "MockStore" {
		t.Errorf("mocks = %s, want MockStore", got)
	}
	if !strings.Contains(string(files[0].Content), "Get(key string) string") {
		t.Errorf("MockStore was not generated from a.go:\n%s", files[0].Content)
	}
}

func TestNeedsIgnoreTag(t *testing.T) {
	for header, want := range map[string]bool{
		"//go:build ignore":                   true,
		"//go:build ignore && linux":          true,
		"// +build ignore":                    true,
		"//go:build linux":                    false,
		"//go:build !ignore":                  false,
		"//go:build ignore || linux":          false,
		"//go:build !doppel_never":            false,
		"//go:build linux && !linux":          true,
		"//go:build !ignore && linux":         false,
		"//go:build ignore\n// +build ignore": true,
		"// just a comment, no build":         false,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", header+"\n\npackage x\n", parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if got := needsIgnoreTag(f); got != want {
			t.Errorf("needsIgnoreTag(%q) = %v, want %v", header, got, want)
		}
	}
}

// With -i over several packages, a name declared in a usable file in one
// package is mocked there; other packages' test-only or platform-only
// declarations of the same name are left alone.
func TestNamedInterfaceAcrossPackages(t *testing.T) {
	files, err := Generate(Config{Dir: "testdata/multi", Patterns: []string{"./..."}, Interfaces: []string{"Store"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || filepath.Base(filepath.Dir(files[0].Path)) != "a" {
		var paths []string
		for _, f := range files {
			paths = append(paths, f.Path)
		}
		t.Fatalf("generated %v, want only a/%s", paths, DefaultOutput)
	}

	// A name declared only in unusable files still gets the explanation.
	_, err = Generate(Config{Dir: "testdata/multi", Patterns: []string{"./..."}, Interfaces: []string{"Only"}})
	if want := "multi/b.Only is declared in b_test.go, a test file"; err == nil ||
		!strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want it to contain %q", err, want)
	}
}

// A //line directive (as in goyacc output) renames positions, not the file:
// the file's real name decides whether it is limited to some platforms.
func TestLineDirectiveDoesNotHideTheFile(t *testing.T) {
	files, err := Generate(Config{Dir: "testdata/linedir", Interfaces: []string{"Store"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(files[0].Mocks, ","); got != "MockStore" {
		t.Errorf("mocks = %s, want MockStore", got)
	}
	if platformNamed("parser.y") {
		t.Error(`platformNamed("parser.y") = true, want false for a non-Go file`)
	}
}

// Directory names are used literally, even with characters that are
// special in file name patterns.
func TestPatternCharactersInDirectoryNames(t *testing.T) {
	root := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		path = filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"br[x]", "br["} {
		write(dir+"/go.mod", "module example.com/x\n\ngo 1.26\n")
		write(dir+"/a.go", "package x\n\n//doppel:mock\ntype Plain interface{ A() }\n")
	}
	// A sibling that the pattern br[x]/*_test.go would match.
	write("brx/b_test.go", "package x\n\n//doppel:mock\ntype Sibling interface{ S() }\n")

	for _, dir := range []string{"br[x]", "br["} {
		files, err := Generate(Config{Dir: filepath.Join(root, dir)})
		if err != nil {
			t.Errorf("%s: %v", dir, err)
			continue
		}
		if got := strings.Join(files[0].Mocks, ","); got != "MockPlain" {
			t.Errorf("%s: mocks = %s, want MockPlain", dir, got)
		}
	}
}

// Constraints every build meets don't stop generation; others do.
func TestConstraintsEveryBuildMeets(t *testing.T) {
	files, err := Generate(Config{Dir: "testdata/goversion"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(files[0].Mocks, ","); got != "MockEither,MockVersioned" {
		t.Errorf("mocks = %s, want MockEither,MockVersioned (file order)", got)
	}

	_, err = Generate(Config{Dir: "testdata/purego"})
	want := "purego.Fast is declared in asm.go, a file with build constraints that not every build meets, " +
		"so its mock would only compile in some builds"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want it to contain %q", err, want)
	}
}

func TestLimitsBuilds(t *testing.T) {
	for header, want := range map[string]bool{
		"//go:build go1.22":            false, // the module needs Go 1.26
		"//go:build go1.26":            false,
		"//go:build go1.22 || purego":  false,
		"//go:build purego || !purego": false,
		"//go:build go1.27":            true, // a newer Go than the module needs
		"//go:build !go1.22":           true,
		"//go:build !purego":           true,
		"//go:build linux":             true,
		"//go:build go1.22 && linux":   true,
		"// +build go1.22":             false,
		"// no constraint":             false,
	} {
		f, err := parser.ParseFile(token.NewFileSet(), "x.go", header+"\n\npackage x\n", parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		if got := limitsBuilds(f, 26); got != want {
			t.Errorf("limitsBuilds(%q) = %v, want %v", header, got, want)
		}
	}
}

// Every interface that can't be mocked is reported, not just the first,
// and nothing is generated.
func TestReportsEveryUnusableDeclaration(t *testing.T) {
	for _, ifaces := range [][]string{nil, {"InTest", "OnLinux", "Fine"}} {
		files, err := Generate(Config{Dir: "testdata/twobad", Patterns: []string{"./..."}, Interfaces: ifaces})
		if files != nil {
			t.Errorf("-i %v: generated %d files despite the errors", ifaces, len(files))
		}
		for _, want := range []string{"p1.InTest is declared in p1_test.go", "p2.OnLinux is declared in p2_linux.go"} {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("-i %v: err = %v, want it to contain %q", ifaces, err, want)
			}
		}
	}
}

// Generated names that clash with each other or with the package's own
// names are reported, instead of producing a file that doesn't compile.
func TestGeneratedNameCollisions(t *testing.T) {
	tests := []struct{ dir, want string }{
		{"suffix", "interfaces Store and StoreWhen both generate MockStoreWhen"},
		{"case", "interfaces repo and Repo both generate MockRepo"},
		{"declared", "Store: its mock's name MockStore is already declared in a.go; rename it or the interface"},
		{"spy", "Store: its mock's name NewSpyStore is already declared in a.go; rename it or the interface"},
		{"handwritten", "Store: its mock's name MockStore is already declared in mock_test.go; rename it or"},
		{"regenerated", "MockStore is already declared in old_mocks_test.go, a generated file: delete it"},
	}
	for _, tt := range tests {
		t.Run(tt.dir, func(t *testing.T) {
			_, err := Generate(Config{Dir: "testdata/names/" + tt.dir})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

// Mocks are test-only: a non-test output would put them, and the testing
// package, in the production build, and once stale it would stop the
// package from loading, so it could never be regenerated.
func TestOutputMustBeATestFile(t *testing.T) {
	for _, output := range []string{"mocks.go", "mocks_test.txt", "dir/mocks_test.go", "_test.go"} {
		_, err := Generate(Config{Dir: "testdata/selection", Output: output})
		want := "output " + output + " must be the name of a _test.go file"
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Output %q: err = %v, want it to contain %q", output, err, want)
		}
	}

	// Only some builds include a file with an OS or architecture suffix.
	for _, output := range []string{"mocks_linux_test.go", "mocks_arm64_test.go", "mocks_windows_amd64_test.go"} {
		_, err := Generate(Config{Dir: "testdata/selection", Output: output})
		want := "output " + output + " has an OS or architecture suffix"
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Output %q: err = %v, want it to contain %q", output, err, want)
		}
	}
	if _, err := Generate(Config{Dir: "testdata/selection", Output: "mocks_unix_test.go"}); err != nil {
		t.Errorf("Output mocks_unix_test.go (unix is not a file name suffix): %v", err)
	}
}

// The output file is about to be replaced, so its names don't count, even
// when the current build leaves it out.
func TestOutputLeftOutOfTheBuildIsReplaced(t *testing.T) {
	files, err := Generate(Config{Dir: "testdata/taggedoutput"})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(files[0].Mocks, ","); got != "MockStore" {
		t.Errorf("mocks = %s, want MockStore", got)
	}
}

// A type parameter named like a name the generated code uses would be
// shadowed by it, or shadow it, so it is reported instead.
func TestTypeParameterNamedLikeGeneratedCode(t *testing.T) {
	tests := []struct{ dir, want string }{
		{"local", "local.Box: type parameter t has the same name as a variable in the generated code; rename it"},
		{"impl", "impl.Box: type parameter impl has the same name as a variable in the generated code; rename it"},
		{"result", "result.Box: type parameter r0 has the same name as a variable in the generated code; rename it"},
		{"builtin", "builtin.Box: type parameter int has the same name as a built-in in the generated code; rename it"},
		{
			"generated",
			"generated.Box: type parameter MockBox has the same name as a type in the generated code; rename it",
		},
		{
			"import",
			"import.Box: type parameter mock has the same name as an import in the generated code; rename it",
		},
	}
	for _, tt := range tests {
		_, err := Generate(Config{Dir: "testdata/typeparams/" + tt.dir})
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: err = %v, want it to contain %q", tt.dir, err, tt.want)
		}
	}
}

// Names declared in files the current build leaves out count too, so the
// generated file compiles in every build, whichever OS generated it.
func TestNamesInFilesTheBuildLeavesOut(t *testing.T) {
	files, err := Generate(Config{Dir: "testdata/ignoredname"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`doppelmock "github.com/lucian-augusto/doppel/mock"`,
		"const _ = doppelmock.GeneratedCodeV1",
	} {
		if !strings.Contains(string(files[0].Content), want) {
			t.Errorf(
				"generated code lacks %q, with the mock package imported as doppelmock:\n%s",
				want,
				files[0].Content,
			)
		}
	}
}

const foreignLib = "github.com/lucian-augusto/doppel/internal/gen/testdata/foreign/lib"

func generateForeign(ifaces ...string) ([]File, error) {
	return Generate(Config{Dir: "testdata/foreign/target", Interfaces: ifaces})
}

func TestForeignInterfaces(t *testing.T) {
	files, err := generateForeign("io.Writer=IOWriter", "Writer", foreignLib+".Store")
	if err != nil {
		t.Fatal(err)
	}
	src := string(files[0].Content)
	for _, want := range []string{
		"const _ = mock.GeneratedCodeV1", // fails to compile against another engine version
		"type MockIOWriter struct",
		"var _ io.Writer = (*MockIOWriter)(nil)",
		"func NewSpyIOWriter(t testing.TB, impl io.Writer,",
		"mock.Register[io.Writer](NewMockIOWriter)",
		"type MockWriter struct", // the local one, named with -i next to the foreign ones
		"func NewMockStore[K comparable, V any](",
		"var _ lib.Store[K, V] = (*MockStore[K, V])(nil)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("generated code lacks %q", want)
		}
	}
	if strings.Contains(src, "Register[lib.Store") {
		t.Error("a generic foreign mock is registered: only the user can choose its type arguments")
	}
}

// An interface of another package declared in files limited to some builds
// is mocked when, in every build, one of them declares it.
func TestForeignInterfacesInEveryBuild(t *testing.T) {
	for _, iface := range []string{
		foreignLib + ".Either", // in either.go or either_alt.go, by build tag
		foreignLib + ".ByName", // in byname_linux.go or byname_other.go (//go:build !linux)
	} {
		if _, err := generateForeign(iface); err != nil {
			t.Errorf("-i %s: %v", iface, err)
		}
	}
}

// A declaring file that can't be read is a reason to refuse, not to mock
// the interface unchecked.
func TestNotInEveryBuildFailsClosed(t *testing.T) {
	for _, path := range []string{"", "testdata/foreign/nope/missing.go"} {
		if why := notInEveryBuild(path, "Iface", 26); !strings.Contains(why, "can't") {
			t.Errorf("path %q: why = %q, want a refusal", path, why)
		}
	}
}

// go build leaves out a file importing "C" when cgo is disabled, as if it
// had a cgo build constraint.
func TestCgoFilesLimitBuilds(t *testing.T) {
	if why := notInEveryBuild("testdata/cgofiles/iface.go", "CgoOnly", 26); !strings.Contains(why,
		"iface.go, a file with build constraints that not every build meets") {
		t.Errorf("CgoOnly: why = %q, want it refused", why)
	}
	if why := notInEveryBuild("testdata/cgofiles/both_cgo.go", "Both", 26); why != "" {
		t.Errorf("Both, declared with and without cgo: why = %q, want it accepted", why)
	}
	// The same rule applies to the package's own interfaces.
	f, err := parser.ParseFile(token.NewFileSet(), "testdata/cgofiles/iface.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	if !limitsBuilds(f, 26) {
		t.Error("limitsBuilds = false for a file importing \"C\"")
	}
}

// sourceFile finds the file a cgo-rewritten copy came from through its
// //line comment, also when -trimpath shortened the path there or the copy
// came from another checkout, but not from another directory (#37).
func TestSourceFileOfCgoCopy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "iface.go")
	other := filepath.ToSlash(filepath.Join(dir, "elsewhere")) // another checkout
	mod := &packages.Module{Path: "example.com/mod"}
	tests := []struct {
		name    string
		pkgPath string
		module  *packages.Module
		line    string
		want    string
	}{
		{"without -trimpath", "example.com/mod/pkg", mod, filepath.ToSlash(src), src},
		{"trimmed, main module", "example.com/mod/pkg", mod, "example.com/mod/pkg/iface.go", src},
		{"trimmed, dependency", "example.com/mod/pkg", mod, "example.com/mod@v1.2.3/pkg/iface.go", src},
		{"module cache", "example.com/mod/pkg", mod, "/go/pkg/mod/example.com/mod@v1.2.3/pkg/iface.go", src},
		{"another checkout (#35)", "example.com/mod/pkg", mod, other + "/pkg/iface.go", src},
		{"nested, another checkout", "example.com/mod/a/b", mod, other + "/a/b/iface.go", src},
		// The name alone decides for a module's root package: this is also
		// what an unrelated iface.go would give (a known limit, see sourceFile).
		{"root package, another checkout", "example.com/mod", mod, other + "/iface.go", src},
		{"root package, trimmed", "example.com/mod", mod, "example.com/mod/iface.go", src},
		{
			"major version",
			"example.com/mod/v2/pkg",
			&packages.Module{Path: "example.com/mod/v2"},
			other + "/pkg/iface.go",
			src,
		},
		{"no module (GOPATH)", "example.com/pkg", nil, "/gopath/src/example.com/pkg/iface.go", src},
		{"not one of the package's files", "example.com/mod/pkg", mod, "example.com/mod/pkg/other.go", ""},
		{"another directory (#37)", "example.com/mod/pkg", mod, other + "/unrelated/iface.go", ""},
		{"another directory, same last element", "example.com/mod/pkg", mod, other + "/x/notpkg/iface.go", ""},
		{"a parent's file of the same name", "example.com/mod/a/b", mod, other + "/a/iface.go", ""},
		{"no module, another directory", "example.com/pkg", nil, "/gopath/src/example.com/other/iface.go", ""},
	}
	for _, tt := range tests {
		fset := token.NewFileSet()
		copyName := filepath.Join(dir, "cache", "0123abcd-d") // like the build cache's copy
		f, err := parser.ParseFile(fset, copyName, "//line "+tt.line+":1:1\npackage pkg\n", 0)
		if err != nil {
			t.Fatal(err)
		}
		p := &packages.Package{PkgPath: tt.pkgPath, Module: tt.module, Fset: fset,
			GoFiles: []string{src, filepath.Join(dir, "plain.go")}}
		if got := sourceFile(p, f.Package); got != tt.want {
			t.Errorf("%s: //line %s: sourceFile = %q, want %q", tt.name, tt.line, got, tt.want)
		}
	}
}

// An interface in a file doppel can't trace back to its source is refused
// by name, as other unusable declarations are, and the package's other
// interfaces are still selected: the run reports it instead of stopping.
func TestSelectInterfacesUntracedFile(t *testing.T) {
	dir := t.TempDir()
	fset := token.NewFileSet()
	copyName := filepath.Join(dir, "cache", "0123abcd-d")
	untraced, err := parser.ParseFile(
		fset,
		copyName,
		"//line /elsewhere/iface.go:1:1\npackage pkg\n\n//doppel:mock\ntype Iface interface{ Do() }\n",
		parser.ParseComments,
	)
	if err != nil {
		t.Fatal(err)
	}
	plainName := filepath.Join(dir, "plain.go")
	plain, err := parser.ParseFile(fset, plainName, "package pkg\n\n//doppel:mock\ntype Plain interface{ Do() }\n",
		parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	p := &packages.Package{PkgPath: "example.com/pkg", Fset: fset, GoFiles: []string{plainName},
		Syntax: []*ast.File{untraced, plain}}

	names, unchecked := selectInterfaces(p, nil, false)
	if !slices.Equal(names, []string{"Plain"}) {
		t.Errorf("names = %v, want [Plain]", names)
	}
	want := "example.com/pkg.Iface is declared in iface.go, which doppel can't trace back to the package's " +
		"source files, so it can't check which builds declare it"
	if len(unchecked) != 1 || unchecked[0].name != "Iface" || unchecked[0].err.Error() != want {
		t.Fatalf("unchecked = %v, want Iface: %q", unchecked, want)
	}
	if strings.Contains(unchecked[0].err.Error(), "0123abcd") {
		t.Error("the message names the build cache's copy")
	}
}

// The end-to-end cgo cases again, with the -trimpath builds use.
func TestCgoFilesThroughPackagesTrimpath(t *testing.T) {
	needCgo(t)
	t.Setenv("GOFLAGS", "-trimpath")
	TestCgoFilesThroughPackages(t)
}

// needCgo skips a test that loads a cgo package when cgo is disabled or the
// C compiler isn't installed, as on some Windows machines.
func needCgo(t *testing.T) {
	t.Helper()
	out, err := exec.Command("go", "env", "CGO_ENABLED", "CC").Output()
	if err != nil {
		t.Skipf("go env: %v", err)
	}
	env := strings.Fields(string(out))
	if len(env) < 2 || env[0] != "1" {
		t.Skip("cgo is disabled")
	}
	if _, err := exec.LookPath(env[1]); err != nil {
		t.Skipf("no C compiler: %v", err)
	}
}

// For a cgo package, go/packages type-checks copies the go tool rewrites
// without import "C": the original files must be checked instead, so an
// interface declared in a cgo file is refused when named with -i.
func TestCgoFilesThroughPackages(t *testing.T) {
	needCgo(t)
	const cgofiles = "github.com/lucian-augusto/doppel/internal/gen/testdata/cgofiles"
	t.Run("foreign", func(t *testing.T) {
		_, err := generateForeign(cgofiles + ".CgoOnly")
		if want := "cgofiles.CgoOnly is declared in iface.go, a file with build constraints that not every " +
			"build meets"; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to contain %q", err, want)
		}
	})
	t.Run("foreign, declared with and without cgo", func(t *testing.T) {
		if _, err := generateForeign(cgofiles + ".Both"); err != nil {
			t.Errorf("err = %v, want Both mocked", err)
		}
	})
	t.Run("local, named with -i", func(t *testing.T) {
		_, err := Generate(Config{Dir: "testdata/cgofiles", Interfaces: []string{"CgoOnly"}})
		if want := "cgofiles.CgoOnly is declared in iface.go, a file with build constraints that not every " +
			"build meets"; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to contain %q", err, want)
		}
	})
}

// With -i, interfaces marked with the directive are left out, as before:
// naming only foreign interfaces doesn't bring the marked local ones in.
func TestForeignInterfacesOnly(t *testing.T) {
	files, err := generateForeign("io.Reader")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(files[0].Mocks, []string{"MockReader"}) {
		t.Errorf("mocks = %v, want only MockReader", files[0].Mocks)
	}
}

func TestForeignInterfacesRefused(t *testing.T) {
	tests := []struct {
		name   string
		ifaces []string
		want   string
	}{
		{"name clash", []string{"Writer", "io.Writer"},
			"interfaces Writer and io.Writer both generate MockWriter; rename one of them, " +
				"or name its mock with -i io.Writer=OtherName"},
		{"unexported method", []string{"testing.TB"},
			"testing.TB: method private is unexported in package testing: it cannot be implemented here"},
		{"unexported type in a method", []string{foreignLib + ".UsesHidden"},
			"lib.UsesHidden: method Do uses " + foreignLib + ".hidden, which is unexported, so it cannot be"},
		{"internal type in a method", []string{foreignLib + ".UsesInternal"},
			"method Do uses " + foreignLib + "/internal/x.Opt, from an internal package"},
		{"unexported struct field", []string{foreignLib + ".UsesUnexportedField"},
			"method Do uses a struct with field n, unexported in " + foreignLib},
		{"unexported interface", []string{foreignLib + ".unexported"}, "is unexported in package " + foreignLib},
		{"alias", []string{foreignLib + ".Alias"}, "is a type alias"},
		{"not found", []string{foreignLib + ".Nope"}, foreignLib + ".Nope: not found, or not a type"},
		{"internal package", []string{foreignLib + "/internal/x.Iface"}, "is an internal package that"},
		{"import cycle", []string{"github.com/lucian-augusto/doppel/internal/gen/testdata/foreign/cyclelib.Iface"},
			"imports github.com/lucian-augusto/doppel/internal/gen/testdata/foreign/target, " +
				"so its mocks there would make an import cycle"},
		{"the package itself", []string{"github.com/lucian-augusto/doppel/internal/gen/testdata/foreign/target.Writer"},
			"is the package the mocks are written into: name the interface without its package path"},
		{"missing package", []string{"example.invalid/nope.Iface"}, "example.invalid/nope"},
		{"some operating systems", []string{foreignLib + ".PerOS"}, "lib.PerOS is declared in peros_" + runtime.GOOS +
			".go, a file limited to some platforms by its name, so its mock would only compile on those"},
		{"files go build skips don't count", []string{foreignLib + ".Leftover"}, "lib.Leftover is declared in " +
			"leftover_" + runtime.GOOS + ".go, a file limited to some platforms by its name"},
		{"some builds", []string{foreignLib + ".Tagged"}, "lib.Tagged is declared in tagged.go, a file with " +
			"build constraints that not every build meets, so its mock would only compile in some builds"},
		{"program", []string{"github.com/lucian-augusto/doppel/internal/gen/testdata/foreign/tool.Runner"},
			"is a program (package main), which can't be imported"},
		{"relative path", []string{"./lib.Store"}, "name an interface of another package by its import path"},
		{"bad mock name", []string{"io.Writer=1st"}, `"1st" is not a valid name for the mock`},
		{"twice", []string{"io.Writer", "io.Writer=W"}, "-i names io.Writer more than once"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := generateForeign(tt.ifaces...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

// Every interface that can't be mocked is reported, not only the first.
func TestForeignInterfacesRefusedTogether(t *testing.T) {
	_, err := generateForeign(foreignLib+".UsesHidden", "testing.TB")
	if err == nil || !strings.Contains(err.Error(), "lib.UsesHidden: method Do") ||
		!strings.Contains(err.Error(), "testing.TB: method private") {
		t.Errorf("err = %v, want both interfaces reported", err)
	}
}

// A test binary registers one mock per interface: mocking an interface in a
// second generated file, under another name, would panic in Register.
func TestInterfaceRegisteredInAnotherFile(t *testing.T) {
	const pkg = "github.com/lucian-augusto/doppel/internal/gen/testdata/registered"
	tests := []struct {
		iface, want string
	}{
		{"io.Writer=IOW", "io.Writer: already mocked for injection by MockWriter in old_mocks_test.go; " +
			"registering MockIOW for it too would make every test in the package panic"},
		{"Repo=OtherRepo", pkg + ".Repo: already mocked for injection by MockRepo in old_mocks_test.go"},
	}
	for _, tt := range tests {
		_, err := Generate(Config{Dir: "testdata/registered", Interfaces: []string{tt.iface}})
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("-i %s: err = %v, want it to contain %q", tt.iface, err, tt.want)
		}
	}
	// Generating the same file again replaces it, so its registrations don't count.
	if _, err := Generate(Config{Dir: "testdata/registered", Output: "old_mocks_test.go",
		Interfaces: []string{"Repo", "io.Writer"}}); err != nil {
		t.Errorf("regenerating old_mocks_test.go: %v", err)
	}
}

const externalPkg = "github.com/lucian-augusto/doppel/internal/gen/testdata/external"

// With Package set to the external test package's name, the mocks are
// written there and refer to the package's types through an import.
func TestExternalTestPackage(t *testing.T) {
	files, err := Generate(Config{Dir: "testdata/external", Package: "external_test"})
	if err != nil {
		t.Fatal(err)
	}
	src := string(files[0].Content)
	for _, want := range []string{
		"\n// doppel gen -package external_test\n",
		"\npackage external_test\n",
		"\texternal_ \"" + externalPkg + "\"\n", // x_test.go declares external
		"// MockRepo is a strict mock of external_.Repo.",
		"var _ external_.Repo = (*MockRepo)(nil)",
		"Id external_.ID\n",
		"R0 external_.Order\n",
		"mock.Register[external_.Repo](NewMockRepo)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("generated file doesn't contain %q:\n%s", want, src)
		}
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "", src, 0); err != nil {
		t.Error(err)
	}

	// Names of package external don't count, wherever they are declared.
	if _, err := Generate(
		Config{Dir: "testdata/external", Package: "external_test", Interfaces: []string{"Taken"}},
	); err != nil {
		t.Errorf("-i Taken: %v", err)
	}
	// The package's own name is the default.
	files, err = Generate(Config{Dir: "testdata/external", Package: "external", Interfaces: []string{"UsesHidden"}})
	if err != nil || !strings.Contains(string(files[0].Content), "\npackage external\n") {
		t.Errorf("-package external: %v", err)
	}
}

func TestExternalTestPackageRefused(t *testing.T) {
	tests := []struct {
		name, dir, pkg string
		ifaces         []string
		want           string
	}{
		{"another package", "testdata/external", "other", nil, "-package other: package " + externalPkg +
			" is named external, so its mocks can only be in package external, or external_test"},
		{"name declared there", "testdata/external", "external_test", []string{"Clash"},
			"its mock's name MockClash is already declared in x_test.go"},
		{"unexported type", "testdata/external", "external_test", []string{"UsesHidden"},
			"method Do uses " + externalPkg + ".hidden, which is unexported, so it cannot be implemented here"},
		{"unexported interface", "testdata/external", "external_test", []string{"unexported"},
			"unexported: is unexported in package " + externalPkg},
		{"registered by the package's tests", "testdata/registered", "registered_test", []string{"Repo=Other"},
			"already mocked for injection by MockRepo in old_mocks_test.go"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Generate(Config{Dir: tt.dir, Package: tt.pkg, Interfaces: tt.ifaces})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

// An external test package may import a package that imports the package it
// tests, so another package's interface can be mocked there without a cycle.
func TestForeignInterfacesInExternalTestPackage(t *testing.T) {
	files, err := Generate(Config{Dir: "testdata/foreign/target", Package: "target_test",
		Interfaces: []string{"github.com/lucian-augusto/doppel/internal/gen/testdata/foreign/cyclelib.Iface"}})
	if err != nil {
		t.Fatal(err)
	}
	if src := string(files[0].Content); !strings.Contains(src, "W target.Writer\n") {
		t.Errorf("target.Writer isn't qualified:\n%s", src)
	}
}

// Foreign mocks are written into one package: with several, it's unclear
// which.
func TestForeignInterfacesNeedOnePackage(t *testing.T) {
	_, err := Generate(Config{Dir: "testdata/foreign", Patterns: []string{"./target", "./lib"},
		Interfaces: []string{"io.Writer"}})
	if err == nil || !strings.Contains(err.Error(), "needs exactly one package to write their mocks into") {
		t.Errorf("err = %v", err)
	}
}

func TestGeneratedFindsEveryGeneratedFile(t *testing.T) {
	files, err := Generated("../gentest", []string{"./..."})
	if err != nil {
		t.Fatal(err)
	}
	parent, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		rel, err := filepath.Rel(parent, f)
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, filepath.ToSlash(rel))
		src, err := os.ReadFile(f)
		if err != nil || !strings.HasPrefix(string(src), Header+"\n") {
			t.Errorf("%s doesn't start with Header", f) // the template and Header agree
		}
	}
	want := []string{"gentest/clash/doppel_mocks_test.go", "gentest/doppel_external_mocks_test.go",
		"gentest/doppel_foreign_mocks_test.go", "gentest/doppel_mocks_test.go"}
	if !slices.Equal(names, want) {
		t.Errorf("Generated = %q, want %q", names, want)
	}
}

func TestHasHeader(t *testing.T) {
	for src, want := range map[string]bool{
		Header + "\n\npackage p\n":                                true,
		Header + "\r\n\r\npackage p\r\n":                          true,
		"//go:build tag\n\n" + Header + "\n\npackage p\n":         true, // after a build constraint
		"package p\n\n" + Header + "\n":                           false,
		"// Code generated by other. DO NOT EDIT.\n\npackage p\n": false,
		"  " + Header + "\npackage p\n":                           false,
	} {
		if got := hasHeader([]byte(src)); got != want {
			t.Errorf("hasHeader(%q) = %v, want %v", src, got, want)
		}
	}
}

func TestCommandRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		cfg  Config
		want string
	}{
		{Config{}, "doppel gen"},
		{Config{Output: DefaultOutput, Patterns: []string{"./..."}, Dir: "x"}, "doppel gen"},
		{Config{Interfaces: []string{" Repo", "", "io.Writer=IOWriter "}}, "doppel gen -i Repo,io.Writer=IOWriter"},
		{Config{Output: "my mocks_test.go"}, `doppel gen -o "my mocks_test.go"`},
		{Config{Output: `a"é_test.go`}, `doppel gen -o "a\"é_test.go"`},
		{Config{Interfaces: []string{"Repo"}, Output: "m_test.go", Package: "p_test"},
			"doppel gen -i Repo -o m_test.go -package p_test"},
		{Config{Output: DefaultExternalOutput, Package: "p_test"}, "doppel gen -package p_test"},
		{Config{Output: DefaultOutput, Package: "p_test"}, "doppel gen -o doppel_mocks_test.go -package p_test"},
		{Config{Output: DefaultExternalOutput, Package: "p"}, "doppel gen -o doppel_external_mocks_test.go -package p"},
	} {
		got := Command(tc.cfg)
		if got != tc.want {
			t.Errorf("Command(%+v) = %q, want %q", tc.cfg, got, tc.want)
		}
		src := Header + "\r\n// " + got + "\r\n\r\npackage p\r\n"
		cfg, ok, err := Recorded([]byte(src))
		if err != nil || !ok || Command(cfg) != got {
			t.Errorf("Recorded(%q) = %+v, %v, %v; want the same command back", src, cfg, ok, err)
		}
	}
}

// Recorded gives the output file the command used, recorded or not.
func TestRecordedOutput(t *testing.T) {
	for line, want := range map[string]string{
		"// doppel gen":                         DefaultOutput,
		"// doppel gen -package p_test":         DefaultExternalOutput,
		"// doppel gen -o m_test.go -package p": "m_test.go",
	} {
		cfg, ok, err := Recorded([]byte(Header + "\n" + line + "\n"))
		if err != nil || !ok || cfg.Output != want {
			t.Errorf("Recorded(%q) = %+v, %v, %v; want Output %s", line, cfg, ok, err, want)
		}
	}
}

func TestRecordedWithoutCommand(t *testing.T) {
	for _, src := range []string{
		Header + "\n\npackage p\n",         // doppel v0.5.0
		Header + "\n// doppel generator\n", // not a recorded command
		Header,
		"package p\n",
	} {
		if cfg, ok, err := Recorded([]byte(src)); ok || err != nil {
			t.Errorf("Recorded(%q) = %+v, %v, %v; want nothing recorded", src, cfg, ok, err)
		}
	}
	for _, line := range []string{"// doppel gen -x a", "// doppel gen -i", `// doppel gen -o "unterminated`} {
		if _, ok, err := Recorded([]byte(Header + "\n" + line + "\n")); ok || err == nil {
			t.Errorf("Recorded(%q): ok %v, err %v; want an error", line, ok, err)
		}
	}
}

func TestCheckCheckedInMocks(t *testing.T) {
	results, err := Check("../..", []string{"./..."})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 7 {
		t.Errorf("got %d results, want 7: %+v", len(results), results)
	}
	for _, r := range results {
		if r.Status != UpToDate {
			t.Errorf("%s: status %d, err %v; want up to date", r.Path, r.Status, r.Err)
		}
	}
}
