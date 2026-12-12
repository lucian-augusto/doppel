package lib

// Leftover is never built from this file: go build skips names starting
// with _ or a dot.
type Leftover interface{ Do() }
