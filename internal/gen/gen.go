// Package gen generates doppel mocks for Go interfaces.
//
// For each selected interface it writes a strict, fully typed mock built on
// github.com/lucian-augusto/doppel/mock. All mocks of one package go into a
// single _test.go file in that package.
package gen

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/build/constraint"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/template"
	"unicode"

	"golang.org/x/tools/go/packages"
)

const (
	// Directive marks an interface for generation when no names are given.
	Directive = "//doppel:mock"
	// DefaultOutput is the file each package's mocks are written to.
	DefaultOutput = "doppel_mocks_test.go"

	mockImportPath = "github.com/lucian-augusto/doppel/mock"
)

// Config selects what to generate.
type Config struct {
	// Dir is the directory patterns are resolved from ("" = current).
	Dir string
	// Patterns are package patterns, as for go build (default ".").
	Patterns []string
	// Interfaces names the interfaces to mock: Name for one declared in
	// the package, path/to/pkg.Name for one of another package (written into
	// the single package Patterns match), each optionally followed by =Other
	// to name its mock MockOther. If empty, every interface whose doc comment
	// contains the //doppel:mock directive is mocked.
	Interfaces []string
	// Output is the file name written in each package's directory.
	Output string
}

// File is a generated file.
type File struct {
	Path    string // absolute path the file should be written to
	Content []byte
	Mocks   []string
}

// Generate loads the packages and returns one file per package that has
// interfaces to mock.
func Generate(cfg Config) ([]File, error) {
	if len(cfg.Patterns) == 0 {
		cfg.Patterns = []string{"."}
	}
	if cfg.Output == "" {
		cfg.Output = DefaultOutput
	}
	if err := checkOutput(cfg.Output); err != nil {
		return nil, err
	}
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedTypes | packages.NeedSyntax | packages.NeedModule,
		Dir:  cfg.Dir,
	}, cfg.Patterns...)
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	var loadErrs []string
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			loadErrs = append(loadErrs, e.Error())
		}
	})
	if len(loadErrs) > 0 {
		return nil, fmt.Errorf("load packages:\n  %s", strings.Join(loadErrs, "\n  "))
	}

	specs, err := parseInterfaces(cfg.Interfaces)
	if err != nil {
		return nil, err
	}
	byName := len(specs) > 0
	var localNames []string
	aliases := map[string]string{} // local interface -> mock name chosen with =
	var foreign []ifaceSpec
	for _, sp := range specs {
		if sp.Path == "" {
			localNames = append(localNames, sp.Name)
			aliases[sp.Name] = sp.Alias
		} else {
			foreign = append(foreign, sp)
		}
	}
	var foreignTargets []target
	if len(foreign) > 0 {
		if len(pkgs) != 1 {
			return nil, fmt.Errorf("-i names interfaces of other packages (%s), so it needs exactly one package "+
				"to write their mocks into, but %s matches %d",
				foreign[0].Arg, strings.Join(cfg.Patterns, " "), len(pkgs))
		}
		foreignTargets, err = loadForeign(cfg.Dir, pkgs[0], foreign)
		if err != nil {
			return nil, err
		}
	}

	// Every problem is collected and reported together, and then nothing is
	// generated: a run either writes every mock asked for or none.
	var errs []error
	var files []File
	found := map[string]bool{}
	unusable := map[string]error{} // the first unusable declaration of each -i name
	for _, p := range pkgs {
		decls, err := unusableDecls(p, localNames, byName, cfg.Output)
		if err != nil {
			return nil, err
		}
		names, unchecked := selectInterfaces(p, localNames, byName)
		for _, d := range slices.Concat(decls, unchecked) {
			if !byName {
				errs = append(errs, d.err) // a marked interface can't be mocked where it is
				continue
			}
			if unusable[d.name] == nil {
				unusable[d.name] = d.err
			}
		}
		var targets []target
		for _, n := range names {
			found[n] = true
			targets = append(targets, target{pkg: p.Types, name: n, alias: aliases[n]})
		}
		targets = append(targets, foreignTargets...) // only when p is the one package
		if len(targets) == 0 {
			continue
		}
		f, err := generatePackage(p, targets, cfg.Output)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		files = append(files, f)
	}
	for _, n := range localNames {
		switch {
		case found[n]:
		case unusable[n] != nil:
			errs = append(errs, unusable[n]) // declared, but only where it can't be mocked
		default:
			errs = append(errs, fmt.Errorf("interface %s not found in %s", n, strings.Join(cfg.Patterns, " ")))
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no interfaces to mock in %s: name them with -i or mark them with %s",
			strings.Join(cfg.Patterns, " "), Directive)
	}
	return files, nil
}

// ifaceSpec is one interface named with -i: Name, or Path.Name for an
// interface of another package, optionally followed by =Alias to name its
// mock MockAlias instead of MockName.
type ifaceSpec struct {
	Arg   string // as written
	Path  string // "" for an interface of the package being generated
	Name  string
	Alias string
}

func parseInterfaces(args []string) ([]ifaceSpec, error) {
	var specs []ifaceSpec
	seen := map[string]bool{}
	for _, arg := range args {
		sp := ifaceSpec{Arg: arg}
		ref, alias, hasAlias := strings.Cut(arg, "=")
		if hasAlias {
			if !token.IsIdentifier(alias) {
				return nil, fmt.Errorf("-i %s: %q is not a valid name for the mock", arg, alias)
			}
			sp.Alias = alias
		}
		if i := strings.LastIndex(ref, "."); i >= 0 {
			sp.Path, sp.Name = ref[:i], ref[i+1:]
			if sp.Path == "" || strings.HasPrefix(sp.Path, ".") || strings.HasSuffix(sp.Path, "/") {
				return nil, fmt.Errorf("-i %s: name an interface of another package by its import path, "+
					"such as net/http.RoundTripper", arg)
			}
		} else {
			sp.Name = ref
		}
		if !token.IsIdentifier(sp.Name) {
			return nil, fmt.Errorf("-i %s: %q is not an interface name", arg, sp.Name)
		}
		if seen[ref] {
			return nil, fmt.Errorf("-i names %s more than once", ref)
		}
		seen[ref] = true
		specs = append(specs, sp)
	}
	return specs, nil
}

// target is an interface to mock: one declared in the package being
// generated, or in another package (named with -i path.Name).
type target struct {
	pkg   *types.Package
	name  string
	alias string // the mock's name without "Mock", if chosen with =
}

