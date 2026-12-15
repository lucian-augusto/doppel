# Changelog

All notable changes to doppel are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html). Until v1.0.0, minor
versions may contain breaking changes; they will be listed here.

## [Unreleased]

## [0.5.0] - 2026-12-15

Requires Go 1.26 or newer. **Breaking:** the deprecated matchers in package `mock` are
removed; see "Removed".

### Added

- **`match.CloseTo(x, delta)`** matches floating-point values within `delta` of `x`,
  like JUnit's `assertEquals(expected, actual, delta)` and testify's `InDelta`: in
  stubs, or in assertions with `assert.That(t, total, match.CloseTo(0.3, 1e-9))`.

### Changed

- **Mock failure messages say "actual" and "expected"**, like package `assert`, in
  that order: `arg 0 (orderID): actual "o-2", expected "o-1"`, `actual 0 calls,
  expected exactly 1 call`, `expected order:`. Tests that compare doppel's messages
  word for word need updating.
- **Generated files check the engine version they need.** Each one now has
  `const _ = mock.GeneratedCodeV1`: a file generated for an incompatible version of
  package `mock` fails to compile on that line, which says to regenerate, instead of
  somewhere inside. Files generated before keep compiling; regenerate to add the
  line. The types generated code uses, such as `mock.Method` and `mock.NewBase`, are
  documented as for generated code only: writing a mock by hand with them is not
  supported.

### Removed

- **The matchers in package `mock`**, such as `mock.Eq` and `mock.Any`, deprecated in
  v0.4.0. **This breaks code that still uses them:** replace `mock.` with `match.` and
  import `github.com/lucian-augusto/doppel/match`; the names and behaviour are the
  same. On v0.4.0, `go fix ./...` does most of it for you before you upgrade.
  `mock.Matcher` stays, as an alias of `match.Matcher`, so generated mocks keep
  compiling.

### Fixed

- **Long binary strings in failure messages are cut to the limit.** A failed
  `assert.Equal` cuts strings to 200 characters, but counted them before quoting, so
  binary data, whose bytes each show as an escape such as `\xff`, came out up to
  four times longer. Strings are now measured as they're shown.

## [0.4.0] - 2026-12-14

Requires Go 1.26 or newer.

### Added

- **Package `assert`**, for any value, mocked or not: `Equal`, `NotEqual`, `Same`,
  `NotSame`, `True`, `False`, `Nil`, `NotNil`, `Zero`, `NotZero`, `NoError`, `Error`,
  `ErrorIs`, `ErrorContains`, `ErrorAs`, `Len`, `Empty`, `NotEmpty`, `Contains`,
  `ContainsKey`, `ElementsMatch`, `Panics`, `PanicsWith`, `Eventually`, `Never` and
  `That`, which takes a matcher from package `match`. The value being checked comes
  first; a failed assertion stops the test and reports at its line. `Eventually` and
  `Never` wait with the `time` package, so they run instantly inside `clock.Test`.
  `Equal` compares like `match.Eq` and lists the paths that differ. `Len`, `Empty` and
  `NotEmpty` look inside interfaces, so they work on decoded JSON and
  `map[string]any`, where null is empty.
  `assert.All` checks several things at once, like JUnit's `assertAll`: inside it,
  assertions record their failures and go on, and the test stops at the end with all
  of them. A `t.Fatal` from anything else, such as a helper, still stops the block, and
  failures reported after it, such as a mock's unmet expectations at cleanup, still
  fail the test.
- **Package `match`.** The matchers moved from `mock` to their own package, so the
  assertions can share them: `match.Eq`, `match.HasPrefix`, `match.Between`
  and the rest, under the same names. `mock.Matcher` is now an alias of
  `match.Matcher`, so generated mocks keep compiling without regenerating them.
- **`match.Same(p)`** matches the pointer `p` itself, where `match.Eq(p)` matches any
  pointer to an equal value: JUnit's `assertSame` next to `assertEquals`, or
  Mockito's `same()` next to `eq()`.

