// Package external is mocked into its external test package, external_test,
// which refers to its types through an import.
package external

// ID and Order are exported, so external_test can use them.
type ID string

// Order is returned by Repo.
type Order struct{ ID ID }

// Repo uses only exported types.
//
//doppel:mock
type Repo interface {
	Find(id ID) (Order, error)
}

// MockTaken is declared in package external, not in external_test, so it
// doesn't keep Taken's mock from being named MockTaken there.
type MockTaken struct{}

// Taken's mock is named like MockTaken.
type Taken interface{ Do() }

// Clash's mock name is declared in x_test.go, in external_test.
type Clash interface{ Do() }

type hidden int

// UsesHidden uses an unexported type, which external_test can't name.
type UsesHidden interface{ Do(h hidden) }

type unexported interface{ Do() }