// loadForeign loads the packages of the interfaces named with a path and
// checks they can be used from the package intoPkg.
func loadForeign(dir string, intoPkg *packages.Package, specs []ifaceSpec) ([]target, error) {
	into := intoPkg.PkgPath
	var paths []string
	for _, sp := range specs {
		if !slices.Contains(paths, sp.Path) {
			paths = append(paths, sp.Path)
		}
	}
	pkgs, err := packages.Load(&packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedTypes | packages.NeedImports | packages.NeedDeps,
		Dir:  dir,
	}, paths...)
	if err != nil {
		return nil, fmt.Errorf("load packages: %w", err)
	}
	byPath := map[string]*packages.Package{}
	var errs []error
	for _, p := range pkgs {
		byPath[p.PkgPath] = p
		for _, e := range p.Errors {
			errs = append(errs, fmt.Errorf("load %s: %s", p.PkgPath, e.Msg))
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	var targets []target
	for _, sp := range specs {
		p := byPath[sp.Path]
		switch {
		case p == nil || p.Types == nil:
			errs = append(errs, fmt.Errorf("-i %s: package %s not found", sp.Arg, sp.Path))
		case p.Name == "main":
			errs = append(errs, fmt.Errorf("-i %s: %s is a program (package main), which can't be imported: "+
				"move the interface to a package the program imports", sp.Arg, sp.Path))
		case sp.Path == into:
			errs = append(errs, fmt.Errorf("-i %s: %s is the package the mocks are written into: "+
				"name the interface without its package path", sp.Arg, sp.Path))
		case !canImport(into, sp.Path):
			errs = append(errs, fmt.Errorf("-i %s: %s is an internal package that %s can't import",
				sp.Arg, sp.Path, into))
		case imports(p, into):
			errs = append(errs, fmt.Errorf("-i %s: %s imports %s, so its mocks there would make an import cycle",
				sp.Arg, sp.Path, into))
		default:
			if obj, ok := p.Types.Scope().Lookup(sp.Name).(*types.TypeName); ok {
				if why := notInEveryBuild(sourceFile(p, obj.Pos()), obj.Name(), goMinor(intoPkg)); why != "" {
					errs = append(errs, fmt.Errorf("-i %s: %s.%s is declared in %s", sp.Arg, sp.Path, sp.Name, why))
					continue
				}
			} // a missing or unexported interface is reported with the others' problems
			targets = append(targets, target{pkg: p.Types, name: sp.Name, alias: sp.Alias})
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return targets, nil
}

// imports reports whether p depends on the package at path, directly or not.
func imports(p *packages.Package, path string) bool {
	found := false
	packages.Visit([]*packages.Package{p}, func(q *packages.Package) bool {
		if q != p && q.PkgPath == path {
			found = true
		}
		return !found
	}, nil)
	return found
}

// canImport reports whether the package at importer may import path, given
// Go's rule for internal directories: only the tree rooted at the parent of
// "internal" may import what is inside it.
func canImport(importer, path string) bool {
	parts := strings.Split(path, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if parts[i] == "internal" {
			parent := strings.Join(parts[:i], "/")
			return parent != "" && (importer == parent || strings.HasPrefix(importer, parent+"/"))
		}
	}
	return true
}

// checkOutput fails unless output names a _test.go file that the go tool
// builds on every platform. Mocks are test-only: in a non-test file they would be part of the
// production build, and once stale they would stop the package from
// loading, so they could never be regenerated.
func checkOutput(output string) error {
	if filepath.Base(output) != output || !strings.HasSuffix(output, "_test.go") ||
		strings.HasPrefix(output, "_") || strings.HasPrefix(output, ".") {
		return fmt.Errorf("output %s must be the name of a _test.go file, such as %s", output, DefaultOutput)
	}
	if platformNamed(output) {
		return fmt.Errorf("output %s has an OS or architecture suffix, so only some builds would include it; "+
			"use a name without one, such as %s", output, DefaultOutput)
	}
	return nil
}

// selectInterfaces returns the names to mock in p, in source order. Files
// limited to some platforms are left out: unusableDecls reports those. The
// interfaces of a file whose build constraints it can't check, such as a
// cgo copy it can't trace back to its source, are returned as unusable,
// to be reported with the other problems.
func selectInterfaces(p *packages.Package, wanted []string, byName bool) ([]string, []unusableDecl) {
	var names []string
	var unchecked []unusableDecl // declared where doppel can't check its build constraints
	for _, f := range p.Syntax {
		declared := interfacesIn(f, wanted, byName)
		if len(declared) == 0 {
			continue // like the files cgo writes from scratch, which have no source
		}
		// The source file, not a cgo file's rewritten copy, which has lost
		// its import "C" and with it the cgo constraint.
		src := sourceFile(p, f.Package)
		var header *ast.File
		var problem string
		switch src {
		case "":
			// Named as its //line comment names it: the copy's own name is
			// a build cache entry that means nothing to the user.
			problem = fmt.Sprintf("%s, which doppel can't trace back to the package's source files",
				filepath.Base(p.Fset.PositionFor(f.Package, true).Filename))
		case p.Fset.PositionFor(f.Package, false).Filename:
			header = f
		default:
			var err error
			header, err = parser.ParseFile(token.NewFileSet(), src, nil, parser.ImportsOnly|parser.ParseComments)
			if err != nil {
				problem = fmt.Sprintf("%s, which doppel can't read: %v", filepath.Base(src), err)
			}
		}
		if problem != "" {
			for _, n := range declared {
				err := fmt.Errorf("%s.%s is declared in %s, so it can't check which builds declare it",
					p.PkgPath, n, problem)
				unchecked = append(unchecked, unusableDecl{name: n, err: err})
			}
			continue
		}
		if limitsBuilds(header, goMinor(p)) || platformNamed(src) {
			continue
		}
		names = append(names, declared...)
	}
	return names, unchecked
}

// unusableDecl is an interface to mock declared where a mock of it would
// not compile everywhere.
type unusableDecl struct {
	name string
	err  error // explains where it is and what to do
}

// unusableDecls returns the interfaces to mock that p declares where a
// mock of them would not compile everywhere: in a file limited to some
// platforms, or in a _test.go file. Files the current build leaves out
// are parsed too, so the result doesn't depend on the OS it runs on.
func unusableDecls(p *packages.Package, wanted []string, byName bool, output string) ([]unusableDecl, error) {
	fset := token.NewFileSet()
	files := slices.Concat(p.GoFiles, p.IgnoredFiles)
	if len(files) == 0 {
		return nil, nil
	}
	dir := filepath.Dir(files[0])
	entries, err := os.ReadDir(dir) // not a Glob: the directory name may contain pattern characters
	if err != nil {
		return nil, fmt.Errorf("list test files of %s: %w", p.PkgPath, err)
	}
	var tests []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), "_test.go") {
			tests = append(tests, filepath.Join(dir, e.Name()))
		}
	}
	var decls []unusableDecl
	for _, name := range slices.Concat(files, tests) {
		if filepath.Base(name) == output || filepath.Ext(name) != ".go" {
			continue
		}
		var problem string
		f, err := parser.ParseFile(fset, name, nil, parser.ParseComments|parser.SkipObjectResolution)
		switch {
		case err != nil:
			continue // the type checker reports errors in files that are built
		case needsIgnoreTag(f), !slices.Contains(p.GoFiles, name) && f.Name.Name != p.Name:
			continue // never part of the package, like a //go:build ignore helper script
		case strings.HasSuffix(name, "_test.go"):
			problem = "a test file: doppel only mocks interfaces declared in package code; move it to a non-test file"
		case limitsBuilds(f, goMinor(p)):
			problem = "a file with build constraints that not every build meets, " +
				"so its mock would only compile in some builds; move it to a file without them"
		case platformNamed(name):
			problem = "a file limited to some platforms by its name, so its mock would only compile on those; " +
				"move it to a file without an OS or architecture suffix"
		default:
			continue
		}
		for _, n := range interfacesIn(f, wanted, byName) {
			err := fmt.Errorf("%s.%s is declared in %s, %s", p.PkgPath, n, filepath.Base(name), problem)
			decls = append(decls, unusableDecl{name: n, err: err})
		}
	}
	return decls, nil
}

