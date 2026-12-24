package domain

import "context"

// SearchResult represents a semantic search match
type SearchResult struct {
	// Article is the article that matched the search query.
	Article *Article

	// Score is the similarity score of the match (0-1, higher = more similar).
	Score float32
}

// Searchable enables semantic search over a collection of articles.
type Searchable interface {
	// Search returns the articles that match the given query, sorted by
	// similarity score (highest first).
	Search(ctx context.Context, query string, limit int) ([]*SearchResult, error)
}
