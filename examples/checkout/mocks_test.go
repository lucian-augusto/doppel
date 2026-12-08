package checkout

// The mocks in this file are written by hand, in exactly the shape that
// `doppel gen` will generate. They exist to validate the API before the
// generator is built; once it is, this file will be replaced by its output.

import (
	"testing"

	"github.com/lucian-augusto/doppel/mock"
)

// ---------------------------------------------------------------- OrderRepo

type MockOrderRepo struct {
	find *mock.Method[MockOrderRepoFindArgs, mockOrderRepoFindRets]
	save *mock.Method[MockOrderRepoSaveArgs, mockOrderRepoSaveRets]
}

var _ OrderRepo = (*MockOrderRepo)(nil)

type MockOrderRepoFindArgs struct{ OrderID string }

type mockOrderRepoFindRets struct {
	R0 Order
	R1 error
}

type MockOrderRepoSaveArgs struct{ Order Order }

type mockOrderRepoSaveRets struct{ R0 error }

func NewMockOrderRepo(t testing.TB, opts ...mock.Option) *MockOrderRepo {
	t.Helper()
	b := mock.NewBase(t, "MockOrderRepo", opts...)
	return &MockOrderRepo{
		find: mock.NewMethod[MockOrderRepoFindArgs, mockOrderRepoFindRets](b, "Find", []string{"orderID"},
			func(a MockOrderRepoFindArgs) []any { return []any{a.OrderID} }),
		save: mock.NewMethod[MockOrderRepoSaveArgs, mockOrderRepoSaveRets](b, "Save", []string{"order"},
			func(a MockOrderRepoSaveArgs) []any { return []any{a.Order} }),
	}
}

func (m *MockOrderRepo) Find(orderID string) (Order, error) {
	m.find.T().Helper()
	r := m.find.Invoke(MockOrderRepoFindArgs{OrderID: orderID})
	return r.R0, r.R1
}

func (m *MockOrderRepo) Save(order Order) error {
	m.save.T().Helper()
	return m.save.Invoke(MockOrderRepoSaveArgs{Order: order}).R0
}

// When starts a stub: m.When().Find("o-1").Return(order, nil).
func (m *MockOrderRepo) When() MockOrderRepoWhen { return MockOrderRepoWhen{m} }

type MockOrderRepoWhen struct{ m *MockOrderRepo }

func (o MockOrderRepoWhen) Find(orderID string) *MockOrderRepoFindCall {
	return &MockOrderRepoFindCall{o.m.find.Expect(mock.Value(orderID))}
}

func (o MockOrderRepoWhen) FindMatching(orderID mock.Matcher[string]) *MockOrderRepoFindCall {
	return &MockOrderRepoFindCall{o.m.find.Expect(mock.ArgOf(orderID))}
}

func (o MockOrderRepoWhen) Save(order Order) *MockOrderRepoSaveCall {
	return &MockOrderRepoSaveCall{o.m.save.Expect(mock.Value(order))}
}

func (o MockOrderRepoWhen) SaveMatching(order mock.Matcher[Order]) *MockOrderRepoSaveCall {
	return &MockOrderRepoSaveCall{o.m.save.Expect(mock.ArgOf(order))}
}

type MockOrderRepoFindCall struct {
	c *mock.Call[MockOrderRepoFindArgs, mockOrderRepoFindRets]
}

func (c *MockOrderRepoFindCall) Return(r0 Order, r1 error) *MockOrderRepoFindCall {
	c.c.Return(mockOrderRepoFindRets{r0, r1})
	return c
}

func (c *MockOrderRepoFindCall) Do(fn func(orderID string) (Order, error)) *MockOrderRepoFindCall {
	c.c.Do(func(a MockOrderRepoFindArgs) mockOrderRepoFindRets {
		r0, r1 := fn(a.OrderID)
		return mockOrderRepoFindRets{r0, r1}
	})
	return c
}

func (c *MockOrderRepoFindCall) Times(n int) *MockOrderRepoFindCall { c.c.Times(n); return c }
func (c *MockOrderRepoFindCall) Once() *MockOrderRepoFindCall       { c.c.Once(); return c }
func (c *MockOrderRepoFindCall) AnyTimes() *MockOrderRepoFindCall   { c.c.AnyTimes(); return c }

type MockOrderRepoSaveCall struct {
	c *mock.Call[MockOrderRepoSaveArgs, mockOrderRepoSaveRets]
}

func (c *MockOrderRepoSaveCall) Return(r0 error) *MockOrderRepoSaveCall {
	c.c.Return(mockOrderRepoSaveRets{r0})
	return c
}

func (c *MockOrderRepoSaveCall) Do(fn func(order Order) error) *MockOrderRepoSaveCall {
	c.c.Do(func(a MockOrderRepoSaveArgs) mockOrderRepoSaveRets {
		return mockOrderRepoSaveRets{fn(a.Order)}
	})
	return c
}

func (c *MockOrderRepoSaveCall) Times(n int) *MockOrderRepoSaveCall { c.c.Times(n); return c }
func (c *MockOrderRepoSaveCall) Once() *MockOrderRepoSaveCall       { c.c.Once(); return c }
func (c *MockOrderRepoSaveCall) AnyTimes() *MockOrderRepoSaveCall   { c.c.AnyTimes(); return c }