// sourceFile returns the source file of p that declares what is at pos, or
// "" if it can't tell. That's the file go/packages parsed, except for a
// cgo file: the go tool rewrites it without import "C" before type-checking,
// and only the //line comments of the copy name the original. A //line
// comment in an ordinary file, like goyacc's pointing at a .y file, renames
// positions, not the file, so the file's own name comes first. Builds
// with -trimpath may give the //line comment a trimmed path, like
// example.com/mod/pkg/file.go, which go/scanner then resolves against the
// copy's directory: such a name is matched by its base name, unique among
// the files of a package's directory.
func sourceFile(p *packages.Package, pos token.Pos) string {
	copyDir := filepath.Dir(p.Fset.PositionFor(pos, false).Filename)
	for _, adjusted := range []bool{false, true} {
		name := p.Fset.PositionFor(pos, adjusted).Filename
		if name == "" {
			continue
		}
		for _, f := range p.GoFiles {
			if filepath.Clean(f) == filepath.Clean(name) { // //line may use the other separator on Windows
				return f
			}
		}
		if rel, err := filepath.Rel(copyDir, name); adjusted && err == nil && filepath.IsLocal(rel) {
			for _, f := range p.GoFiles { // a relative //line name, as -trimpath writes
				if filepath.Base(f) == filepath.Base(name) {
					return f
				}
			}
		}
	}
	return ""
}

// notInEveryBuild checks that a type of another package, declared in the
// file at path, exists in every build: that its file isn't limited to some
// platforms or tags or, if it is, that other files declare it in the
// builds that leave it out, as encoding/json does for its Go experiments.
// That is enough: whatever a type that exists in every build uses exists
// in them too, or its package wouldn't compile. It returns where the type
// is declared and why that's a problem, or "". Files it can't read are a
// problem: the type is refused rather than mocked unchecked.
func notInEveryBuild(path, name string, goMinor int) string {
	if path == "" {
		return "a file doppel can't find among its package's source files, so it can't check which builds declare it"
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly|parser.ParseComments) // imports: for cgo
	if err != nil {
		return fmt.Sprintf("%s, which doppel can't read to check which builds declare it: %v", path, err)
	}
	var why string
	switch {
	case limitsBuilds(f, goMinor):
		why = "a file with build constraints that not every build meets, " +
			"so its mock would only compile in some builds"
	case platformNamed(path):
		why = "a file limited to some platforms by its name, so its mock would only compile on those"
	default:
		return ""
	}
	// Some other file may declare it when this one is left out: the type
	// exists in every build if, for every combination of tags, some file
	// declaring it is built.
	dir := filepath.Dir(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Sprintf("%s, %s; doppel can't list its directory to look for other files declaring it: %v",
			filepath.Base(path), why, err)
	}
	var builds []constraint.Expr // when each file declaring the type is built
	for _, e := range entries {
		file := filepath.Join(dir, e.Name())
		if e.IsDir() || filepath.Ext(file) != ".go" || strings.HasSuffix(file, "_test.go") ||
			strings.HasPrefix(e.Name(), "_") || strings.HasPrefix(e.Name(), ".") { // go build skips these
			continue
		}
		g, err := parser.ParseFile(fset, file, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil || g.Name.Name != f.Name.Name || needsIgnoreTag(g) || !declaresType(g, name) {
			continue
		}
		built := platformTags(file)
		for _, c := range buildConstraints(g) {
			built = &constraint.AndExpr{X: built, Y: c}
		}
		builds = append(builds, built)
	}
	if len(builds) > 1 {
		either := builds[0]
		for _, b := range builds[1:] {
			either = &constraint.OrExpr{X: either, Y: b}
		}
		if _, all, ok := tryTags([]constraint.Expr{either}, goVersionHolds(goMinor)); ok && all {
			return ""
		}
	}
	return filepath.Base(path) + ", " + why
}

// declaresType reports whether f declares a type named name at top level.
func declaresType(f *ast.File, name string) bool {
	for _, d := range f.Decls {
		if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.TYPE {
			for _, spec := range gd.Specs {
				if spec.(*ast.TypeSpec).Name.Name == name {
					return true
				}
			}
		}
	}
	return false
}

// platformTags returns the build tags the name of the Go file at path
// implies: linux for x_linux.go, linux && amd64 for x_linux_amd64.go, true
// for x.go. A known OS or architecture is told apart from any other word
// by asking go/build whether the name keeps the file out of a build for no
// platform at all.
func platformTags(path string) constraint.Expr {
	parts := strings.Split(strings.TrimSuffix(filepath.Base(path), ".go"), "_")
	var tags constraint.Expr = &constraint.TagExpr{Tag: "doppel.true"} // fixed true by tryTags
	if len(parts) < 2 {
		return tags
	}
	for _, part := range parts[max(1, len(parts)-2):] {
		if platformNamed(filepath.Join(filepath.Dir(path), "x_"+part+".go")) {
			tags = &constraint.AndExpr{X: tags, Y: &constraint.TagExpr{Tag: part}}
		}
	}
	return tags
}

// platformNamed reports whether go/build limits the file at path to some
// platforms by its name alone, as with repo_linux.go or
// conn_windows_amd64_test.go.
func platformNamed(path string) bool {
	base := filepath.Base(path)
	if filepath.Ext(base) != ".go" || strings.HasPrefix(base, "_") || strings.HasPrefix(base, ".") {
		return false // not a Go file, or one go/build ignores for another reason
	}
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH = "doppelnone", "doppelnone" // no OS or architecture suffix matches these
	ctx.OpenFile = func(string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("package p\n")), nil // only the name counts
	}
	match, err := ctx.MatchFile(filepath.Dir(path), base)
	return err == nil && !match
}

