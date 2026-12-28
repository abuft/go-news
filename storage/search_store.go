package storage

import (
	"context"
	"fmt"
	"log"

	"github.com/abuft/go-news/domain"
)

var _ domain.SearchableStorage = (*SearchStore)(nil)

// vectorStore is the subset of QdrantClient used by SearchStore. It is an
// interface so tests can substitute a fake implementation.
type vectorStore interface {
	Store(ctx context.Context, id string, vector []float32, metadata map[string]interface{}) error
	Search(ctx context.Context, vector []float32, limit int) ([]SearchMatch, error)
}

// SearchStore decorates an article reader with semantic search backed by
// Ollama embeddings and Qdrant.
//
// The wrapped reader only needs to provide read access, so the API can pass a
// short-lived BoltReader. When the reader also implements domain.Storage, as
// the worker's BoltStore does, AddArticles persists new articles before
// indexing them.
type SearchStore struct {
	domain.ArticleReader
	embedder domain.Embedder
	qdrant   vectorStore
}

func NewSearchStore(articles domain.ArticleReader, embedder domain.Embedder, qdrant *QdrantClient) *SearchStore {
	return &SearchStore{
		ArticleReader: articles,
		embedder:      embedder,
		qdrant:        qdrant,
	}
}

func NewSearchStoreWithDefaults(ctx context.Context, articles domain.ArticleReader) (*SearchStore, error) {
	embedder := NewOllamaEmbedder("", "")
	qdrant, err := NewQdrantClient(ctx, "", "")
	if err != nil {
		return nil, err
	}

	return NewSearchStore(articles, embedder, qdrant), nil
}

func (ss *SearchStore) AddArticles(ctx context.Context, articles []*domain.Article) error {
	writer, ok := ss.ArticleReader.(domain.Storage)
	if !ok {
		return fmt.Errorf("search store: wrapped article reader does not support writes")
	}

	if err := writer.AddArticles(ctx, articles); err != nil {
		return err
	}

	ss.IndexArticles(ctx, articles)

	return nil
}

// IndexArticles embeds the given articles and stores their vectors without
// touching the article database. It is used by the worker after the articles
// have been persisted, so that embedding does not hold the BoltDB write lock.
// Embedding failures are logged and skipped so one bad article does not stop
// the rest. It returns the number of articles that were indexed successfully.
func (ss *SearchStore) IndexArticles(ctx context.Context, articles []*domain.Article) int {
	indexed := 0

	for _, article := range articles {
		if article == nil {
			log.Printf("failed to index article: article is nil")
			continue
		}
		if article.ID == "" {
			log.Printf("failed to index article %q: article ID is empty", article.Title)
			continue
		}
		if err := ss.embedAndStore(ctx, article); err != nil {
			log.Printf("failed to embed and store article %s: %v", article.ID, err)
			continue
		}
		indexed++
	}

	return indexed
}

func (ss *SearchStore) embedAndStore(ctx context.Context, article *domain.Article) error {
	text := article.Title
	if article.Description != "" {
		text += "\n\n" + article.Description
	}

	vector, err := ss.embedder.Embed(ctx, text)
	if err != nil {
		return fmt.Errorf("embed text: %w", err)
	}

	metadata := map[string]interface{}{
		"title":      article.Title,
		"feed_title": article.FeedTitle,
	}

	return ss.qdrant.Store(ctx, article.ID, vector, metadata)
}

func (ss *SearchStore) Search(ctx context.Context, query string, limit int) ([]*domain.SearchResult, error) {
	vector, err := ss.embedder.Embed(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("embed query: %w", err)
	}

	matches, err := ss.qdrant.Search(ctx, vector, limit)
	if err != nil {
		return nil, fmt.Errorf("search in qdrant: %w", err)
	}

	results := make([]*domain.SearchResult, 0, len(matches))
	for _, match := range matches {
		article, err := ss.GetByID(match.ID)
		if err != nil {
			log.Printf("failed to get article by ID %s: %v", match.ID, err)
			continue
		}
		if article == nil {
			// The vector store contains a stale entry, e.g. an article that
			// was removed from the article database.
			continue
		}
		results = append(results, &domain.SearchResult{
			Article: article,
			Score:   match.Score,
		})
	}

	return results, nil
}

// Close closes the wrapped storage when it owns a database handle. It is a
// no-op for read-only readers such as BoltReader, which open the database only
// for the duration of a single request.
func (ss *SearchStore) Close() error {
	writer, ok := ss.ArticleReader.(domain.Storage)
	if !ok {
		return nil
	}

	return writer.Close()
}