// Verify checks calls already received: m.Verify().Find("o-1").Once().
func (m *MockOrderRepo) Verify() MockOrderRepoVerify { return MockOrderRepoVerify{m} }

type MockOrderRepoVerify struct{ m *MockOrderRepo }

func (v MockOrderRepoVerify) Find(orderID string) *mock.Verification {
	return v.m.find.Verify(mock.Value(orderID))
}

func (v MockOrderRepoVerify) FindMatching(orderID mock.Matcher[string]) *mock.Verification {
	return v.m.find.Verify(mock.ArgOf(orderID))
}

func (v MockOrderRepoVerify) Save(order Order) *mock.Verification {
	return v.m.save.Verify(mock.Value(order))
}

func (v MockOrderRepoVerify) SaveMatching(order mock.Matcher[Order]) *mock.Verification {
	return v.m.save.Verify(mock.ArgOf(order))
}

// Calls returns the typed arguments of every call received.
func (m *MockOrderRepo) Calls() MockOrderRepoCalls { return MockOrderRepoCalls{m} }

type MockOrderRepoCalls struct{ m *MockOrderRepo }

func (c MockOrderRepoCalls) Find() []MockOrderRepoFindArgs { return c.m.find.Calls() }
func (c MockOrderRepoCalls) Save() []MockOrderRepoSaveArgs { return c.m.save.Calls() }

// ----------------------------------------------------------- PaymentGateway

type MockPaymentGateway struct {
	charge *mock.Method[MockPaymentGatewayChargeArgs, mockPaymentGatewayChargeRets]
}

var _ PaymentGateway = (*MockPaymentGateway)(nil)

type MockPaymentGatewayChargeArgs struct{ Payment Payment }

type mockPaymentGatewayChargeRets struct{ R0 error }

func NewMockPaymentGateway(t testing.TB, opts ...mock.Option) *MockPaymentGateway {
	t.Helper()
	b := mock.NewBase(t, "MockPaymentGateway", opts...)
	return &MockPaymentGateway{
		charge: mock.NewMethod[MockPaymentGatewayChargeArgs, mockPaymentGatewayChargeRets](b, "Charge", []string{"payment"},
			func(a MockPaymentGatewayChargeArgs) []any { return []any{a.Payment} }),
	}
}

func (m *MockPaymentGateway) Charge(payment Payment) error {
	m.charge.T().Helper()
	return m.charge.Invoke(MockPaymentGatewayChargeArgs{Payment: payment}).R0
}

func (m *MockPaymentGateway) When() MockPaymentGatewayWhen { return MockPaymentGatewayWhen{m} }

type MockPaymentGatewayWhen struct{ m *MockPaymentGateway }

func (o MockPaymentGatewayWhen) Charge(payment Payment) *MockPaymentGatewayChargeCall {
	return &MockPaymentGatewayChargeCall{o.m.charge.Expect(mock.Value(payment))}
}

func (o MockPaymentGatewayWhen) ChargeMatching(payment mock.Matcher[Payment]) *MockPaymentGatewayChargeCall {
	return &MockPaymentGatewayChargeCall{o.m.charge.Expect(mock.ArgOf(payment))}
}

type MockPaymentGatewayChargeCall struct {
	c *mock.Call[MockPaymentGatewayChargeArgs, mockPaymentGatewayChargeRets]
}

func (c *MockPaymentGatewayChargeCall) Return(r0 error) *MockPaymentGatewayChargeCall {
	c.c.Return(mockPaymentGatewayChargeRets{r0})
	return c
}

func (c *MockPaymentGatewayChargeCall) Do(fn func(payment Payment) error) *MockPaymentGatewayChargeCall {
	c.c.Do(func(a MockPaymentGatewayChargeArgs) mockPaymentGatewayChargeRets {
		return mockPaymentGatewayChargeRets{fn(a.Payment)}
	})
	return c
}

func (c *MockPaymentGatewayChargeCall) Times(n int) *MockPaymentGatewayChargeCall {
	c.c.Times(n)
	return c
}
func (c *MockPaymentGatewayChargeCall) Once() *MockPaymentGatewayChargeCall { c.c.Once(); return c }
func (c *MockPaymentGatewayChargeCall) AnyTimes() *MockPaymentGatewayChargeCall {
	c.c.AnyTimes()
	return c
}

func (m *MockPaymentGateway) Verify() MockPaymentGatewayVerify { return MockPaymentGatewayVerify{m} }

type MockPaymentGatewayVerify struct{ m *MockPaymentGateway }

func (v MockPaymentGatewayVerify) Charge(payment Payment) *mock.Verification {
	return v.m.charge.Verify(mock.Value(payment))
}

func (v MockPaymentGatewayVerify) ChargeMatching(payment mock.Matcher[Payment]) *mock.Verification {
	return v.m.charge.Verify(mock.ArgOf(payment))
}

func (m *MockPaymentGateway) Calls() MockPaymentGatewayCalls { return MockPaymentGatewayCalls{m} }

type MockPaymentGatewayCalls struct{ m *MockPaymentGateway }

func (c MockPaymentGatewayCalls) Charge() []MockPaymentGatewayChargeArgs { return c.m.charge.Calls() }