// limitsBuilds reports whether some builds of the module leave f out: its
// build constraints don't hold for every combination of their tags. Go
// version tags up to the module's go version (go1.22 when the module needs
// Go 1.26) hold in every build.
func limitsBuilds(f *ast.File, goMinor int) bool {
	_, all, ok := tryTags(buildConstraints(f), goVersionHolds(goMinor))
	return !ok || !all
}

// goVersionHolds fixes, for tryTags, the Go version tags every build of a
// module with that go version meets, and the tag platformTags uses for
// "always".
func goVersionHolds(goMinor int) func(tag string) (value, fixed bool) {
	return func(tag string) (value, fixed bool) {
		if tag == "doppel.true" {
			return true, true
		}
		minor, isRelease := strings.CutPrefix(tag, "go1.")
		n, err := strconv.Atoi(minor)
		if isRelease && err == nil && n <= goMinor {
			return true, true
		}
		return false, false
	}
}

// needsIgnoreTag reports whether f is only built with the "ignore" tag,
// the convention for files that are never part of a build: whether no
// combination of its other tags satisfies its constraints.
func needsIgnoreTag(f *ast.File) bool {
	some, _, ok := tryTags(buildConstraints(f), func(tag string) (value, fixed bool) { return false, tag == "ignore" })
	return ok && !some
}

// tryTags evaluates build constraints, all of which must hold, with every
// combination of their tags, except that fixed can hold some tags at a
// value. It reports whether some combination meets them and whether all
// do. ok is false when there are too many tags to try every combination.
func tryTags(exprs []constraint.Expr, fixed func(tag string) (value, fixed bool)) (some, all, ok bool) {
	var free []string
	for _, expr := range exprs {
		expr.Eval(func(tag string) bool { // visits every tag: Eval doesn't short-circuit
			if _, isFixed := fixed(tag); !isFixed && !slices.Contains(free, tag) {
				free = append(free, tag)
			}
			return false
		})
	}
	if len(free) > 16 {
		return false, false, false
	}
	all = true
	for set := range 1 << len(free) {
		on := func(tag string) bool {
			if v, isFixed := fixed(tag); isFixed {
				return v
			}
			return set&(1<<slices.Index(free, tag)) != 0
		}
		if slices.ContainsFunc(exprs, func(e constraint.Expr) bool { return !e.Eval(on) }) {
			all = false
		} else {
			some = true
		}
	}
	return some, all, true
}

// goMinor returns the minor version of the go line in p's go.mod (26 for
// "go 1.26.0"), or 0 if it is unknown.
func goMinor(p *packages.Package) int {
	if p.Module == nil {
		return 0
	}
	parts := strings.Split(p.Module.GoVersion, ".")
	if len(parts) < 2 || parts[0] != "1" {
		return 0
	}
	n, _ := strconv.Atoi(parts[1])
	return n
}

// buildConstraints returns the //go:build and // +build lines of f, and the
// cgo tag if f imports "C". f must be parsed with its imports.
func buildConstraints(f *ast.File) []constraint.Expr {
	var exprs []constraint.Expr
	for _, imp := range f.Imports {
		if imp.Path.Value == `"C"` { // go build leaves cgo files out when cgo is disabled
			exprs = append(exprs, &constraint.TagExpr{Tag: "cgo"})
		}
	}
	for _, cg := range f.Comments {
		if cg.Pos() > f.Package {
			break
		}
		for _, c := range cg.List {
			if !constraint.IsGoBuild(c.Text) && !constraint.IsPlusBuild(c.Text) {
				continue
			}
			if expr, err := constraint.Parse(c.Text); err == nil {
				exprs = append(exprs, expr)
			} else {
				exprs = append(exprs, &constraint.TagExpr{Tag: "invalid"}) // still a constraint
			}
		}
	}
	return exprs
}

// interfacesIn returns the interfaces declared in f that are named in
// wanted or, unless byName, marked with the directive.
func interfacesIn(f *ast.File, wanted []string, byName bool) []string {
	var names []string
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, s := range gd.Specs {
			ts := s.(*ast.TypeSpec)
			if _, ok := ts.Type.(*ast.InterfaceType); !ok {
				continue
			}
			name := ts.Name.Name
			if byName {
				if slices.Contains(wanted, name) {
					names = append(names, name)
				}
				continue
			}
			doc := ts.Doc
			if doc == nil && len(gd.Specs) == 1 {
				doc = gd.Doc
			}
			if hasDirective(doc) {
				names = append(names, name)
			}
		}
	}
	return names
}