### Changed

- **`Eq` and `Contains` use a type's `Equal` method.** A value whose type has a method
  `Equal(T) bool`, such as `time.Time` or `net.IP`, is compared with it, at every level
  of structs, slices and maps, unexported fields included. Two `time.Time` values for
  the same instant in different time zones now match, where `reflect.DeepEqual`, used
  until now, told them apart.

### Deprecated

- **The matchers in package `mock`**, such as `mock.Eq` and `mock.Any`, are aliases of
  those in package `match`, and will be removed in the next release. `go fix ./...`
  moves most calls and adds the import; it leaves calls whose type arguments are
  inferred, such as `mock.Eq("o-1")`, which you rename by hand: replace `mock.` with
  `match.` and import `github.com/lucian-augusto/doppel/match`.

### Fixed

- **Failure messages no longer panic on an error holding nil.** Describing an
  argument such as a nil `*MyError`, or a nil slice-based multi-error, passed as an
  `error` called its `Error` method, which could panic; it is now shown as
  `(*MyError)(nil)`. An `Error` method that panics is reported instead of crashing.
- **`doppel gen` finds the source of cgo files built with `-trimpath` in another
  checkout** ([#35]). The build cache shares the go tool's rewritten copies of cgo
  files between checkouts, and a copy still names the first checkout's file, so
  interfaces declared in cgo files were refused in the others.
- **`doppel gen -i` refuses interfaces of other packages that don't exist in every
  build** ([#27]): those declared in a file limited to some operating systems,
  architectures or build tags, whose mocks compiled where they were generated but
  not elsewhere. An interface declared in complementary files, so that every build
  has it, is still mocked, following the declaration of the platform you generate on.
- **Files that import "C" count as limited to cgo builds**, for the package's own
  interfaces too: an interface declared in one is refused, since its mock wouldn't
  compile with `CGO_ENABLED=0`.

## [0.3.0] - 2026-12-12

Requires Go 1.26 or newer.

### Added

- **Spies.** For every mocked interface, the generator writes a `NewSpyX`
  constructor next to `NewMockX`: a mock that wraps a real implementation. Calls a
  stub answers get the stub's answer; every other call goes to the real
  implementation, including calls matching a used-up stub, so a test can fail one
  call and let the retry work. All calls are recorded, so `Verify`, `InOrder` and
  `Calls()` see forwarded calls too. Unlike Mockito, a spy only sees calls made
  through it, not the real implementation's calls to its own methods. Regenerate
  your mocks to get the constructors. A type parameter named `impl` and a declared
  `NewSpyX` now clash with the generated code and are reported.
- **Mocks of other packages' interfaces.** `doppel gen -i net/http.RoundTripper`
  names an interface of another package by its import path, and writes its mock and
  spy constructor into the package being generated, registered for the original
  interface, so injection fills fields of that type. `-i Name=Other` names a mock
  `MockOther`, to resolve a name clash. Interfaces that can't be implemented outside
  their package (unexported methods, unexported types or types from an unimportable
  `internal` package in their methods, or declared in a program) are refused with
  the reason, and so is mocking an interface another generated file in the package
  already registers. Other packages are read for the platform you generate on:
  interfaces that exist only on some platforms aren't detected yet.

### Fixed

- **The generator reports every interface it can't mock**, not only the first, and
  refuses an interface whose methods use unexported types or types from an
  unimportable `internal` package of another package, including through an embedded
  interface, instead of writing code that doesn't compile.

## [0.2.0] - 2026-12-11

Requires Go 1.26 or newer.

### Added

- **Matchers** in the `mock` package:
  - strings: `HasPrefix`, `HasSuffix`, `ContainsSubstring`, `MatchesRegexp`
  - numbers and other ordered values: `GreaterThan`, `GreaterThanOrEqual`, `LessThan`,
    `LessThanOrEqual`, `Between` (both ends included)
  - collections: `HasLength`, and `Contains` for a slice holding an element
  - errors: `ErrorIs`, using `errors.Is`
  - combining matchers: `And`, `Or`

  Failure messages show them as written, such as `HasPrefix("order-")`.
- **`mock.RecordAsPassed()`**, a mock option that records arguments as passed,
  without copying them (see Changed).

### Changed

- **Breaking: calls are recorded with a copy of their slice and map arguments**
  ([#8]). If the code under test changes a slice or map after passing it,
  `Calls()`, captors, `Verify`, `InOrder` and failure messages now show what the
  call received, not the current contents. See "Recorded arguments" in the `mock`
  package documentation.
  - Stubs still see the arguments as passed, so `Do` answers can write into them.
  - The copy follows struct fields, arrays, interface values and elements. It
    doesn't follow pointers or set unexported fields.
  - Copies compare equal to the original with `Eq` and the exact forms. Tests that
    compare the **address** of a recorded slice or map with the original no longer
    match.
  - Changing an argument after the call returns no longer causes data-race reports
    inside doppel.
  - Every slice and map argument is now read during the call. A map that another
    goroutine writes while the call runs (a race in the code under test) may
    abort the test binary with "concurrent map iteration and map write", even when
    the stub matches it with `Any`.
  - `mock.RecordAsPassed()` restores the previous behaviour for one mock.

## [0.1.0] - 2026-12-10

The first release. Requires Go 1.26 or newer.

### Added

- **Mock generator** (`doppel gen`, run with `go tool doppel gen`): generates typed
  mocks for interfaces marked with `//doppel:mock` or named with `-i`, into
  `doppel_mocks_test.go` or another `_test.go` file named with `-o`. Handles generic interfaces, variadic methods, embedded
  interfaces (including ones from other packages), unnamed parameters and
  unexported interfaces. Reports an error, instead of generating mocks that don't
  compile everywhere, for interfaces declared in `_test.go` files, in files with an
  OS or architecture suffix (`repo_linux.go`), or behind a build constraint that some
  builds don't meet (`//go:build !purego`; `//go:build go1.22` is fine when the
  module's `go` line already meets it).
- **Mocks** (`mock` package): strict by default, with unexpected calls and unused
  stubs checked automatically when the test ends, or `mock.Lenient()`.
  - Stubbing with exact values or matchers (`Eq`, `Any`, `That`, `Not`), and answers
    set by `Return`, `Do`, `Times`, `Once`, `AnyTimes` and `Delay`.
  - Argument captors (`mock.Captor`).
  - Verification after the fact (`Verify`, with `Times`, `Once`, `Never`,
    `AtLeast` and `AtMost`), call order across mocks (`mock.InOrder`) and typed
    call history (`Calls`).
  - Failure messages that show the call, where it came from and the closest stub.
- **Injection**: `mock.Inject` creates a struct with a mock in every interface
  field, `mock.Setup` fills a test fixture, and `mock.Construct` calls a
  constructor with mocks for its interface parameters. `mock.Use` supplies real
  values and `mock.Get` retrieves a mock.
- **Time control** (`clock` package): `clock.Test` runs a test with fake time on
  top of `testing/synctest`, with `Set`, `Advance` and `Wait`. For code that can't
  run there, the `Clock` interface with `Real` and `Fake` implementations.
  `Delay` on mock stubs uses the fake time and ends early when the call's context
  is cancelled.

[Unreleased]: https://github.com/lucian-augusto/doppel/compare/v0.5.0...HEAD
[0.5.0]: https://github.com/lucian-augusto/doppel/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/lucian-augusto/doppel/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/lucian-augusto/doppel/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/lucian-augusto/doppel/compare/v0.1.0...v0.2.0
[#8]: https://github.com/lucian-augusto/doppel/issues/8
[#35]: https://github.com/lucian-augusto/doppel/issues/35
[#27]: https://github.com/lucian-augusto/doppel/issues/27
[0.1.0]: https://github.com/lucian-augusto/doppel/releases/tag/v0.1.0
