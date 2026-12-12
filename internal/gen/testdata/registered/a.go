// Package registered already has a generated file, old_mocks_test.go,
// mocking Repo and io.Writer: mocking either again in another file under a
// different name would register it twice.
package registered

// Repo is mocked in old_mocks_test.go.
type Repo interface{ Find(id string) error }