func hasDirective(doc *ast.CommentGroup) bool {
	if doc == nil {
		return false
	}
	for _, c := range doc.List {
		if strings.TrimSpace(c.Text) == Directive {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Model

// pkgNames are the names the generated file imports its fixed packages
// under: usually mock, time and testing, but an alias when the package
// already declares one of those names.
type pkgNames struct {
	Mock, Time, Testing string
}

type fileData struct {
	Package string
	Pkg     pkgNames
	Std     []importData // standard library imports
	Imports []importData // all other imports
	Mocks   []mockData
	// Registered are the mocks registered for injection: generic mocks are
	// left out, since only the user can choose their type arguments.
	Registered []mockData
}

type importData struct {
	Alias string // empty when it equals the path's last element
	Path  string
}

type mockData struct {
	Pkg        pkgNames
	Name       string   // MockOrderRepo
	SpyCtor    string   // NewSpyOrderRepo
	Lower      string   // mockOrderRepo
	Iface      string   // OrderRepo, or net/http.RoundTripper for another package's: for messages
	Ref        string   // the interface as written in the generated code: OrderRepo, http.RoundTripper
	Foreign    bool     // declared in another package
	TParams    string   // "[K comparable, V any]" or ""
	TArgs      string   // "[K, V]" or ""
	TNames     []string // the type parameters' names: K, V
	Self       string   // the mock type as used: "MockStore[K, V]"
	WhenName   string
	VerifyName string
	CallsName  string
	Methods    []methodData
}

type methodData struct {
	Name  string // Find
	TName string // Find, upper-cased for use in type names
	Field string // find
	// Generated type names, bare (for declarations) and as used, with the
	// mock's type arguments: MockOrderRepoFindArgs, mockOrderRepoFindRets,
	// MockOrderRepoFindCall.
	ArgsName, RetsName, CallName string
	Args, Rets, Call             string
	Params                       []paramData
	Results                      []string // result types
	Variadic                     bool
	// CtxField and CtxType are set when the first parameter is a
	// context.Context, so Delay can end when it is cancelled.
	CtxField string
	CtxType  string
	// ErrResult is the index of the error result returned on
	// cancellation, or -1.
	ErrResult int
}

type paramData struct {
	Name      string // name used in generated function signatures
	Orig      string // name as declared, for failure messages
	Field     string // exported field in the Args struct
	Type      string // as written in a signature: "string", "...any"
	FieldType string // as stored: "string", "[]any"
	Elem      string // element type, for variadic params
}

// ---------------------------------------------------------------------------
// Building the model

type builder struct {
	pkg     *types.Package
	imports map[string]string // path -> alias
	used    map[string]string // name -> import path, or declaredHere
}

// declaredHere marks, in builder.used, a name the package itself declares.
const declaredHere = "(declared in the package)"

func generatePackage(p *packages.Package, targets []target, output string) (File, error) {
	declared, registered, err := declaredNames(p, output)
	if err != nil {
		return File{}, err
	}
	b := &builder{pkg: p.Types, imports: map[string]string{}, used: map[string]string{}}
	for n := range declared {
		b.used[n] = declaredHere
	}
	importAs := func(name, path string) string {
		alias := name
		if b.used[alias] != "" {
			alias = uniqueName("doppel"+name, func(s string) bool { return b.used[s] != "" })
		}
		b.used[alias] = path
		b.imports[path] = alias
		return alias
	}
	pkg := pkgNames{
		Mock:    importAs("mock", mockImportPath),
		Time:    importAs("time", "time"),
		Testing: importAs("testing", "testing"),
	}

	data := fileData{Package: p.Name, Pkg: pkg}
	var errs []error // every interface that can't be mocked, reported together
	for _, tg := range targets {
		m, err := b.mock(tg)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.%s: %w", tg.pkg.Path(), tg.name, err))
			continue
		}
		m.Pkg = pkg
		data.Mocks = append(data.Mocks, m)
		if m.TParams == "" {
			data.Registered = append(data.Registered, m)
		}
	}
	if len(errs) > 0 {
		return File{}, errors.Join(errs...)
	}
	if err := checkGeneratedNames(p, data.Mocks, declared); err != nil {
		return File{}, err
	}
	if err := b.checkTypeParams(p, data.Mocks); err != nil {
		return File{}, err
	}
	for _, m := range data.Registered {
		if other, ok := registered[m.desc(p)]; ok {
			return File{}, fmt.Errorf("%s: already mocked for injection by %s; registering %s for it too "+
				"would make every test in the package panic: mock it in one file only", m.desc(p), other, m.Name)
		}
	}
	// Parameter names are chosen last, once every import name is known.
	for i := range data.Mocks {
		for j := range data.Mocks[i].Methods {
			b.nameParams(&data.Mocks[i].Methods[j], data.Mocks[i].TNames)
		}
	}

	for _, ip := range slices.Sorted(maps.Keys(b.imports)) {
		alias := b.imports[ip]
		if alias == path.Base(ip) {
			alias = ""
		}
		imp := importData{Alias: alias, Path: ip}
		if first, _, _ := strings.Cut(ip, "/"); strings.Contains(first, ".") {
			data.Imports = append(data.Imports, imp)
		} else {
			data.Std = append(data.Std, imp)
		}
	}

	var buf bytes.Buffer
	if err := fileTemplate.Execute(&buf, data); err != nil {
		return File{}, fmt.Errorf("render %s: %w", p.PkgPath, err)
	}
	src, err := format.Source(buf.Bytes())
	if err != nil {
		return File{}, fmt.Errorf("format generated code for %s: %w\n%s", p.PkgPath, err, buf.Bytes())
	}
	dir := p.Dir
	if dir == "" && len(p.GoFiles) > 0 {
		dir = filepath.Dir(p.GoFiles[0])
	}
	var mocks []string
	for _, m := range data.Mocks {
		mocks = append(mocks, m.Name)
	}
	return File{Path: filepath.Join(dir, output), Content: src, Mocks: mocks}, nil
}

func (b *builder) mock(tg target) (mockData, error) {
	name := tg.name
	foreign := tg.pkg.Path() != b.pkg.Path()
	obj, ok := tg.pkg.Scope().Lookup(name).(*types.TypeName)
	switch {
	case !ok && foreign:
		return mockData{}, fmt.Errorf("not found, or not a type")
	case !ok:
		return mockData{}, fmt.Errorf("not a type")
	case foreign && !obj.Exported():
		return mockData{}, fmt.Errorf("is unexported in package %s: it can't be used here", tg.pkg.Path())
	}
	if _, ok := obj.Type().(*types.Alias); ok {
		return mockData{}, fmt.Errorf(
			"is a type alias: mock the interface it refers to, or make it a defined type (type %s interface{...})",
			name,
		)
	}
	named, ok := obj.Type().(*types.Named)
	if !ok {
		return mockData{}, fmt.Errorf("not a named type")
	}
	iface, ok := named.Underlying().(*types.Interface)
	if !ok {
		return mockData{}, fmt.Errorf("not an interface")
	}
	if !iface.IsMethodSet() {
		return mockData{}, fmt.Errorf("is a type constraint, not a method set: it cannot be mocked")
	}
	if iface.NumMethods() == 0 {
		return mockData{}, fmt.Errorf("has no methods")
	}

	base := upperFirst(name)
	if tg.alias != "" {
		base = upperFirst(tg.alias)
	}
	m := mockData{
		Name:       "Mock" + base,
		SpyCtor:    "NewSpy" + base,
		Lower:      "mock" + base,
		Iface:      name,
		Ref:        name,
		Foreign:    foreign,
		WhenName:   "When",
		VerifyName: "Verify",
		CallsName:  "Calls",
	}
	if tps := named.TypeParams(); tps.Len() > 0 {
		var decl, args []string
		for tp := range tps.TypeParams() {
			if why := b.unusable(tp.Constraint(), map[types.Type]bool{}); why != "" {
				return mockData{}, fmt.Errorf(
					"type parameter %s %s, so it cannot be written here",
					tp.Obj().Name(),
					why,
				)
			}
			decl = append(decl, tp.Obj().Name()+" "+b.typeString(tp.Constraint()))
			args = append(args, tp.Obj().Name())
		}
		m.TNames = args
		m.TParams = "[" + strings.Join(decl, ", ") + "]"
		m.TArgs = "[" + strings.Join(args, ", ") + "]"
	}
	m.Self = m.Name + m.TArgs
	if foreign {
		m.Iface = tg.pkg.Path() + "." + name
		m.Ref = b.qualifier(tg.pkg) + "." + name
	}

	methodNames := map[string]bool{}
	for fn := range iface.Methods() {
		methodNames[fn.Name()] = true
	}
	for _, acc := range []*string{&m.WhenName, &m.VerifyName, &m.CallsName} {
		if methodNames[*acc] {
			*acc = "Doppel" + *acc
		}
	}

	tnames := map[string]string{}
	for fn := range iface.Methods() {
		tn := upperFirst(fn.Name())
		if other, ok := tnames[tn]; ok {
			return mockData{}, fmt.Errorf(
				"methods %s and %s would generate the same type names; rename one of them",
				other,
				fn.Name(),
			)
		}
		tnames[tn] = fn.Name()
	}

	fields := map[string]bool{}
	for fn := range iface.Methods() {
		if !fn.Exported() && fn.Pkg().Path() != b.pkg.Path() {
			return mockData{}, fmt.Errorf("method %s is unexported in package %s: it cannot be implemented here",
				fn.Name(), fn.Pkg().Path())
		}
		if why := b.unusable(fn.Signature(), map[types.Type]bool{}); why != "" {
			return mockData{}, fmt.Errorf("method %s %s, so it cannot be implemented here", fn.Name(), why)
		}
		md := b.method(fn)
		md.ArgsName = m.Name + md.TName + "Args"
		md.RetsName = m.Lower + md.TName + "Rets"
		md.CallName = m.Name + md.TName + "Call"
		md.Args, md.Rets, md.Call = md.ArgsName+m.TArgs, md.RetsName+m.TArgs, md.CallName+m.TArgs
		md.Field = uniqueName(lowerFirst(fn.Name()), func(s string) bool {
			return token.IsKeyword(s) || methodNames[s] || fields[s]
		})
		fields[md.Field] = true
		m.Methods = append(m.Methods, md)
	}

	// The When and Verify helpers get a Matching variant per method: make
	// sure those names don't collide with each other.
	helpers := map[string]bool{}
	for _, md := range m.Methods {
		for _, h := range []string{md.Name, md.Name + "Matching"} {
			if h == md.Name+"Matching" && len(md.Params) == 0 {
				continue
			}
			if helpers[h] {
				return mockData{}, fmt.Errorf(
					"methods %s and %sMatching would generate the same helper %s; rename one of them",
					strings.TrimSuffix(h, "Matching"),
					strings.TrimSuffix(h, "Matching"),
					h,
				)
			}
			helpers[h] = true
		}
	}
	return m, nil
}

func (b *builder) method(fn *types.Func) methodData {
	sig := fn.Signature()
	md := methodData{Name: fn.Name(), TName: upperFirst(fn.Name()), Variadic: sig.Variadic(), ErrResult: -1}
	fieldNames := map[string]bool{}
	for i := range sig.Params().Len() {
		v := sig.Params().At(i)
		p := paramData{Name: v.Name(), Orig: v.Name(), FieldType: b.typeString(v.Type())}
		if p.Orig == "" || p.Orig == "_" {
			p.Orig = fmt.Sprintf("p%d", i)
		}
		p.Type = p.FieldType
		if md.Variadic && i == sig.Params().Len()-1 {
			p.Elem = b.typeString(v.Type().(*types.Slice).Elem())
			p.Type = "..." + p.Elem
		}
		field := upperFirst(v.Name())
		if v.Name() == "" || v.Name() == "_" {
			field = fmt.Sprintf("P%d", i)
		}
		p.Field = uniqueName(field, func(s string) bool { return fieldNames[s] })
		fieldNames[p.Field] = true
		md.Params = append(md.Params, p)
	}
	for i := range sig.Results().Len() {
		md.Results = append(md.Results, b.typeString(sig.Results().At(i).Type()))
	}
	if sig.Params().Len() > 0 && isContext(sig.Params().At(0).Type()) {
		md.CtxField, md.CtxType = md.Params[0].Field, md.Params[0].FieldType
		if n := sig.Results().Len(); n > 0 && types.Identical(sig.Results().At(n-1).Type(), errorType) {
			md.ErrResult = n - 1
		}
	}
	return md
}

// unusable says why t can't be written in the package being generated, or
// returns "": it names an unexported type or struct field of another
// package, or a type from an internal package this one can't import.
func (b *builder) unusable(t types.Type, seen map[types.Type]bool) string {
	if seen[t] {
		return ""
	}
	seen[t] = true
	here := b.pkg.Path()
	named := func(obj *types.TypeName, args *types.TypeList) string {
		if p := obj.Pkg(); p != nil && p.Path() != here {
			switch {
			case !obj.Exported():
				return fmt.Sprintf("uses %s.%s, which is unexported", p.Path(), obj.Name())
			case !canImport(here, p.Path()):
				return fmt.Sprintf("uses %s.%s, from an internal package %s can't import", p.Path(), obj.Name(), here)
			}
		}
		for a := range args.Types() {
			if why := b.unusable(a, seen); why != "" {
				return why
			}
		}
		return ""
	}
	switch t := t.(type) {
	case *types.Named:
		return named(t.Obj(), t.TypeArgs())
	case *types.Alias:
		return named(t.Obj(), t.TypeArgs())
	case *types.Pointer:
		return b.unusable(t.Elem(), seen)
	case *types.Slice:
		return b.unusable(t.Elem(), seen)
	case *types.Array:
		return b.unusable(t.Elem(), seen)
	case *types.Chan:
		return b.unusable(t.Elem(), seen)
	case *types.Map:
		if why := b.unusable(t.Key(), seen); why != "" {
			return why
		}
		return b.unusable(t.Elem(), seen)
	case *types.Signature:
		for _, tuple := range []*types.Tuple{t.Params(), t.Results()} {
			for v := range tuple.Variables() {
				if why := b.unusable(v.Type(), seen); why != "" {
					return why
				}
			}
		}
	case *types.Struct:
		for f := range t.Fields() {
			if !f.Exported() && f.Pkg() != nil && f.Pkg().Path() != here {
				return fmt.Sprintf("uses a struct with field %s, unexported in %s", f.Name(), f.Pkg().Path())
			}
			if why := b.unusable(f.Type(), seen); why != "" {
				return why
			}
		}
	case *types.Interface:
		for i := range t.NumEmbeddeds() {
			if why := b.unusable(t.EmbeddedType(i), seen); why != "" {
				return why
			}
		}
		for fn := range t.Methods() {
			if !fn.Exported() && fn.Pkg() != nil && fn.Pkg().Path() != here {
				return fmt.Sprintf("uses an interface with method %s, unexported in %s", fn.Name(), fn.Pkg().Path())
			}
			if why := b.unusable(fn.Type(), seen); why != "" {
				return why
			}
		}
	case *types.Union:
		for term := range t.Terms() {
			if why := b.unusable(term.Type(), seen); why != "" {
				return why
			}
		}
	}
	return ""
}

var errorType = types.Universe.Lookup("error").Type()

func isContext(t types.Type) bool {
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "context" && n.Obj().Name() == "Context"
}

// reserved are identifiers the generated code uses inside mock methods:
// its own locals, and every built-in name (len, nil, any...), so a
// parameter never shadows one.
var reserved = func() map[string]bool {
	r := map[string]bool{
		"m": true, "w": true, "v": true, "c": true, "r": true, "a": true, "fn": true,
		"mock": true, "testing": true,
	}
	for _, name := range types.Universe.Names() {
		r[name] = true
	}
	return r
}()

// nameParams chooses the parameter names used in generated signatures,
// avoiding the mock's type parameters, imports and reserved names.
func (b *builder) nameParams(md *methodData, typeParams []string) {
	taken := map[string]bool{}
	for _, tp := range typeParams {
		taken[tp] = true
	}
	for i := range md.Params {
		p := &md.Params[i]
		name := p.Name
		if name == "" || name == "_" || reserved[name] || b.used[name] != "" || taken[name] {
			name = fmt.Sprintf("p%d", i)
		}
		name = uniqueName(name, func(s string) bool { return taken[s] || reserved[s] || b.used[s] != "" })
		taken[name] = true
		p.Name = name
	}
}

func (b *builder) typeString(t types.Type) string {
	return types.TypeString(t, b.qualifier)
}

func (b *builder) qualifier(p *types.Package) string {
	if p.Path() == b.pkg.Path() { // by path: other packages' types are loaded separately
		return ""
	}
	if alias, ok := b.imports[p.Path()]; ok { // including mock, time and testing
		return alias
	}
	alias := uniqueName(p.Name(), func(s string) bool { return b.used[s] != "" || reserved[s] })
	b.imports[p.Path()] = alias
	b.used[alias] = p.Path()
	return alias
}

// isResultVar reports whether name is one of the r0, r1... variables the
// generated code declares for results.
func isResultVar(name string) bool {
	digits, ok := strings.CutPrefix(name, "r")
	return ok && digits != "" && strings.Trim(digits, "0123456789") == ""
}

// templateLocals are the variables the generated code declares inside
// generic mocks' functions, where a type parameter of the same name would
// clash with them.
var templateLocals = map[string]bool{
	"t": true, "opts": true, "b": true, "m": true, "w": true, "v": true, "c": true,
	"a": true, "r": true, "fn": true, "d": true, "n": true, "err": true, "impl": true,
}

// checkTypeParams fails if a mock's type parameter is named like a variable,
// a built-in, a type or an import the generated code uses.
func (b *builder) checkTypeParams(p *packages.Package, mocks []mockData) error {
	for _, m := range mocks {
		typeNames := generatedNames(m)
		if !m.Foreign {
			typeNames = append(typeNames, m.Iface)
		}
		for _, tp := range m.TNames {
			what := ""
			switch {
			case templateLocals[tp], isResultVar(tp):
				what = "a variable"
			case types.Universe.Lookup(tp) != nil:
				what = "a built-in"
			case slices.Contains(typeNames, tp):
				what = "a type"
			case b.used[tp] != "" && b.used[tp] != declaredHere:
				what = "an import"
			default:
				continue
			}
			return fmt.Errorf("%s: type parameter %s has the same name as %s in the generated code; rename it",
				m.desc(p), tp, what)
		}
	}
	return nil
}

// desc names m's interface in messages: path.Name.
func (m mockData) desc(p *packages.Package) string {
	if m.Foreign {
		return m.Iface
	}
	return p.PkgPath + "." + m.Iface
}

// renameHint says how to give m's mock another name.
func (m mockData) renameHint() string {
	if m.Foreign {
		return "name the mock with -i " + m.Iface + "=OtherName"
	}
	return "the interface"
}

// generatedNames returns the top-level names the mock m declares.
func generatedNames(m mockData) []string {
	names := []string{m.Name, "New" + m.Name, m.SpyCtor, m.Name + "When", m.Name + "Verify", m.Name + "Calls"}
	for _, md := range m.Methods {
		names = append(names, md.ArgsName, md.RetsName, md.CallName)
	}
	return names
}

// checkGeneratedNames fails if two mocks would declare the same top-level
// name, or one would declare a name the package already has.
func checkGeneratedNames(p *packages.Package, mocks []mockData, declared map[string]string) error {
	owner := map[string]string{} // generated name -> interface
	for _, m := range mocks {
		for _, n := range generatedNames(m) {
			if where, ok := declared[n]; ok {
				if file, ok := strings.CutSuffix(where, generatedMark); ok {
					return fmt.Errorf("%s: its mock's name %s is already declared in %s, a generated file: "+
						"delete it, or generate %s into it again", m.desc(p), n, file, m.Iface)
				}
				return fmt.Errorf("%s: its mock's name %s is already declared in %s; rename it or %s",
					m.desc(p), n, where, m.renameHint())
			}
			if other, ok := owner[n]; ok && other != m.Iface {
				return fmt.Errorf("%s: interfaces %s and %s both generate %s; rename one of them, "+
					"or name its mock with -i %s=OtherName",
					p.PkgPath, other, m.Iface, n, m.Iface)
			}
			owner[n] = m.Iface
		}
	}
	return nil
}

// generatedMark ends the file name declaredNames gives for a name declared
// in a generated file.
const generatedMark = " (generated)"

// declaredNames returns the package-level names of p, with the base name of
// the file declaring each. It includes those declared in p's _test.go files
// (other than output), which share the generated file's scope, and in files
// the current build leaves out but others include: neither is part of p's
// type information.
func declaredNames(p *packages.Package, output string) (map[string]string, map[string]string, error) {
	names := map[string]string{}
	regs := map[string]string{} // interface (path.Name) -> "MockX in file", from other generated files
	for _, n := range p.Types.Scope().Names() {
		names[n] = "package " + p.Name
		if src := sourceFile(p, p.Types.Scope().Lookup(n).Pos()); src != "" {
			names[n] = filepath.Base(src) // cgo.go, not the build cache's copy of it
		}
	}
	files := slices.Concat(p.GoFiles, p.IgnoredFiles)
	if len(files) == 0 {
		return names, regs, nil
	}
	dir := filepath.Dir(files[0])
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("list test files of %s: %w", p.PkgPath, err)
	}
	// The package's test files, and the files the current build leaves out,
	// which other builds include.
	others := slices.Clone(p.IgnoredFiles)
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), "_test.go") && e.Name() != output {
			others = append(others, filepath.Join(dir, e.Name()))
		}
	}
	fset := token.NewFileSet()
	for _, name := range others {
		if filepath.Ext(name) != ".go" || filepath.Base(name) == output { // output is about to be replaced
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil || f.Name.Name != p.Name || needsIgnoreTag(f) {
			continue // broken, another package (an external test or a helper script), or never built
		}
		where := filepath.Base(name)
		if ast.IsGenerated(f) {
			where += generatedMark
			addRegistrations(regs, f, p.PkgPath, filepath.Base(name))
		}
		addTopLevelNames(names, f, where)
	}
	return names, regs, nil
}

