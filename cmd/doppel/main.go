// Command doppel generates typed, strict mocks for Go interfaces.
//
// Usage:
//
//	doppel gen [-i Iface1,path/to/pkg.Iface2] [-o file_test.go] [packages]
//
// With no -i, every interface whose doc comment contains //doppel:mock is
// mocked. -i names the interfaces instead: Name for one of the package's
// own, path/to/pkg.Name for one of another package (such as
// net/http.RoundTripper), whose mock is written into the one package given.
// Name=Other names the mock MockOther instead of MockName.
//
// Mocks for each package are written to doppel_mocks_test.go in that
// package's directory. Typical use, after `go get -tool
// github.com/lucian-augusto/doppel/cmd/doppel`:
//
//	//go:generate go tool doppel gen
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/lucian-augusto/doppel/internal/gen"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "gen" {
		fmt.Fprintln(stderr, "usage: doppel gen [-i Iface1,path/to/pkg.Iface2] [-o file_test.go] [packages]")
		return 2
	}
	fs := flag.NewFlagSet("doppel gen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ifaces := fs.String("i", "", "comma-separated interfaces to mock: Name, or path/to/pkg.Name for another "+
		"package's; Name=Other renames the mock (default: those marked "+gen.Directive+")")
	out := fs.String("o", gen.DefaultOutput, "_test.go file name written in each package's directory")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	cfg := gen.Config{Patterns: fs.Args(), Output: *out}
	if *ifaces != "" {
		for _, n := range strings.Split(*ifaces, ",") {
			if n = strings.TrimSpace(n); n != "" {
				cfg.Interfaces = append(cfg.Interfaces, n)
			}
		}
	}

	files, err := gen.Generate(cfg)
	if err != nil {
		for line := range strings.Lines(err.Error()) { // one line per problem
			fmt.Fprint(stderr, "doppel: ", line)
		}
		fmt.Fprintln(stderr)
		return 1
	}
	wd, _ := os.Getwd()
	for _, f := range files {
		name := f.Path
		if rel, err := filepath.Rel(wd, f.Path); err == nil {
			name = rel
		}
		if old, err := os.ReadFile(f.Path); err == nil && bytes.Equal(old, f.Content) {
			fmt.Fprintf(stdout, "doppel: %s is up to date (%s)\n", name, strings.Join(f.Mocks, ", "))
			continue
		}
		if err := os.WriteFile(f.Path, f.Content, 0o644); err != nil {
			fmt.Fprintln(stderr, "doppel:", err)
			return 1
		}
		fmt.Fprintf(stdout, "doppel: wrote %s (%s)\n", name, strings.Join(f.Mocks, ", "))
	}
	return 0
}
