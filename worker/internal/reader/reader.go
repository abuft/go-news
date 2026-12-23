// Package reader implements domain.Fetcher on top of the gofeed RSS/Atom
// parser.
package reader

import (
	"context"

	"github.com/abuft/go-news/domain"
	"github.com/holmes89/gofeed"
)

var _ domain.Fetcher = (*RSSReader)(nil)

// RSSReader fetches and parses RSS/Atom feeds using gofeed.
type RSSReader struct {
	// parser is the gofeed parser reused for every request.
	parser *gofeed.Parser
}

// NewRSSReader returns an RSSReader with a fresh gofeed parser.
func NewRSSReader() *RSSReader {
	return &RSSReader{
		parser: gofeed.NewParser(),
	}
}

// FetchFeed downloads and parses the feed at url and converts it into domain
// types. Each feed item is mapped to an article whose ID is the item's GUID.
func (r *RSSReader) FetchFeed(ctx context.Context, url string) (*domain.Feed, error) {
	feed, err := r.parser.ParseURLWithContext(url, ctx)
	if err != nil {
		return nil, err
	}

	domainFeed := &domain.Feed{
		Title:       feed.Title,
		Description: feed.Description,
		Link:        feed.Link,
		Articles:    make([]*domain.Article, 0, len(feed.Items)),
	}

	// Convert every feed item into a domain article.
	for _, item := range feed.Items {
		article := &domain.Article{
			ID:          item.GUID,
			Title:       item.Title,
			Description: item.Description,
			Link:        item.Link,
			Published:   item.PublishedParsed,
			FeedTitle:   feed.Title,
		}
		domainFeed.Articles = append(domainFeed.Articles, article)
	}

	return domainFeed, nil
}