// addRegistrations records the mock.Register[I](NewMockX) calls in f, a
// generated file, by I's path.Name: a test binary can register only one
// mock per interface, so another file must not register I again.
func addRegistrations(regs map[string]string, f *ast.File, pkgPath, file string) {
	imports := map[string]string{} // name in f -> import path
	for _, imp := range f.Imports {
		ip, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(ip) // generated files alias every import whose name differs
		if imp.Name != nil {
			name = imp.Name.Name
		}
		imports[name] = ip
	}
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			return true
		}
		idx, ok := call.Fun.(*ast.IndexExpr)
		if !ok {
			return true
		}
		if sel, ok := idx.X.(*ast.SelectorExpr); !ok || sel.Sel.Name != "Register" {
			return true
		}
		var iface string
		switch t := idx.Index.(type) {
		case *ast.Ident:
			iface = pkgPath + "." + t.Name
		case *ast.SelectorExpr:
			if x, ok := t.X.(*ast.Ident); ok && imports[x.Name] != "" {
				iface = imports[x.Name] + "." + t.Sel.Name
			}
		}
		if ctor, ok := call.Args[0].(*ast.Ident); ok && iface != "" {
			regs[iface] = strings.TrimPrefix(ctor.Name, "New") + " in " + file
		}
		return true
	})
}

