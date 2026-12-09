package filename

// Conn is only in Windows builds on amd64.
//
//doppel:mock
type Conn interface{ C() }
