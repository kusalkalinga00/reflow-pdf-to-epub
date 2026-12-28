// Package kindle turns a finished EPUB into a verified AZW3 with kindling-cli.
//
// kindling-cli is an optional external program, located the same way as
// EPUBCheck: an environment override, then PATH, then a local installation.
// The finished book is checked against its source before it is handed back,
// because a converter that silently drops a chapter is worse than no
// converter at all.
package kindle

import (
	"errors"
)

// ErrUnavailable means no kindling installation was found.
var ErrUnavailable = errors.New("kindling is not available")

// ErrMismatch means the built file does not carry the EPUB's content. It is never handed over.
var ErrMismatch = errors.New("the Kindle book does not match the EPUB")