// addTopLevelNames records the package-level names f declares, as declared
// in the file where.
func addTopLevelNames(names map[string]string, f *ast.File, where string) {
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				names[d.Name.Name] = where
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.TypeSpec:
					names[spec.Name.Name] = where
				case *ast.ValueSpec:
					for _, n := range spec.Names {
						names[n.Name] = where
					}
				}
			}
		}
	}
}

// ---------------------------------------------------------------------------
// Helpers

func uniqueName(base string, taken func(string) bool) string {
	if !taken(base) {
		return base
	}
	if !taken(base + "_") {
		return base + "_"
	}
	for i := 2; ; i++ {
		if s := base + strconv.Itoa(i); !taken(s) {
			return s
		}
	}
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

// ---------------------------------------------------------------------------
// Template helpers

var funcs = template.FuncMap{
	// sig renders "a string, opts ...Option".
	"sig": func(ps []paramData) string {
		parts := make([]string, len(ps))
		for i, p := range ps {
			parts[i] = p.Name + " " + p.Type
		}
		return strings.Join(parts, ", ")
	},
	// matchSig renders "a mock.Matcher[string], opts mock.Matcher[[]Option]",
	// with the name the mock package is imported under.
	"matchSig": func(mockPkg string, ps []paramData) string {
		parts := make([]string, len(ps))
		for i, p := range ps {
			parts[i] = p.Name + " " + mockPkg + ".Matcher[" + p.FieldType + "]"
		}
		return strings.Join(parts, ", ")
	},
	// results renders "", "error" or "(Order, error)".
	"results": func(rs []string) string {
		switch len(rs) {
		case 0:
			return ""
		case 1:
			return rs[0]
		}
		return "(" + strings.Join(rs, ", ") + ")"
	},
	// retParams renders "r0 Order, r1 error".
	"retParams": func(rs []string) string {
		parts := make([]string, len(rs))
		for i, r := range rs {
			parts[i] = fmt.Sprintf("r%d %s", i, r)
		}
		return strings.Join(parts, ", ")
	},
	// retVars renders "r0, r1".
	"retVars": func(rs []string) string {
		parts := make([]string, len(rs))
		for i := range rs {
			parts[i] = fmt.Sprintf("r%d", i)
		}
		return strings.Join(parts, ", ")
	},
	// retFields renders "r.R0, r.R1".
	"retFields": func(rs []string) string {
		parts := make([]string, len(rs))
		for i := range rs {
			parts[i] = fmt.Sprintf("r.R%d", i)
		}
		return strings.Join(parts, ", ")
	},
	// argsLit renders "OrderID: orderID, Opts: opts".
	"argsLit": func(ps []paramData) string {
		parts := make([]string, len(ps))
		for i, p := range ps {
			parts[i] = p.Field + ": " + p.Name
		}
		return strings.Join(parts, ", ")
	},
	// argsCall renders "a.OrderID, a.Opts..." to call a user function.
	"argsCall": func(ps []paramData, variadic bool) string {
		parts := make([]string, len(ps))
		for i, p := range ps {
			parts[i] = "a." + p.Field
		}
		s := strings.Join(parts, ", ")
		if variadic {
			s += "..."
		}
		return s
	},
	// flatten renders "a.OrderID, a.Opts".
	"flatten": func(ps []paramData) string {
		parts := make([]string, len(ps))
		for i, p := range ps {
			parts[i] = "a." + p.Field
		}
		return strings.Join(parts, ", ")
	},
	// paramNames renders `"orderID", "opts"` for failure messages.
	"paramNames": func(ps []paramData) string {
		parts := make([]string, len(ps))
		for i, p := range ps {
			parts[i] = strconv.Quote(p.Orig)
		}
		return strings.Join(parts, ", ")
	},
	// values renders "mock.Value(orderID), mock.Value(opts)".
	"values": func(mockPkg string, ps []paramData) string {
		parts := make([]string, len(ps))
		for i, p := range ps {
			parts[i] = mockPkg + ".Value(" + p.Name + ")"
		}
		return strings.Join(parts, ", ")
	},
	// argOfs renders "mock.ArgOf(orderID), mock.ArgOf(opts)".
	"argOfs": func(mockPkg string, ps []paramData) string {
		parts := make([]string, len(ps))
		for i, p := range ps {
			parts[i] = mockPkg + ".ArgOf(" + p.Name + ")"
		}
		return strings.Join(parts, ", ")
	},
	"last": func(ps []paramData) paramData { return ps[len(ps)-1] },
}
