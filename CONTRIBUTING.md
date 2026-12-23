# Contributing to doppel

## Reporting bugs and suggesting features

Open an [issue](https://github.com/lucian-augusto/doppel/issues/new/choose) with the bug
report or feature request form. For a bug, the smallest interface and test that still
fail, with the doppel and Go versions, are the fastest way to a fix.

## Setup

Tool versions are pinned in `.tool-versions`. With [asdf](https://asdf-vm.com):

```sh
asdf plugin add golang
asdf plugin add golangci-lint
asdf install
```

## Before you push

```sh
go generate ./...        # regenerate mocks after changing an interface or the generator
golangci-lint fmt        # format
golangci-lint run        # lint
go test -race ./...      # test
```

CI runs the linters, `govulncheck` and the tests with `-race`: on Linux and Windows with the minimum and
latest Go versions. macOS runners are scarce, so `main` is also tested on macOS, with the latest Go,
after every merge, but pull requests aren't. To test a branch on macOS before merging, when a change
depends on the platform, run the workflow by hand: `gh workflow run ci.yml --ref <branch>`.
That run reports its own `ci` on the branch's last commit, and merging requires the latest `ci`:
if its macOS job is cancelled without a runner, re-run the pull request's checks to clear it.
Merging into `main` requires its final `ci` check, which passes only if every other job
passed. Changes that only touch Markdown files or `LICENSE` skip the lint and test jobs,
and `ci` still reports a result for them.

A separate `go-next` workflow runs weekly on the next Go release while it is a release
candidate, so a change that breaks doppel shows up before the release. It isn't
required for merging. Run it by hand from the Actions tab, optionally with a specific
Go version.

Dependabot opens weekly PRs to update the Go dependencies and the GitHub Actions.
golangci-lint isn't covered: update its version in `.tool-versions` and
`.github/workflows/ci.yml` together.
A test also fails if a checked-in generated file is out of date.

## Code style

- **Lines are at most 120 characters.** `golangci-lint fmt` wraps long lines for you.
- **When a signature or call doesn't fit, put one parameter or argument per line**,
  with a trailing comma:

  ```go
  func Construct[T any](
  	t testing.TB,
  	ctor any,
  	opts ...Option,
  ) (T, *Mocks) {
  ```

  If it fits in 120 characters, keep it on one line.
- **Long string literals** can't be wrapped automatically: split them with `+` at a
  natural break, such as after a `\n`.
- Don't shadow builtins (`min`, `max`, `len`, `error`...), and check or explicitly
  discard (`_ =`) every error.
- A `//nolint` directive must name the linter and say why.
- Generated files (`doppel_mocks_test.go`) are never edited by hand.

## Commits and pull requests

- Work on a branch and open a pull request against `main`.
- Keep commits small and focused. Each commit should build and pass the linters and
  tests on its own.
- Write commit subjects in the imperative mood: "Add mock.Setup", not "Added mock.Setup".
