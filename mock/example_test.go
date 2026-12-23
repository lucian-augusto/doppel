package mock_test

//go:generate go run github.com/lucian-augusto/doppel/cmd/doppel gen -package mock_test -o example_mocks_test.go -i github.com/lucian-augusto/doppel/examples/checkout.OrderRepo,github.com/lucian-augusto/doppel/examples/checkout.PaymentGateway

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/lucian-augusto/doppel/assert"
	"github.com/lucian-augusto/doppel/examples/checkout"
	"github.com/lucian-augusto/doppel/match"
	"github.com/lucian-augusto/doppel/mock"
)

// The examples in this package are test code: each one's body is a test
// function, which needs a test's t. They are compiled but not run.
//
// They test package checkout, a small example in doppel's repository, whose
// Checkout charges an order through an OrderRepo and a PaymentGateway.
// NewMockOrderRepo, NewMockPaymentGateway and NewSpyOrderRepo are generated
// from those interfaces by the go:generate line above, into
// example_mocks_test.go. As they are in another file, pkg.go.dev has no Run
// button for these examples.

// A mock is strict: every call needs a stub, and every stub must be used.
// Both are checked when the test ends.
//
// The examples test package checkout, from doppel's repository, with mocks
// generated from its OrderRepo and PaymentGateway interfaces by doppel gen.
func Example() {
	TestCheckout := func(t *testing.T) {
		repo := NewMockOrderRepo(t)
		pay := NewMockPaymentGateway(t)
		repo.When().Find("o-1").Return(checkout.Order{ID: "o-1", Total: 100}, nil)
		pay.When().Charge(checkout.Payment{OrderID: "o-1", Amount: 100}).Return(nil)
		repo.When().SaveMatching(match.Any[checkout.Order]()).Return(nil)

		err := checkout.Checkout{Repo: repo, Pay: pay}.Run("o-1")
		assert.NoError(t, err)
	}
	_ = TestCheckout
}

// When several stubs match a call, the first one not used up answers it. Do
// computes the answer from the arguments.
func Example_stubbing() {
	TestRetry := func(t *testing.T) {
		repo := NewMockOrderRepo(t)
		pay := NewMockPaymentGateway(t)
		repo.When().Find("o-1").Return(checkout.Order{ID: "o-1", Total: 100}, nil)
		pay.When().ChargeMatching(match.Any[checkout.Payment]()).Return(checkout.ErrTransient).Times(2)
		pay.When().ChargeMatching(match.Any[checkout.Payment]()).Return(nil).Once()
		repo.When().SaveMatching(match.Any[checkout.Order]()).Do(func(order checkout.Order) error {
			if order.Status != checkout.StatusPaid {
				return errors.New("saved before it was paid")
			}
			return nil
		})

		err := checkout.Checkout{Repo: repo, Pay: pay}.Run("o-1")
		assert.NoError(t, err)
	}
	_ = TestRetry
}

// A lenient mock answers calls without a stub with zero values, and its
// stubs are optional unless limited with Times or Once.
func ExampleLenient() {
	TestLenient := func(t *testing.T) {
		repo := NewMockOrderRepo(t, mock.Lenient())
		pay := NewMockPaymentGateway(t, mock.Lenient())

		// Find returns a zero Order, so a zero Payment is charged.
		err := checkout.Checkout{Repo: repo, Pay: pay}.Run("o-1")
		assert.NoError(t, err)
		pay.Verify().Charge(checkout.Payment{}).Once()
	}
	_ = TestLenient
}

// A captor matches any argument and records it, to be checked afterwards.
func ExampleCaptor() {
	TestSavedAsPaid := func(t *testing.T) {
		repo := NewMockOrderRepo(t)
		pay := NewMockPaymentGateway(t)
		repo.When().Find("o-1").Return(checkout.Order{ID: "o-1", Total: 100}, nil)
		pay.When().ChargeMatching(match.Any[checkout.Payment]()).Return(nil)
		saved := mock.Captor[checkout.Order]()
		repo.When().SaveMatching(saved).Return(nil)

		err := checkout.Checkout{Repo: repo, Pay: pay}.Run("o-1")
		assert.NoError(t, err)
		assert.Equal(t, saved.Last().Status, checkout.StatusPaid)
	}
	_ = TestSavedAsPaid
}

// Verify checks the calls a mock received: how many there were, or that there
// were none.
func ExampleVerification() {
	TestGivesUp := func(t *testing.T) {
		repo := NewMockOrderRepo(t)
		pay := NewMockPaymentGateway(t)
		repo.When().Find("o-1").Return(checkout.Order{ID: "o-1", Total: 100}, nil)
		pay.When().ChargeMatching(match.Any[checkout.Payment]()).Return(checkout.ErrTransient).AnyTimes()

		err := checkout.Checkout{Repo: repo, Pay: pay}.Run("o-1")
		assert.ErrorIs(t, err, checkout.ErrTransient)
		pay.Verify().Charge(checkout.Payment{OrderID: "o-1", Amount: 100}).Times(3)
		repo.Verify().SaveMatching(match.Any[checkout.Order]()).Never()
	}
	_ = TestGivesUp
}

