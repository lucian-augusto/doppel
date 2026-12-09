// Package errs holds interfaces the generator must reject.
package errs

type Constraint interface {
	~int
	String() string
}

type Clash interface {
	Find(id string) error
	FindMatching(id string) error
}

type CaseClash interface {
	now() int
	Now() int
}

type Empty interface{}

type NotAnInterface struct{}

type Alias = interface{ M() }
