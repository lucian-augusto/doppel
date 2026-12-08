package checkout

import (
	"testing"

	"github.com/lucian-augusto/doppel/mock"
)

// Inject: every interface field of the struct gets a mock.
func TestInject_Checkout(t *testing.T) {
	svc := mock.Inject[Checkout](t)
	repo := mock.Get[*MockOrderRepo](t, svc.Repo)
	pay := mock.Get[*MockPaymentGateway](t, svc.Pay)

	repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100}, nil)
	pay.When().Charge(Payment{OrderID: "o-1", Amount: 100}).Return(nil)
	repo.When().SaveMatching(mock.Any[Order]()).Return(nil)

	if err := svc.Run("o-1"); err != nil {
		t.Fatalf("Run: %v", err)
	}
}
