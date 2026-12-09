// Module smoke uses doppel the way a separate project would: it installs
// the generator as a tool, generates mocks and tests with them. CI runs it
// against the code being tested, through the replace directive below.
module example.com/smoke

go 1.26.0

require github.com/lucian-augusto/doppel v0.0.0

require (
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/tools v0.53.0 // indirect
)

replace github.com/lucian-augusto/doppel => ../..

tool github.com/lucian-augusto/doppel/cmd/doppel
