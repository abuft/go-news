// Package domain defines the core entities and interfaces shared by the go-news
// modules. It has no dependencies on storage engines or transport layers.
package domain

import "time"

// Article represents a news article from an RSS feed.
type Article struct {
	// ID is the unique identifier of the article, taken from the feed item's
	// GUID when available. It is used as the storage key.
	ID string
	// Title is the headline of the article.
	Title string
	// Description is a short summary of the article as provided by the feed.
	Description string
	// Link is the URL of the full article.
	Link string
	// Published is the publication time reported by the feed. It is nil when
	// the feed does not provide a parseable date.
	Published *time.Time
	// FeedTitle is the title of the feed the article came from.
	FeedTitle string
}
