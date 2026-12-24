package storage

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abuft/go-news/domain"
)

// stubArticleReader is an in-memory domain.ArticleReader for tests.
type stubArticleReader struct {
	articles map[string]*domain.Article
}

func (r stubArticleReader) GetRecent(int) ([]*domain.Article, error) {
	articles := make([]*domain.Article, 0, len(r.articles))
	for _, article := range r.articles {
		articles = append(articles, article)
	}
	return articles, nil
}

func (r stubArticleReader) GetByID(id string) (*domain.Article, error) {
	return r.articles[id], nil
}

// fakeEmbedder records embedded texts and returns a canned vector or error.
type fakeEmbedder struct {
	vector   []float32
	err      error
	failText string
	texts    []string
}

func (e *fakeEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	e.texts = append(e.texts, text)
	if e.err != nil {
		return nil, e.err
	}
	if e.failText != "" && strings.Contains(text, e.failText) {
		return nil, errors.New("embedding failed")
	}
	return e.vector, nil
}

// fakeVectorStore records stored vectors and returns canned search matches.
type fakeVectorStore struct {
	vectors   map[string][]float32
	payloads  map[string]map[string]interface{}
	matches   []SearchMatch
	storeErr  error
	searchErr error
}

func (s *fakeVectorStore) Store(_ context.Context, id string, vector []float32, payload map[string]interface{}) error {
	if s.storeErr != nil {
		return s.storeErr
	}
	if s.vectors == nil {
		s.vectors = make(map[string][]float32)
		s.payloads = make(map[string]map[string]interface{})
	}
	s.vectors[id] = vector
	s.payloads[id] = payload
	return nil
}

func (s *fakeVectorStore) Search(_ context.Context, _ []float32, limit int) ([]SearchMatch, error) {
	if s.searchErr != nil {
		return nil, s.searchErr
	}
	if limit >= 0 && limit < len(s.matches) {
		return s.matches[:limit], nil
	}
	return s.matches, nil
}

func TestIndexArticlesEmbedsAndStoresWithoutDatabaseWrites(t *testing.T) {
	embedder := &fakeEmbedder{vector: []float32{0.1, 0.2}}
	vectors := &fakeVectorStore{}
	store := &SearchStore{
		ArticleReader: stubArticleReader{},
		embedder:      embedder,
		qdrant:        vectors,
	}

	articles := []*domain.Article{
		{ID: "article-1", Title: "First", Description: "Summary", FeedTitle: "Feed"},
		{ID: "article-2", Title: "Second"},
	}

	if indexed := store.IndexArticles(context.Background(), articles); indexed != 2 {
		t.Errorf("IndexArticles() indexed %d articles, want 2", indexed)
	}

	for _, id := range []string{"article-1", "article-2"} {
		if got := vectors.vectors[id]; len(got) != 2 {
			t.Errorf("stored vector for %s = %v, want 2 dimensions", id, got)
		}
	}

	if len(embedder.texts) != 2 {
		t.Fatalf("embedded %d texts, want 2", len(embedder.texts))
	}
	if got := embedder.texts[0]; got != "First\n\nSummary" {
		t.Errorf("embedded text = %q, want %q", got, "First\n\nSummary")
	}
	if got := embedder.texts[1]; got != "Second" {
		t.Errorf("embedded text = %q, want %q", got, "Second")
	}

	payload := vectors.payloads["article-1"]
	if payload["title"] != "First" {
		t.Errorf("payload title = %v, want %q", payload["title"], "First")
	}
	if payload["feed_title"] != "Feed" {
		t.Errorf("payload feed_title = %v, want %q", payload["feed_title"], "Feed")
	}
}

func TestIndexArticlesSkipsEmbeddingFailures(t *testing.T) {
	embedder := &fakeEmbedder{vector: []float32{0.1}, failText: "bad"}
	vectors := &fakeVectorStore{}
	store := &SearchStore{
		ArticleReader: stubArticleReader{},
		embedder:      embedder,
		qdrant:        vectors,
	}

	indexed := store.IndexArticles(context.Background(), []*domain.Article{
		{ID: "good", Title: "good"},
		{ID: "bad", Title: "bad"},
	})
	if indexed != 1 {
		t.Errorf("IndexArticles() indexed %d articles, want 1", indexed)
	}

	if _, ok := vectors.vectors["good"]; !ok {
		t.Error("good article was not indexed")
	}
	if _, ok := vectors.vectors["bad"]; ok {
		t.Error("article with a failed embedding was indexed")
	}
}

func TestAddArticlesPersistsAndIndexes(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "articles.db")
	bolt, err := NewBoltStore(dbPath, false)
	if err != nil {
		t.Fatalf("NewBoltStore() error: %v", err)
	}
	defer bolt.Close()

	vectors := &fakeVectorStore{}
	store := &SearchStore{
		ArticleReader: bolt,
		embedder:      &fakeEmbedder{vector: []float32{0.5}},
		qdrant:        vectors,
	}

	article := &domain.Article{ID: "article-1", Title: "First"}
	if err := store.AddArticles(context.Background(), []*domain.Article{article}); err != nil {
		t.Fatalf("AddArticles() error: %v", err)
	}

	stored, err := bolt.GetByID("article-1")
	if err != nil {
		t.Fatalf("GetByID() error: %v", err)
	}
	if stored == nil {
		t.Fatal("article was not persisted in the database")
	}
	if got := vectors.vectors["article-1"]; len(got) != 1 {
		t.Errorf("stored vector = %v, want 1 dimension", got)
	}
}

func TestAddArticlesRejectsReadOnlyReader(t *testing.T) {
	store := &SearchStore{
		ArticleReader: stubArticleReader{},
		embedder:      &fakeEmbedder{},
		qdrant:        &fakeVectorStore{},
	}

	err := store.AddArticles(context.Background(), []*domain.Article{{ID: "article-1"}})
	if err == nil || !strings.Contains(err.Error(), "does not support writes") {
		t.Fatalf("AddArticles() error = %v, want a read-only error", err)
	}
}

func TestSearchMapsMatchesAndSkipsStaleEntries(t *testing.T) {
	reader := stubArticleReader{articles: map[string]*domain.Article{
		"article-1": {ID: "article-1", Title: "First"},
	}}
	vectors := &fakeVectorStore{matches: []SearchMatch{
		{ID: "article-1", Score: 0.9},
		{ID: "removed-article", Score: 0.5},
	}}
	store := &SearchStore{
		ArticleReader: reader,
		embedder:      &fakeEmbedder{vector: []float32{0.1}},
		qdrant:        vectors,
	}

	results, err := store.Search(context.Background(), "query", 10)
	if err != nil {
		t.Fatalf("Search() error: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("Search() returned %d results, want 1", len(results))
	}
	if results[0].Article.ID != "article-1" {
		t.Errorf("result article ID = %q, want %q", results[0].Article.ID, "article-1")
	}
	if results[0].Score != float32(0.9) {
		t.Errorf("result score = %v, want 0.9", results[0].Score)
	}
}

func TestSearchReturnsEmbedError(t *testing.T) {
	store := &SearchStore{
		ArticleReader: stubArticleReader{},
		embedder:      &fakeEmbedder{err: errors.New("ollama unavailable")},
		qdrant:        &fakeVectorStore{},
	}

	if _, err := store.Search(context.Background(), "query", 10); err == nil {
		t.Fatal("Search() error = nil, want an embedding error")
	}
}
