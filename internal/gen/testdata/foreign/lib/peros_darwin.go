package lib

// PerOS is declared for three operating systems only, so it exists on
// every machine CI runs on but not in every build.
type PerOS interface{ Do() }
