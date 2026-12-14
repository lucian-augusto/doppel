package checkout

import (
	"errors"
	"strings"
	"testing"

	"github.com/lucian-augusto/doppel/match"
	"github.com/lucian-augusto/doppel/mock"
)

// Example 1: basic stubbing. Mocks are strict and verified automatically
// when the test ends: no Finish() or AssertExpectations() needed.
func TestRun_ChargesAndSavesOrder(t *testing.T) {
	repo := NewMockOrderRepo(t)
	pay := NewMockPaymentGateway(t)

	repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100}, nil)
	pay.When().Charge(Payment{OrderID: "o-1", Amount: 100}).Return(nil)
	repo.When().Save(Order{ID: "o-1", Total: 100, Status: StatusPaid}).Return(nil).Once()

	svc := Checkout{Repo: repo, Pay: pay}
	if err := svc.Run("o-1"); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

// Example 2: matchers and argument captors.
func TestRun_SavesOrderAsPaid(t *testing.T) {
	repo := NewMockOrderRepo(t)
	pay := NewMockPaymentGateway(t)

	repo.When().FindMatching(match.That("non-empty", func(id string) bool { return id != "" })).
		Return(Order{ID: "o-1", Total: 100}, nil)
	pay.When().ChargeMatching(match.Any[Payment]()).Return(nil)
	saved := mock.Captor[Order]()
	repo.When().SaveMatching(saved).Return(nil)

	if err := (Checkout{Repo: repo, Pay: pay}).Run("o-1"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if saved.Len() != 1 {
		t.Fatalf("Save called %d times, want 1", saved.Len())
	}
	if got := saved.Last().Status; got != StatusPaid {
		t.Errorf("saved status = %v, want StatusPaid", got)
	}
}

// Example 3a: sequential answers. Stubs are used in order until used up.
func TestRun_RetriesTransientChargeFailures(t *testing.T) {
	repo := NewMockOrderRepo(t)
	pay := NewMockPaymentGateway(t)

	repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100}, nil)
	pay.When().ChargeMatching(match.Any[Payment]()).Return(ErrTransient).Times(2)
	pay.When().ChargeMatching(match.Any[Payment]()).Return(nil).Once()
	repo.When().SaveMatching(match.Any[Order]()).Return(nil)

	if err := (Checkout{Repo: repo, Pay: pay}).Run("o-1"); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestRun_GivesUpAfterThreeTransientFailures(t *testing.T) {
	repo := NewMockOrderRepo(t)
	pay := NewMockPaymentGateway(t)

	repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100}, nil)
	pay.When().ChargeMatching(match.Any[Payment]()).Return(ErrTransient).Times(3)
	// Save is not stubbed: the strict mock fails the test if it is called.

	err := (Checkout{Repo: repo, Pay: pay}).Run("o-1")
	if !errors.Is(err, ErrTransient) {
		t.Fatalf("Run error = %v, want ErrTransient", err)
	}
}

// Example 3b: dynamic answers computed from the arguments.
func TestRun_DynamicAnswer(t *testing.T) {
	repo := NewMockOrderRepo(t)
	pay := NewMockPaymentGateway(t)

	repo.When().FindMatching(match.That("starts with o-", func(id string) bool { return strings.HasPrefix(id, "o-") })).
		Do(func(orderID string) (Order, error) { return Order{ID: orderID, Total: 50}, nil }).
		AnyTimes()
	pay.When().ChargeMatching(match.Any[Payment]()).AnyTimes()
	repo.When().SaveMatching(match.Any[Order]()).AnyTimes()

	svc := Checkout{Repo: repo, Pay: pay}
	for _, id := range []string{"o-1", "o-2", "o-3"} {
		if err := svc.Run(id); err != nil {
			t.Fatalf("Run(%s): %v", id, err)
		}
	}

	var charged []string
	for _, c := range pay.Calls().Charge() {
		charged = append(charged, c.Payment.OrderID)
	}
	if strings.Join(charged, ",") != "o-1,o-2,o-3" {
		t.Errorf("charged %v", charged)
	}
}

// Example 4a: Mockito-style lenient mocks with verification after the fact.
func TestRun_AlreadyPaidOrderIsNotChargedAgain(t *testing.T) {
	repo := NewMockOrderRepo(t, mock.Lenient())
	pay := NewMockPaymentGateway(t, mock.Lenient())

	repo.When().Find("o-1").Return(Order{ID: "o-1", Status: StatusPaid}, nil)

	err := (Checkout{Repo: repo, Pay: pay}).Run("o-1")
	if !errors.Is(err, ErrAlreadyPaid) {
		t.Fatalf("Run error = %v, want ErrAlreadyPaid", err)
	}

	pay.Verify().ChargeMatching(match.Any[Payment]()).Never()
	repo.Verify().SaveMatching(match.Any[Order]()).Never()
}

// Example 4b: call order across mocks, and typed access to recorded calls.
func TestRun_CallsHappenInOrder(t *testing.T) {
	repo := NewMockOrderRepo(t, mock.Lenient())
	pay := NewMockPaymentGateway(t, mock.Lenient())

	repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100}, nil)

	if err := (Checkout{Repo: repo, Pay: pay}).Run("o-1"); err != nil {
		t.Fatalf("Run: %v", err)
	}

	mock.InOrder(t,
		repo.Verify().Find("o-1"),
		pay.Verify().Charge(Payment{OrderID: "o-1", Amount: 100}),
		repo.Verify().SaveMatching(match.That("paid", func(o Order) bool { return o.Status == StatusPaid })),
	)

	if calls := repo.Calls().Find(); len(calls) != 1 || calls[0].OrderID != "o-1" {
		t.Errorf("Find calls = %+v", calls)
	}
}

// Example 5, readable failure messages, is covered by the mock package's own
// tests (they need a fake testing.T to capture failures). A sample:
//
//	doppel: unexpected call to MockOrderRepo.Find("o-2")
//	    called from checkout.go:51
//	    closest stub (checkout_test.go:16): Find("o-1")
//	        arg 0 (orderID): actual "o-2", expected "o-1"
