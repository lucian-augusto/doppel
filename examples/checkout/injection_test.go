package checkout

import (
	"errors"
	"log/slog"
	"testing"

	"github.com/lucian-augusto/doppel/assert"
	"github.com/lucian-augusto/doppel/match"
	"github.com/lucian-augusto/doppel/mock"
)

var discard = slog.New(slog.DiscardHandler)

// Inject: every interface field of the struct gets a mock.
func TestInject_Checkout(t *testing.T) {
	svc := mock.Inject[Checkout](t)
	repo := mock.Get[*MockOrderRepo](t, svc.Repo)
	pay := mock.Get[*MockPaymentGateway](t, svc.Pay)

	repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100}, nil)
	pay.When().Charge(Payment{OrderID: "o-1", Amount: 100}).Return(nil)
	repo.When().SaveMatching(match.Any[Order]()).Return(nil)

	if err := svc.Run("o-1"); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

// Setup: the @Mock + @InjectMocks equivalent. The fixture's mocks are wired
// into Svc's unexported fields; mock.Use provides the real logger.
type refundFixture struct {
	Repo *MockOrderRepo
	Pay  *MockPaymentGateway
	Svc  *Refunds
}

func TestSetup_RefundsPaidOrder(t *testing.T) {
	f := mock.Setup[refundFixture](t, mock.Use(discard))

	f.Repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100, Status: StatusPaid}, nil)
	f.Pay.When().Refund(Payment{OrderID: "o-1", Amount: 100}).Return(nil)
	f.Repo.When().Save(Order{ID: "o-1", Total: 100, Status: StatusRefunded}).Return(nil).Once()

	if err := f.Svc.Refund("o-1"); err != nil {
		t.Fatalf("Refund: %v", err)
	}
}

func TestSetup_UnpaidOrderIsNotRefunded(t *testing.T) {
	f := mock.Setup[refundFixture](t, mock.Use(discard))

	f.Repo.When().Find("o-1").Return(Order{ID: "o-1", Status: StatusPending}, nil)
	// Pay.Refund and Repo.Save aren't stubbed: the strict mocks fail the test if they're called.

	if err := f.Svc.Refund("o-1"); !errors.Is(err, ErrNotPaid) {
		t.Fatalf("Refund error = %v, want ErrNotPaid", err)
	}
}

// Construct: the real constructor runs, with its validation, receiving a
// mock for each interface parameter and the Use value for the logger.
func TestConstruct_Refunds(t *testing.T) {
	svc, mocks := mock.Construct[*Refunds](t, NewRefunds, mock.Use(discard))
	repo := mock.Get[*MockOrderRepo](t, mocks)
	pay := mock.Get[*MockPaymentGateway](t, mocks)

	repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100, Status: StatusPaid}, nil)
	pay.When().RefundMatching(match.Any[Payment]()).Return(errors.New("gateway down"))

	if err := svc.Refund("o-1"); err == nil {
		t.Fatal("Refund succeeded, want the gateway error")
	}
	repo.Verify().SaveMatching(match.Any[Order]()).Never()
}

// A table test: the @ParameterizedTest equivalent. Setup inside t.Run is the
// @BeforeEach: every case gets fresh mocks, checked when the case ends.
func TestSetup_RefundTable(t *testing.T) {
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
			t.Parallel() // each case has its own mocks
			f := mock.Setup[refundFixture](t, mock.Use(discard))
			f.Repo.When().Find("o-1").Return(Order{ID: "o-1", Total: 100, Status: tc.status}, nil)
			if tc.refunds {
				f.Pay.When().Refund(Payment{OrderID: "o-1", Amount: 100}).Return(nil).Once()
				f.Repo.When().SaveMatching(match.Any[Order]()).Return(nil).Once()
			}
			assert.ErrorIs(t, f.Svc.Refund("o-1"), tc.err)
		}) // the case's stubs are checked here, and a failure names the case
	}
}
