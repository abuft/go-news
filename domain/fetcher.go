package domain

import "context"

// Fetcher retrievs and parses RSS/Atom feeds from a given URL.
type Fetcher interface {
	FetchFeed(ctx context.Context, url string) (*Feed, error)
}
