// Package cyclelib imports target, so its mocks can't be written there.
package cyclelib

import "github.com/lucian-augusto/doppel/internal/gen/testdata/foreign/target"

// Iface would make an import cycle if mocked in target.
type Iface interface{ Use(w target.Writer) }
