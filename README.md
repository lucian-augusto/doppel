# doppel

[![CI](https://github.com/lucian-augusto/doppel/actions/workflows/ci.yml/badge.svg)](https://github.com/lucian-augusto/doppel/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/lucian-augusto/doppel.svg)](https://pkg.go.dev/github.com/lucian-augusto/doppel)
[![Go Report Card](https://goreportcard.com/badge/github.com/lucian-augusto/doppel)](https://goreportcard.com/report/github.com/lucian-augusto/doppel)
[![Go version](https://img.shields.io/github/go-mod/go-version/lucian-augusto/doppel)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Test doubles, injection and time control for Go.**

doppel brings the conciseness of Mockito and JUnit to Go testing without giving up
type safety: mocks are generated as thin typed wrappers around a single generic core,
so wrong argument or return types are compile errors, not runtime surprises.

> Status: [v0.7.0](https://github.com/lucian-augusto/doppel/releases/tag/v0.7.0) is the latest release.
> Until v1.0 the API may still change; breaking changes are listed in the [CHANGELOG](CHANGELOG.md).

## Generating mocks

Add the generator as a tool in your module (Go 1.24+ tool directives):

```sh
go get -tool github.com/lucian-augusto/doppel/cmd/doppel
```

Mark the interfaces to mock and add a `go:generate` line:

```go
//go:generate go tool doppel gen

//doppel:mock
type OrderRepo interface {
	Find(orderID string) (Order, error)
	Save(order Order) error
}
```

`go generate ./...` writes `doppel_mocks_test.go` next to the interfaces: test-only,
in the same package. Or name interfaces explicitly with `doppel gen -i OrderRepo,PaymentGateway`.

Mark each interface with its own `//doppel:mock` line. A directive above a
`type (...)` group of several types applies to none of them.

The generator handles generic interfaces, variadic methods, embedded interfaces
(including ones from other packages, such as `io.Reader`) and unexported interfaces.
A few naming rules:

- `Calls()` returns each call's arguments as a struct, with one exported field per
  parameter: `Find(orderID string)` gives `OrderID`. Unnamed parameters are numbered
  `P0`, `P1`... and names that collide once capitalized get a suffix.
- If an interface has its own `When`, `Verify` or `Calls` method, the mock's accessor
  becomes `DoppelWhen()` and so on.
- Each interface gets two constructors: `NewMockX` for a mock and `NewSpyX` for a
  [spy](#spies) wrapping a real implementation.

Generated files are tied to the version of doppel that wrote them. Since `go tool`
runs the generator from the same module version as the library, they stay in step;
after upgrading doppel, run `go generate ./...` again. A file generated for an
incompatible version fails to compile on its `mock.GeneratedCodeV1` line, which says
so. Write mocks with the generator: the `mock` types they use internally are not
meant for hand-written mocks.

### Interfaces from other packages

Name an interface of another package (the standard library, a dependency, or another
package of your module) with its import path:

```go
//go:generate go tool doppel gen -o doppel_foreign_mocks_test.go -i net/http.RoundTripper,io.Writer
```

This writes `MockRoundTripper` and `MockWriter`, with their spy constructors, into your
package's test files: nothing is added to your package. They are registered for the
original interfaces, so `mock.Inject` and `mock.Construct` fill fields and parameters of
type `http.RoundTripper` with them.

- `-i` takes your package's own interfaces (`OrderRepo`) and other packages'
  (`net/http.RoundTripper`) in the same list. With `-i`, `//doppel:mock` directives are
  ignored, so use a second `go:generate` line and output file, as above, to keep them.
- If two mocks would get the same name, rename one with `=`:
  `-i io.Writer=IOWriter` gives `MockIOWriter` and `NewSpyIOWriter`.
- Mocks of other packages' interfaces are written into one package, so run it for a
  single package, not `./...`.
- Some interfaces can't be implemented outside their package, and are refused with
  the reason: those with unexported methods (such as `testing.TB`), those whose
  methods use unexported types, those using types from an `internal` package
  yours can't import, and those declared in a program (`package main`).
- An interface declared only for some operating systems, architectures or build tags
  (in a file like `x_linux.go`, behind a `//go:build` constraint, or in a file that
  imports "C") is refused too, since its mock would only compile there. One declared
  in complementary files, such as `x_linux.go` and `x_other.go` with
  `//go:build !linux`, exists in every build and is mocked. Its mock follows the
  declaration of the platform you generate on, so it compiles everywhere only if
  every file declares the same methods, as is usual.

Embedding the interface in one of yours also works, and gives a mock named after your
interface:

```go
//doppel:mock
type Transport interface{ http.RoundTripper }
```

Interfaces must be declared where every build of the package includes them, so the
generated mocks compile everywhere:

- in package code, not in a `_test.go` file;
- in a file without an OS or architecture suffix, like `repo_linux.go`;
- in a file without a build constraint that some builds don't meet. A Go version
  constraint your module's `go` line already meets, like `//go:build go1.22`, is fine.

The generator reports an error, naming the file, otherwise.

```go
func TestCheckout(t *testing.T) {
	repo := NewMockOrderRepo(t)
	pay := NewMockPaymentGateway(t)

	repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100}, nil)
	pay.When().ChargeMatching(match.Any[Payment]()).Return(ErrTransient).Times(2)
	pay.When().ChargeMatching(match.Any[Payment]()).Return(nil).Once()

	saved := mock.Captor[Order]()
	repo.When().SaveMatching(saved).Return(nil)

	if err := (Checkout{Repo: repo, Pay: pay}).Run("o-1"); err != nil {
		t.Fatal(err)
	}
	if saved.Last().Status != StatusPaid {
		t.Error("order not marked as paid")
	}
	// Expectations are verified automatically when the test ends.
}
```

Failures say what went wrong and where:

```
checkout.go:52: doppel: unexpected call to MockOrderRepo.Find("o-2")
        called from checkout.go:52
        closest stub (checkout_test.go:16): Find("o-1")
            arg 0 (orderID): actual "o-2", expected "o-1"
```

### Mocks for external test packages

Tests in an external test package (`package checkout_test`) can't use mocks generated
into `package checkout`. Generate theirs with `-package`:

```go
//go:generate go tool doppel gen -package checkout_test
```

They go to `doppel_external_mocks_test.go` unless `-o` says otherwise, next to the
package's own `doppel_mocks_test.go`; neither file is ever replaced by the other's.

The mocks refer to your package's types through an import (`checkout.OrderRepo`), so
interfaces that are unexported, or whose methods use unexported types, are refused.
`-package` takes your package's name (the default) or that name followed by `_test`.
`go generate` sets `$GOPACKAGE` to the name of the package holding the line, so
`-package ${GOPACKAGE}_test` in a file of the package itself, or `-package $GOPACKAGE`
in an external test file, gives the same line for every package; the generated file
records the name itself.
A test binary holds both packages' test files, and each registers its mocks for
`mock.Inject`, so an interface can be mocked in only one of them; generic interfaces,
which aren't registered, are the exception.

### Keeping mocks up to date

Generated mocks are ordinary files in your repository, like gomock's and mockery's:
Go has no way to build a mock while the tests run, as Mockito does. `go build` and
`go test` never touch them; `go generate ./...` rewrites them, and leaves unchanged
files alone. Each file records, on its second line, the command that wrote it:

```go
// Code generated by doppel gen. DO NOT EDIT.
// doppel gen -i net/http.RoundTripper -o doppel_foreign_mocks_test.go
```

- `doppel check [packages]` (`./...` for the whole module) writes nothing. It
  regenerates every generated file in memory with the command the file records, so
  it checks files from every `go:generate` line at once, run from any directory. It
  exits with status 1 if a file is out of date, if its command generates nothing
  anymore (its interfaces lost their `//doppel:mock` marker, say), if a package has
  marked interfaces but no file generated from them, or if a file comes from doppel
  v0.5.0 or earlier, which didn't record the command. In CI:

  ```sh
  go tool doppel check ./...
  ```

- `doppel clean [packages]` removes the files doppel generated in the packages'
  directories, whatever their `-o` name: it finds them by their first line. `-n` lists
  them without removing anything. `doppel gen` never removes files. Tests using the
  mocks don't compile until you run `go generate ./...` again, so use it to start
  over, after renaming an interface for example.
- After changing an `-o` name or removing a `go:generate` line, delete the file it
  wrote: `check` can't tell it apart from a current one, as its recorded command
  still works. It usually declares the same mocks as the new file, so the tests stop
  compiling until you do.
- To keep generated code out of your repository, add `doppel_mocks_test.go` (and any
  `-o` names) to `.gitignore` and run `go generate ./...` before `go test`, locally and
  in CI.

## Injecting mocks

Generated mocks register themselves, so doppel can wire them for you, like
Mockito's `@Mock` and `@InjectMocks`. Unexported fields work too.

```go
// Setup: declare the mocks and the subject; doppel creates and wires them.
type fixture struct {
	Repo *MockOrderRepo
	Pay  *MockPaymentGateway
	Svc  *Refunds // its repo and pay fields receive the mocks above
}

f := mock.Setup[fixture](t, mock.Use(logger)) // Use supplies real dependencies
f.Repo.When().Find("o-1").Return(order, nil)

// Construct: call your constructor with a mock for each interface parameter.
svc, mocks := mock.Construct[*Refunds](t, NewRefunds, mock.Use(logger))
repo := mock.Get[*MockOrderRepo](t, mocks)

// Inject: fill every interface field of a struct.
svc := mock.Inject[Checkout](t)
repo := mock.Get[*MockOrderRepo](t, svc.Repo)
```

Generic mocks need an explicit instantiation:
`mock.Register[Store[string, int]](NewMockStore[string, int])`.

### Table tests and fresh mocks per case

doppel has no `@BeforeEach` or `@ParameterizedTest`: Go's table tests already do
both. Mocks belong to the `t` they're created with, so creating them inside
`t.Run` gives every case its own, checked when that case ends:

```go
func TestRefund(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  Status
		refunds bool
		err     error
	}{
		{"paid order", StatusPaid, true, nil},
		{"pending order", StatusPending, false, ErrNotPaid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()                // optional: each case has its own mocks
			f := mock.Setup[fixture](t) // like @BeforeEach: new mocks, wired into f.Svc
			f.Repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100, Status: tc.status}, nil)
			if tc.refunds {
				f.Pay.When().Refund(Payment{OrderID: "o-1", Amount: 100}).Return(nil).Once()
				f.Repo.When().SaveMatching(match.Any[Order]()).Return(nil).Once()
			}
			assert.ErrorIs(t, f.Svc.Refund("o-1"), tc.err)
		}) // the case's stubs are checked here, and a failure names the case
	}
}
```

The full test is in [`examples/checkout`](examples/checkout/injection_test.go).

- **`@BeforeEach`:** create the fixture at the start of the case, as above.
- **`@AfterEach`:** `t.Cleanup(func() { ... })` inside the case. Registered after
  the fixture, it runs before the mocks' checks, since cleanups run last first.
- **`@ParameterizedTest`:** the table. A case is a struct, so every parameter is typed.
- **`@BeforeAll`:** create shared, read-only values before the loop. Don't share mocks
  between cases: their stubs and checks belong to one case.

## Controlling time

Inside `clock.Test` (built on `testing/synctest`) the time package itself is fake:
`time.Now`, `time.Sleep`, timers, tickers and context deadlines all use a clock that
jumps straight to the next event. Production code needs no changes, tests that "wait"
for hours finish instantly, and durations are exact.

```go
func TestRetry_BacksOffExponentially(t *testing.T) {
	clock.Test(t, func(t *testing.T) {
		f := NewMockFetcher(t)
		f.When().FetchMatching(anyCtx, match.Eq("/data")).Return(nil, ErrTemporary).Times(3)
		f.When().FetchMatching(anyCtx, match.Eq("/data")).Return([]byte("ok"), nil).Once()

		start := time.Now()
		Retry(t.Context(), f, "/data", 5) // sleeps 1s, 2s, 4s between tries
		if elapsed := time.Since(start); elapsed != 7*time.Second {
			t.Errorf("took %s", elapsed) // exact, and the test runs in microseconds
		}
	})
}
```

- `clock.Set(t, date)` jumps to a date (the bubble starts at 2000-01-01 UTC) and
  `clock.Advance(t, d)` moves forward, firing timers on the way.
- `.Delay(d)` makes a stub slow. When the method's first parameter is a
  `context.Context`, the delay ends early with the context's error, like a
  well-behaved implementation, so timeouts are easy to test.
- For code that can't run inside a bubble (real network I/O, other processes), inject a
  `clock.Clock`: `clock.Real()` in production, `clock.NewFake(t, start)` in tests, with
  `Advance`, `Set` and `BlockUntil`. Take context deadlines from it too, with
  `c.WithTimeout(ctx, d)` instead of `context.WithTimeout(ctx, d)`, so they expire on
  `Advance`. Such a context still reports its `Deadline()` in real time (the fake time
  left, counted from its creation or the last `Advance`), as `net` and `net/http` expect, so
  real I/O under it works. To compare a deadline with `c.Now()`, read it with
  `c.Deadline(ctx)`, which gives it in the clock's time: compare `ctx.Deadline()` with
  `time.Now`, and `c.Deadline(ctx)` with `c.Now()`.

See [`examples/backoff`](examples/backoff) for retries, timeouts, dates and an expiring cache.

## Assertions

Package `assert` checks any value, mocked or not. The value being checked comes
first, then what it should be; a failed assertion stops the test, like `t.Fatal`.

```go
func TestCheckout(t *testing.T) {
	order, err := svc.Checkout("o-1")
	assert.NoError(t, err)
	assert.Equal(t, order.Total, 150)
	assert.True(t, order.Paid)
	assert.That(t, order.ID, match.HasPrefix("o-")) // the same matchers as stubs
}
```

A failure names the paths that differ, at the assertion's line:

```
checkout_test.go:14: assert.Equal: values differ at 2 paths
    .Name: actual "biling", expected "billing"
    .Ports[1]: actual 9091, expected 9090
```

- Values: `Equal`, `NotEqual`, `True`, `False`, `Nil`, `NotNil`, `Zero`, `NotZero`.
  `Equal` takes two values of the same type, and uses a type's `Equal` method where it
  has one, so two `time.Time` values for the same instant are equal.
- Identity: `Same` and `NotSame` check that two pointers point to the same object,
  like JUnit's `assertSame`, where `Equal` compares the values they point to.
- Errors: `NoError`, `Error`, `ErrorIs`, `ErrorContains`, and `ErrorAs`, which returns
  the typed error. `Nil` and `NoError` explain an interface holding a nil pointer,
  which is not nil in Go.
- Collections: `HasLength`, `Empty`, `NotEmpty`, `Contains`, `ContainsKey`, and
  `ElementsMatch`, which ignores order and lists what's missing and what's unexpected.
- Panics: `Panics`, which returns the panic's value, and `PanicsWith(t, f, matcher)`.
- Background work: `Eventually(t, cond, timeout)` checks that a condition becomes true
  in time, and `Never(t, cond, duration)` that it stays false. They check every 10ms
  and wait with the `time` package, so inside `clock.Test` they take no real time, as
  long as the work they wait for blocks on timers or channels, not real I/O.
- Floats: `That(t, total, match.CloseTo(0.3, 1e-9))` allows for rounding, where
  `Equal` would fail on `0.1 + 0.2`.
- Anything else: `That(t, value, matcher)` with a matcher from package `match`.

To see every failure at once instead of stopping at the first, group the checks
in `assert.All`, like JUnit's `assertAll`:

```go
assert.All(t, func(t testing.TB) {
	assert.Equal(t, resp.StatusCode, 200)
	assert.That(t, body, match.ContainsSubstring(`"ok":true`))
	assert.ElementsMatch(t, tags, []string{"a", "b"})
})
```

```
api_test.go:18: assert.All: 2 assertions failed
    api_test.go:19: assert.Equal: actual 404, expected 200
    api_test.go:21: assert.ElementsMatch: elements differ
        missing: "b"
        unexpected: "c"
```

Only the assertions go on: a `t.Fatal` from anything else, such as your own helper
or a mock that can't be set up, still stops the block, since the lines after it
can't work.

## Features

- **Strict by default**: unexpected calls and unused stubs fail the test.
  `mock.Lenient()` gives Mockito-style zero-value answers instead.
- **Exact values or matchers**: `When().Find("o-1")` or
  `When().FindMatching(match.HasPrefix("order-"))`. Package `match` has matchers for
  equal values (`Eq`) and the very same pointer (`Same`), strings (`HasPrefix`,
  `ContainsSubstring`, `MatchesRegexp`...), ordered values (`GreaterThan`, `Between`...),
  collections (`HasLength`, `Contains`), errors (`ErrorIs`), and `That` for anything else,
  combined with `And`, `Or` and `Not`. `Eq` uses a type's `Equal` method where it has one,
  so two `time.Time` values for the same instant match. The string matchers also take
  string types of your own: `match.HasPrefix[OrderID]("o-")`.
- **Context propagation**: with `ctx := match.Context(t)`, the matcher
  `match.DerivedFrom(ctx)` accepts only contexts built from `ctx`, so a test fails when
  the code passes `context.Background()` instead of its caller's context.
- **Sequential and dynamic answers**: `Times`, `Once`, `AnyTimes`, `Do`.
- **Argument captors**: `mock.Captor[T]()`.
- **Verification after the fact**: `Verify().Save(...).Never()`, `Times`,
  `AtLeast`, `AtMost`, and `mock.InOrder` across mocks.
- **Typed call history**: `repo.Calls().Find()`.
- **Spies**: `NewSpyOrderRepo(t, realRepo)` wraps a real implementation, answering
  the calls you stub and forwarding the rest. See [Spies](#spies).
- **Arguments recorded as they were called**: if code reuses a slice or map after
  passing it, `Calls()`, captors, `Verify` and failure messages still show what the
  call received. See [Recorded arguments](#recorded-arguments).
- **Concurrency-safe**, tested with `-race`.

## Spies

A spy wraps a real implementation, such as an in-memory repository. Calls you stub get
the stub's answer, and every other call goes to the real object:

```go
repo := NewSpyOrderRepo(t, memRepo)
repo.When().Save(order).Return(errTimeout).Once()

err := checkout.Pay("o-1") // the first Save fails, the retry reaches memRepo
repo.Verify().Save(order).Times(2)
```

- **Used-up stubs fall back to the real implementation**, as in the retry above.
- **All calls are recorded**, stubbed or forwarded, so `Verify`, `InOrder` and `Calls()`
  work on real traffic too.
- **Calls without a stub are never unexpected.** Stubs must still be used, unless they
  use `AnyTimes()` or the spy is `mock.Lenient()`.
- **Only calls made through the spy are seen.** Unlike in Mockito, when the real object
  calls one of its own methods, the call goes to the real object directly: Go has no
  way to route it through the spy.
- **Injection** creates plain mocks: pass a spy with `mock.Use(spy)`.

## Recorded arguments

Go code often reuses a buffer, or appends to a slice it already passed:

```go
buf := make([]byte, 0, 64)
for _, o := range orders {
	buf = append(buf[:0], o.ID...)
	store.Save(buf) // buf is overwritten on the next iteration
}
```

A mock that keeps the slice as passed would show the last contents for
every call. doppel copies the slices and maps in a call's arguments when
it records the call, so `Calls()`, captors, `Verify` and failure messages
show each call as it was made.

What to know:

- **During the call, stubs see the arguments as passed.** A `Do` answer can
  still fill the caller's buffer, as an `io.Reader` does.
- **Copies are equal, not identical.** `Eq` and the exact forms compare
  contents, so they match. A test comparing addresses (`&got[0] == &buf[0]`)
  doesn't.
- **Not copied:** what pointers point to (a `*Order` changed later shows the
  change), unexported struct fields (such as the data inside a `bytes.Buffer`),
  channels and funcs.
- **Cost:** arguments without slices, maps or interfaces are never copied. A
  context or error costs under 0.1µs per call. Slices and maps cost copying
  them, and the copies are kept until the test ends.
- **Opting out:** for a mock that receives large buffers in many calls,
  `NewMockStore(t, mock.RecordAsPassed())` records them as passed, as Mockito
  does: the record then shows their current contents.

The [package documentation](https://pkg.go.dev/github.com/lucian-augusto/doppel/mock#hdr-Recorded_arguments)
has the full rules.

## Compatibility

From v1.0.0, doppel follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html):
a v1.x release doesn't break code that compiled and passed with an earlier v1 release.
The promise covers:

- the exported API of `mock`, `match`, `assert` and `clock`, except the engine names
  below;
- the API of generated mocks: constructors, `When`, `Verify`, `Calls`, the `...Matching`
  methods, and the methods of the stubs they return. A file regenerated with a later
  v1 release keeps all of it, though it may add to it;
- the `doppel` command's subcommands and flags, and the commands recorded in generated
  files, so `doppel check` can still regenerate files written by earlier v1 releases.

It doesn't cover:

- the engine behind generated mocks: `Base`, `Method`, `Call`, `ArgMatcher`, `NewBase`,
  `NewMethod`, `ArgOf` and `Value` in `mock`. Tests don't use them, and they are versioned
  separately, by `mock.GeneratedCodeV1`: a minor release may change them, and then old
  generated files fail to compile on that line until you run `go generate ./...`;
- the contents of generated files beyond their API;
- the wording of failure messages and of the `doppel` command's output;
- `internal/`, `examples/` and `testdata/`.

Fixing a bug may change behaviour that matched the bug; such fixes are listed in the
[CHANGELOG](CHANGELOG.md).

doppel supports the Go releases that the Go team supports: the two most recent.
`go.mod` states the oldest it builds with. Requiring a newer Go once an older one is no
longer supported happens in a minor release, not a major one.

## Roadmap

1. ~~Generic mock core~~
2. ~~`doppel gen`: mock generator~~
3. ~~Injection: `mock.Inject[T]`, `mock.Setup[Fixture]`, `mock.Construct`~~
4. ~~`clock`: freeze and advance time on top of `testing/synctest`, time-aware stubs~~
5. ~~v0.1 release~~: [v0.1.0](https://github.com/lucian-augusto/doppel/releases/tag/v0.1.0)
6. ~~v0.2: more matchers, arguments recorded as called~~: [v0.2.0](https://github.com/lucian-augusto/doppel/releases/tag/v0.2.0)
7. ~~v0.3: spies, mocks of other packages' interfaces~~: [v0.3.0](https://github.com/lucian-augusto/doppel/releases/tag/v0.3.0)
8. ~~v0.4: assertions (`assert`), matchers in their own package (`match`)~~: [v0.4.0](https://github.com/lucian-augusto/doppel/releases/tag/v0.4.0)
9. ~~v0.5: cleanup towards v1.0, versioned generated code, `match.CloseTo`~~: [v0.5.0](https://github.com/lucian-augusto/doppel/releases/tag/v0.5.0)
10. ~~v0.6: `doppel check` and `doppel clean`, context deadlines on `clock.Clock`, API review~~: [v0.6.0](https://github.com/lucian-augusto/doppel/releases/tag/v0.6.0)
11. ~~v0.7: examples on pkg.go.dev, `doppel gen -package`, `match.DerivedFrom`~~: [v0.7.0](https://github.com/lucian-augusto/doppel/releases/tag/v0.7.0)

What comes next is tracked in the [issues](https://github.com/lucian-augusto/doppel/issues).

Requires Go 1.26 or newer. See [`examples/checkout`](examples/checkout) for a full example.
Coming from gomock or testify? See [the comparison](docs/coming-from-gomock-and-testify.md).
Changes between versions are listed in the [CHANGELOG](CHANGELOG.md).

## License

MIT. See [LICENSE](LICENSE).
