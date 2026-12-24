package domain

import "context"

// ArticleReader provides read-only access to stored articles.
type ArticleReader interface {
	// GetRecent returns up to n articles sorted by publication date, newest
	// first. Articles without a publication date are returned last.
	GetRecent(n int) ([]*Article, error)
	// GetByID returns the article with the given ID. It returns a nil article
	// and a nil error when no article with that ID exists.
	GetByID(id string) (*Article, error)
}

// Storage persists and retrieves articles.
type Storage interface {
	ArticleReader
	// AddArticles stores the given articles, replacing any previously stored
	// article with the same ID.
	AddArticles(ctx context.Context, articles []*Article) error
	Close() error
}

type SearchableStorage interface {
	Storage
	Searchable
}
