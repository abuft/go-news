package domain

import "context"

// Fetcher retrieves and parses RSS/Atom feeds from a given URL.
type Fetcher interface {
	// FetchFeed downloads and parses the feed at url and respects ctx
	// cancellation. It returns an error if the feed cannot be retrieved or
	// parsed.
	FetchFeed(ctx context.Context, url string) (*Feed, error)
}
