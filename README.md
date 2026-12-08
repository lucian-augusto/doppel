# doppel

**Test doubles, injection and time control for Go.**

doppel brings the conciseness of Mockito and JUnit to Go testing without giving up
type safety: mocks are generated as thin typed wrappers around a single generic core,
so wrong argument or return types are compile errors, not runtime surprises.

> Status: early development. The mock core works; the generator, injection
> and clock packages are next. The API may change.

```go
func TestCheckout(t *testing.T) {
	repo := NewMockOrderRepo(t)
	pay := NewMockPaymentGateway(t)

	repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100}, nil)
	pay.When().ChargeMatching(mock.Any[Payment]()).Return(ErrTransient).Times(2)
	pay.When().ChargeMatching(mock.Any[Payment]()).Return(nil).Once()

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
            arg 0 (orderID): want "o-1", got "o-2"
```

## Features

- **Strict by default**: unexpected calls and unused stubs fail the test.
  `mock.Lenient()` gives Mockito-style zero-value answers instead.
- **Exact values or matchers**: `When().Find("o-1")` or
  `When().FindMatching(mock.That("non-empty", ...))`, plus `Eq`, `Any`, `Not`.
- **Sequential and dynamic answers**: `Times`, `Once`, `AnyTimes`, `Do`.
- **Argument captors**: `mock.Captor[T]()`.
- **Verification after the fact**: `Verify().Save(...).Never()`, `Times`,
  `AtLeast`, `AtMost`, and `mock.InOrder` across mocks.
- **Typed call history**: `repo.Calls().Find()`.
- **Concurrency-safe**, tested with `-race`.

## Roadmap

1. ~~Generic mock core~~
2. `doppel gen`: mock generator (`go tool doppel gen ./...`)
3. Injection: `mock.Inject[T]`, `mock.Setup[Fixture]`, `mock.Construct`
4. `clock`: freeze and advance time on top of `testing/synctest`, time-aware stubs
5. v0.1 release

Requires Go 1.25 or newer. See [`examples/checkout`](examples/checkout) for a full example.
