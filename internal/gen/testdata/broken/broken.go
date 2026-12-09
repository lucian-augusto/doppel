// Package broken does not type-check.
package broken

type I interface {
	M() Missing
}
