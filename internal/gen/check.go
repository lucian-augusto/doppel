package gen

import (
	"bytes"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ErrNothingToMock is returned by Generate when the packages have no
// interfaces to mock.
var ErrNothingToMock = errors.New("no interfaces to mock")

// Command returns cfg as a doppel gen command, as recorded on the line after
// Header: doppel gen followed by -i, -o and -package when they aren't the
// defaults. The default -o depends on -package (see Config.Output).
// Patterns and Dir are left out. Generate records, in each package's file,
// the command that generates that file in the package's directory: its -i
// lists only the names found in that package.
func Command(cfg Config) string {
	cmd := "doppel gen"
	if names := interfaceNames(cfg.Interfaces); len(names) > 0 {
		cmd += " -i " + quoteArg(strings.Join(names, ","))
	}
	if cfg.Output != "" && cfg.Output != defaultOutput(cfg.Package) {
		cmd += " -o " + quoteArg(cfg.Output)
	}
	if cfg.Package != "" {
		cmd += " -package " + quoteArg(cfg.Package)
	}
	return cmd
}

// interfaceNames returns names trimmed, without empty ones.
func interfaceNames(names []string) []string {
	var out []string
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// quoteArg quotes s, Go style, if it wouldn't read back as one argument.
func quoteArg(s string) string {
	if s == "" || strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == '"' || r == '\\' || r > '~' }) {
		return strconv.Quote(s)
	}
	return s
}

// Recorded returns the configuration recorded in a generated file: its
// Interfaces, Output and Package, for the package in the file's directory.
// ok is false if src doesn't record one, as in files from doppel v0.5.0 and
// earlier.
func Recorded(src []byte) (cfg Config, ok bool, err error) {
	lines := strings.Split(string(src), "\n")
	i := slices.IndexFunc(lines, func(l string) bool { return strings.TrimRight(l, "\r") == Header })
	if i < 0 || i+1 == len(lines) {
		return Config{}, false, nil
	}
	rest, ok := strings.CutPrefix(strings.TrimRight(lines[i+1], "\r"), "// doppel gen")
	if !ok || (rest != "" && rest[0] != ' ') {
		return Config{}, false, nil
	}
	args, err := splitArgs(rest)
	if err != nil {
		return Config{}, false, err
	}
	for len(args) > 0 {
		if len(args) == 1 {
			return Config{}, false, fmt.Errorf("recorded command: %s needs a value", args[0])
		}
		switch args[0] {
		case "-i":
			cfg.Interfaces = interfaceNames(strings.Split(args[1], ","))
		case "-o":
			cfg.Output = args[1]
		case "-package":
			cfg.Package = args[1]
		default:
			return Config{}, false, fmt.Errorf("recorded command: unknown flag %s", args[0])
		}
		args = args[2:]
	}
	if cfg.Output == "" {
		cfg.Output = defaultOutput(cfg.Package)
	}
	return cfg, true, nil
}

// splitArgs splits s at spaces, reading quoted arguments as quoteArg writes
// them.
func splitArgs(s string) ([]string, error) {
	var args []string
	for {
		s = strings.TrimLeft(s, " ")
		if s == "" {
			return args, nil
		}
		if s[0] != '"' {
			arg, rest, _ := strings.Cut(s, " ")
			args, s = append(args, arg), rest
			continue
		}
		quoted, err := strconv.QuotedPrefix(s)
		if err != nil {
			return nil, fmt.Errorf("recorded command: %w", err)
		}
		arg, _ := strconv.Unquote(quoted)
		args, s = append(args, arg), s[len(quoted):]
	}
}

// Status is what Check found for one file.
type Status int

// The statuses Check reports.
const (
	UpToDate   Status = iota // regenerating it gives the same content
	OutOfDate                // regenerating it gives different content
	Empty                    // its recorded command generates nothing anymore
	Unrecorded               // it doesn't record its command: written by doppel v0.5.0 or earlier
	Missing                  // a package has marked interfaces but no file generated from them
	Failed                   // regenerating it fails; Err says why
)

// Result is the state of one generated file.
type Result struct {
	Path   string
	Status Status
	Mocks  []string // the mocks the file holds once regenerated
	// Interfaces are, for Missing, the marked interfaces that no generated
	// file covers. Path is then the package's directory.
	Interfaces []string
	Err        error // for Failed
}

