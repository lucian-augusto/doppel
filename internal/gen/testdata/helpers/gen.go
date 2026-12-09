//go:build ignore

// A helper script, run with go run gen.go.
package main

type Store interface{ Get(key string) string }

func main() {}
