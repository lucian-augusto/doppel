// Package checkout is a small example domain used to exercise doppel's API.
package checkout

//go:generate go run github.com/lucian-augusto/doppel/cmd/doppel gen

import (
	"errors"
	"fmt"
)

// Status is the state of an order.
type Status int

// Order statuses.
const (
	StatusPending Status = iota
	StatusPaid
	StatusRefunded
)

// Order is a customer order.
type Order struct {
	ID     string
	Total  int
	Status Status
}

// Payment is an amount charged or refunded for an order.
type Payment struct {
	OrderID string
	Amount  int
}

var (
	// ErrTransient is a payment failure worth retrying.
	ErrTransient = errors.New("transient payment failure")
	// ErrAlreadyPaid is returned when checking out an order twice.
	ErrAlreadyPaid = errors.New("order already paid")
	// ErrNotPaid is returned when refunding an order that was not paid.
	ErrNotPaid = errors.New("order not paid")
)

// OrderRepo stores orders.
//
//doppel:mock
type OrderRepo interface {
	Find(orderID string) (Order, error)
	Save(order Order) error
}

// PaymentGateway moves money.
//
//doppel:mock
type PaymentGateway interface {
	Charge(payment Payment) error
	Refund(payment Payment) error
}

const maxChargeAttempts = 3

// Checkout charges orders.
type Checkout struct {
	Repo OrderRepo
	Pay  PaymentGateway
}

// Run charges an order, retrying transient failures, and marks it paid.
func (c Checkout) Run(orderID string) error {
	o, err := c.Repo.Find(orderID)
	if err != nil {
		return fmt.Errorf("find order %s: %w", orderID, err)
	}
	if o.Status == StatusPaid {
		return ErrAlreadyPaid
	}

	p := Payment{OrderID: o.ID, Amount: o.Total}
	for range maxChargeAttempts {
		if err = c.Pay.Charge(p); !errors.Is(err, ErrTransient) {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("charge order %s: %w", o.ID, err)
	}

	o.Status = StatusPaid
	return c.Repo.Save(o)
}
