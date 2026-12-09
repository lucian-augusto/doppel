package b

type Store interface{ Put(key string) }

// Only exists in this test file.
type Only interface{ O() }
