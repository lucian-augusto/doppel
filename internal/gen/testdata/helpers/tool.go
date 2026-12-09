//go:build doppel_tools

// A file of another package, kept here behind a custom tag.
package main

type Store interface{ Put(key string) }