// InOrder checks that calls came in the order given, across mocks.
func ExampleInOrder() {
	TestOrder := func(t *testing.T) {
		repo := NewMockOrderRepo(t)
		pay := NewMockPaymentGateway(t)
		repo.When().Find("o-1").Return(checkout.Order{ID: "o-1", Total: 100}, nil)
		pay.When().ChargeMatching(match.Any[checkout.Payment]()).Return(nil)
		repo.When().SaveMatching(match.Any[checkout.Order]()).Return(nil)

		err := checkout.Checkout{Repo: repo, Pay: pay}.Run("o-1")
		assert.NoError(t, err)
		mock.InOrder(t,
			repo.Verify().Find("o-1"),
			pay.Verify().ChargeMatching(match.Any[checkout.Payment]()),
			repo.Verify().SaveMatching(match.Any[checkout.Order]()),
		)
	}
	_ = TestOrder
}

// memRepo is a real OrderRepo, kept in memory.
type memRepo map[string]checkout.Order

func (r memRepo) Find(orderID string) (checkout.Order, error) { return r[orderID], nil }

func (r memRepo) Save(order checkout.Order) error {
	r[order.ID] = order
	return nil
}

// A spy wraps a real implementation: calls its stubs answer get their
// answer, and the others go to the implementation. Every call is recorded.
func Example_spy() {
	TestSaveFailsOnce := func(t *testing.T) {
		mem := memRepo{"o-1": {ID: "o-1", Total: 100}}
		repo := NewSpyOrderRepo(t, mem)
		repo.When().SaveMatching(match.Any[checkout.Order]()).Return(errors.New("disk full")).Once()
		pay := NewMockPaymentGateway(t)
		pay.When().ChargeMatching(match.Any[checkout.Payment]()).Return(nil).Times(2)
		svc := checkout.Checkout{Repo: repo, Pay: pay}

		assert.Error(t, svc.Run("o-1"))   // the stub answers Save
		assert.NoError(t, svc.Run("o-1")) // the stub is used up: Save reaches mem
		assert.Equal(t, mem["o-1"].Status, checkout.StatusPaid)
		repo.Verify().SaveMatching(match.Any[checkout.Order]()).Times(2)
	}
	_ = TestSaveFailsOnce
}

// Inject creates a struct with a mock in every interface field. Get returns
// the mock in a field.
func ExampleInject() {
	TestInject := func(t *testing.T) {
		svc := mock.Inject[checkout.Checkout](t)
		repo := mock.Get[*MockOrderRepo](t, svc.Repo)
		pay := mock.Get[*MockPaymentGateway](t, svc.Pay)
		repo.When().Find("o-1").Return(checkout.Order{ID: "o-1", Status: checkout.StatusPaid}, nil)

		err := svc.Run("o-1")
		assert.ErrorIs(t, err, checkout.ErrAlreadyPaid)
		pay.Verify().ChargeMatching(match.Any[checkout.Payment]()).Never()
	}
	_ = TestInject
}

// Setup fills a fixture: its mocks, and the struct that needs them, here
// through Refunds' unexported fields. Use supplies the other dependencies.
func ExampleSetup() {
	type fixture struct {
		Repo *MockOrderRepo
		Pay  *MockPaymentGateway
		Svc  *checkout.Refunds
	}
	TestRefund := func(t *testing.T) {
		f := mock.Setup[fixture](t, mock.Use(slog.New(slog.DiscardHandler)))
		f.Repo.When().Find("o-1").Return(checkout.Order{ID: "o-1", Total: 100, Status: checkout.StatusPaid}, nil)
		f.Pay.When().Refund(checkout.Payment{OrderID: "o-1", Amount: 100}).Return(nil)
		f.Repo.When().Save(checkout.Order{ID: "o-1", Total: 100, Status: checkout.StatusRefunded}).Return(nil)

		assert.NoError(t, f.Svc.Refund("o-1"))
	}
	_ = TestRefund
}

// Construct calls a constructor with a mock for each interface parameter,
// and a Use value for the others. Get returns the mocks it created.
func ExampleConstruct() {
	TestRefundFails := func(t *testing.T) {
		svc, mocks := mock.Construct[*checkout.Refunds](t, checkout.NewRefunds, mock.Use(slog.New(slog.DiscardHandler)))
		repo := mock.Get[*MockOrderRepo](t, mocks)
		pay := mock.Get[*MockPaymentGateway](t, mocks)
		repo.When().Find("o-1").Return(checkout.Order{ID: "o-1", Total: 100, Status: checkout.StatusPaid}, nil)
		pay.When().RefundMatching(match.Any[checkout.Payment]()).Return(errors.New("gateway down"))

		assert.Error(t, svc.Refund("o-1"))
		repo.Verify().SaveMatching(match.Any[checkout.Order]()).Never()
	}
	_ = TestRefundFails
}
