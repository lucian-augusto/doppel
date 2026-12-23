package external

// MockRepo is declared in package external's tests, not in external_test, so
// it doesn't keep Repo's mock from being named MockRepo there.
type MockRepo struct{}
