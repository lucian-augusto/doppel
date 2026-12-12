// Command tool is a program: its interfaces can't be mocked in another
// package, which can't import it.
package main

// Runner is declared in a program.
type Runner interface{ Run() error }

func main() {}
