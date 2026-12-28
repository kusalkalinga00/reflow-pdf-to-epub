package validate

import "context"

// Checker validates a finished EPUB book.
type Checker interface {
	CheckBook(ctx context.Context, book []byte) (Report, error)
}