// Check compares the generated files in the directories of the packages that
// patterns match with what their recorded commands generate now, without
// writing anything. It also reports, as Missing, each package with interfaces
// marked //doppel:mock that no generated file covers. Results are sorted by
// path. Problems with one file or package are reported in its Result; the
// error is for patterns that can't be loaded.
func Check(dir string, patterns []string) ([]Result, error) {
	dirs, err := loadDirs(dir, patterns)
	if err != nil {
		return nil, err
	}
	var results []Result
	type group struct {
		cfg   Config
		paths []string
	}
	groups := map[string]*group{} // by recorded command
	var order []string
	// What the recorded files of each directory cover: every marked interface
	// (a file generated from the markers, or one whose command is unknown and
	// may be), or the interfaces named with -i.
	coversAll := map[string]bool{}
	covered := map[string]map[string]bool{}
	for d := range dirs {
		covered[d] = map[string]bool{}
		paths, err := generatedIn(d)
		if err != nil {
			results = append(results, Result{Path: d, Status: Failed, Err: err})
			coversAll[d] = true
			continue
		}
		for _, path := range paths {
			cfg, ok, err := recordedIn(path)
			switch {
			case err != nil:
				coversAll[d] = true
				results = append(results, Result{Path: path, Status: Failed, Err: err})
				continue
			case !ok:
				coversAll[d] = true
				results = append(results, Result{Path: path, Status: Unrecorded})
				continue
			case len(cfg.Interfaces) == 0:
				coversAll[d] = true
			}
			specs, err := parseInterfaces(cfg.Interfaces)
			for _, sp := range specs {
				if sp.Path == "" {
					covered[d][sp.Name] = true
				}
			}
			// Mocks of other packages' interfaces are written into exactly one
			// package, so each such file is regenerated on its own.
			key := Command(cfg)
			if err != nil || slices.ContainsFunc(specs, func(sp ifaceSpec) bool { return sp.Path != "" }) {
				key += "\x00" + d
			}
			g := groups[key]
			if g == nil {
				g = &group{cfg: cfg}
				groups[key] = g
				order = append(order, key)
			}
			g.paths = append(g.paths, path)
		}
	}
	slices.Sort(order) // map iteration put them in random order
	for _, key := range order {
		g := groups[key]
		results = append(results, regenerate(dir, g.cfg, g.paths)...)
	}

	for d, goFiles := range dirs {
		if coversAll[d] {
			continue
		}
		marked, err := markedIn(goFiles)
		if err != nil {
			results = append(results, Result{Path: d, Status: Failed, Err: err})
			continue
		}
		var uncovered []string
		for _, name := range marked {
			if !covered[d][name] {
				uncovered = append(uncovered, name)
			}
		}
		if len(uncovered) > 0 {
			results = append(results, Result{Path: d, Status: Missing, Interfaces: uncovered})
		}
	}
	slices.SortFunc(results, func(a, b Result) int { return strings.Compare(a.Path, b.Path) })
	return results, nil
}

// regenerate checks paths, generated files of different packages, against
// what cfg generates for their packages. Generate fails as a whole when one
// package fails, so then each package is regenerated on its own: each file
// gets its own status, and only its own error.
func regenerate(dir string, cfg Config, paths []string) []Result {
	cfg.Dir = dir
	cfg.Patterns = nil
	for _, p := range paths {
		cfg.Patterns = append(cfg.Patterns, filepath.Dir(p))
	}
	files, err := Generate(cfg)
	if err != nil && !errors.Is(err, ErrNothingToMock) {
		if len(paths) == 1 {
			return []Result{{Path: paths[0], Status: Failed, Err: err}}
		}
		var results []Result
		for _, p := range paths {
			results = append(results, regenerate(dir, cfg, []string{p})...)
		}
		return results
	}
	byPath := map[string]File{}
	for _, f := range files {
		byPath[f.Path] = f
	}
	var results []Result
	for _, p := range paths {
		f, ok := byPath[p]
		if !ok {
			results = append(results, Result{Path: p, Status: Empty})
			continue
		}
		src, err := os.ReadFile(p)
		if err != nil {
			results = append(results, Result{Path: p, Status: Failed, Err: err})
			continue
		}
		r := Result{Path: p, Status: UpToDate, Mocks: f.Mocks}
		if !SameContent(src, f.Content) {
			r.Status = OutOfDate
		}
		results = append(results, r)
	}
	return results
}

// SameContent reports whether onDisk, a file as read, holds generated
// content. Line endings don't count: a checkout with Git's core.autocrlf
// turns the generated \n into \r\n.
func SameContent(onDisk, generated []byte) bool {
	return bytes.Equal(bytes.ReplaceAll(onDisk, []byte("\r\n"), []byte("\n")), generated)
}

// recordedIn returns the configuration recorded in the file at path.
func recordedIn(path string) (Config, bool, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return Config{}, false, err
	}
	return Recorded(src)
}

// markedIn returns the interfaces marked with the directive in files, read
// without type-checking.
func markedIn(files []string) ([]string, error) {
	var names []string
	for _, path := range files {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		names = append(names, interfacesIn(f, nil, false)...)
	}
	return names, nil
}
