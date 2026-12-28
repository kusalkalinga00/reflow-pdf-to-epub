package validate

import "context"

// Checker validates a finished EPUB book.
type Checker interface {
	CheckBook(ctx context.Context, book []byte) (Report, error)
}

// Summarizer is an optional Checker capability that names the validator in a
// report summary. Checkers that do not implement it fall back to
// Report.Summary.
type Summarizer interface {
	Summary(report Report) string
}

var (
	_ Checker = (*EpubCheck)(nil)
	_ Checker = Builtin{}
)
