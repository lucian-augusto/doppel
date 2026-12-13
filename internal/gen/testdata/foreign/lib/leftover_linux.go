package lib

// Leftover is declared for three operating systems only; _leftover_old.go
// and .leftover.go declare it too, but go build never compiles them.
type Leftover interface{ Do() }
