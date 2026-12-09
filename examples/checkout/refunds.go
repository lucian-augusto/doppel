package checkout

import (
	"errors"
	"fmt"
	"log/slog"
)

// Refunds is written in typical Go style: unexported dependencies, set
// through a constructor that validates them.
type Refunds struct {
	repo OrderRepo
	pay  PaymentGateway
	log  *slog.Logger
}

// NewRefunds returns a Refunds service; every dependency is required.
func NewRefunds(repo OrderRepo, pay PaymentGateway, log *slog.Logger) (*Refunds, error) {
	if repo == nil || pay == nil || log == nil {
		return nil, errors.New("refunds: nil dependency")
	}
	return &Refunds{repo: repo, pay: pay, log: log}, nil
}

// Refund returns a paid order's money and marks it refunded.
func (r *Refunds) Refund(orderID string) error {
	o, err := r.repo.Find(orderID)
	if err != nil {
		return fmt.Errorf("find order %s: %w", orderID, err)
	}
	if o.Status != StatusPaid {
		return ErrNotPaid
	}
	if err := r.pay.Refund(Payment{OrderID: o.ID, Amount: o.Total}); err != nil {
		return fmt.Errorf("refund order %s: %w", o.ID, err)
	}
	o.Status = StatusRefunded
	if err := r.repo.Save(o); err != nil {
		return err
	}
	r.log.Info("order refunded", "order", o.ID, "amount", o.Total)
	return nil
}
