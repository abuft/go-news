package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/abuft/go-news/domain"
	"github.com/abuft/go-news/storage"
)

// fakeFetcher returns canned feeds or errors per URL.
type fakeFetcher struct {
	feeds map[string]*domain.Feed
	errs  map[string]error
}

func (f fakeFetcher) FetchFeed(_ context.Context, url string) (*domain.Feed, error) {
	if err, ok := f.errs[url]; ok {
		return nil, err
	}
	feed, ok := f.feeds[url]
	if !ok {
		return nil, errors.New("unexpected URL: " + url)
	}
	return feed, nil
}

func newTestDBPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "articles.db")
}

// readStoredArticles opens the database read-only and returns up to 100 stored
// articles.
func readStoredArticles(t *testing.T, dbPath string) []*domain.Article {
	t.Helper()

	store, err := storage.NewBoltStore(dbPath, true)
	if err != nil {
		t.Fatalf("opening database read-only: %v", err)
	}
	defer store.Close()

	articles, err := store.GetRecent(100)
	if err != nil {
		t.Fatalf("reading articles: %v", err)
	}

	return articles
}

func TestFetchAndStoreStoresFetchedArticles(t *testing.T) {
	dbPath := newTestDBPath(t)
	published := time.Date(2026, time.December, 23, 12, 0, 0, 0, time.UTC)
	fetcher := fakeFetcher{feeds: map[string]*domain.Feed{
		"feed-1": {
			Title: "Feed One",
			Articles: []*domain.Article{
				{ID: "article-1", Title: "First", FeedTitle: "Feed One", Published: &published},
				{ID: "article-2", Title: "Second", FeedTitle: "Feed One"},
			},
		},
	}}

	fetchAndStore(context.Background(), fetcher, dbPath, []string{"feed-1"})

	articles := readStoredArticles(t, dbPath)
	if len(articles) != 2 {
		t.Fatalf("stored %d articles, want 2", len(articles))
	}

	titles := make(map[string]string, len(articles))
	for _, article := range articles {
		titles[article.ID] = article.Title
	}
	if titles["article-1"] != "First" {
		t.Errorf("article-1 title = %q, want %q", titles["article-1"], "First")
	}
	if titles["article-2"] != "Second" {
		t.Errorf("article-2 title = %q, want %q", titles["article-2"], "Second")
	}
}

func TestFetchAndStoreSkipsFailedFeeds(t *testing.T) {
	dbPath := newTestDBPath(t)
	fetcher := fakeFetcher{
		feeds: map[string]*domain.Feed{
			"feed-ok": {Title: "OK", Articles: []*domain.Article{{ID: "article-1", Title: "Stored"}}},
		},
		errs: map[string]error{"feed-broken": errors.New("download failed")},
	}

	fetchAndStore(context.Background(), fetcher, dbPath, []string{"feed-broken", "feed-ok"})

	articles := readStoredArticles(t, dbPath)
	if len(articles) != 1 {
		t.Fatalf("stored %d articles, want 1", len(articles))
	}
	if articles[0].ID != "article-1" {
		t.Errorf("stored article ID = %q, want %q", articles[0].ID, "article-1")
	}
}

func TestFetchAndStoreDoesNotCreateDatabaseWithoutFeeds(t *testing.T) {
	dbPath := newTestDBPath(t)
	fetcher := fakeFetcher{errs: map[string]error{"feed-broken": errors.New("download failed")}}

	fetchAndStore(context.Background(), fetcher, dbPath, []string{"feed-broken"})

	if _, err := os.Stat(dbPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database file exists after a cycle without articles (stat error: %v)", err)
	}
}

func TestFetchAndStoreOverwritesExistingArticle(t *testing.T) {
	dbPath := newTestDBPath(t)

	first := fakeFetcher{feeds: map[string]*domain.Feed{
		"feed-1": {Title: "Feed One", Articles: []*domain.Article{{ID: "article-1", Title: "Old title"}}},
	}}
	fetchAndStore(context.Background(), first, dbPath, []string{"feed-1"})

	second := fakeFetcher{feeds: map[string]*domain.Feed{
		"feed-1": {Title: "Feed One", Articles: []*domain.Article{{ID: "article-1", Title: "New title"}}},
	}}
	fetchAndStore(context.Background(), second, dbPath, []string{"feed-1"})

	store, err := storage.NewBoltStore(dbPath, true)
	if err != nil {
		t.Fatalf("opening database read-only: %v", err)
	}
	defer store.Close()

	article, err := store.GetByID("article-1")
	if err != nil {
		t.Fatalf("GetByID() error: %v", err)
	}
	if article == nil {
		t.Fatal("GetByID() = nil, want article")
	}
	if article.Title != "New title" {
		t.Errorf("Title = %q, want %q", article.Title, "New title")
	}
}

// fakeIndexer records the articles passed to IndexArticles.
type fakeIndexer struct {
	articles []*domain.Article
}

func (f *fakeIndexer) IndexArticles(_ context.Context, articles []*domain.Article) int {
	f.articles = append(f.articles, articles...)
	return len(articles)
}

func TestFetchAndIndexStoresAndIndexesArticles(t *testing.T) {
	dbPath := newTestDBPath(t)
	fetcher := fakeFetcher{feeds: map[string]*domain.Feed{
		"feed-1": {
			Title: "Feed One",
			Articles: []*domain.Article{
				{ID: "article-1", Title: "First"},
				{ID: "article-2", Title: "Second"},
			},
		},
	}}
	indexer := &fakeIndexer{}

	fetchAndIndex(context.Background(), fetcher, dbPath, []string{"feed-1"}, indexer)

	if len(indexer.articles) != 2 {
		t.Fatalf("indexed %d articles, want 2", len(indexer.articles))
	}
	if indexer.articles[0].ID != "article-1" || indexer.articles[1].ID != "article-2" {
		t.Errorf("indexed article IDs = [%s %s], want [article-1 article-2]",
			indexer.articles[0].ID, indexer.articles[1].ID)
	}

	// The articles must also be persisted in the database.
	articles := readStoredArticles(t, dbPath)
	if len(articles) != 2 {
		t.Fatalf("stored %d articles, want 2", len(articles))
	}
}

func TestFetchAndIndexSkipsIndexerWithoutFeeds(t *testing.T) {
	dbPath := newTestDBPath(t)
	fetcher := fakeFetcher{errs: map[string]error{"feed-broken": errors.New("download failed")}}
	indexer := &fakeIndexer{}

	fetchAndIndex(context.Background(), fetcher, dbPath, []string{"feed-broken"}, indexer)

	if len(indexer.articles) != 0 {
		t.Errorf("indexed %d articles without a successful fetch, want 0", len(indexer.articles))
	}
}

func TestBackfillIndexIndexesStoredArticles(t *testing.T) {
	dbPath := newTestDBPath(t)
	ctx := context.Background()

	seed, err := storage.NewBoltStore(dbPath, false)
	if err != nil {
		t.Fatalf("opening database: %v", err)
	}
	if err := seed.AddArticles(ctx, []*domain.Article{
		{ID: "article-1", Title: "First"},
		{ID: "article-2", Title: "Second"},
	}); err != nil {
		t.Fatalf("seeding articles: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("closing database: %v", err)
	}

	indexer := &fakeIndexer{}
	if err := backfillIndex(ctx, storage.NewBoltReader(dbPath), indexer); err != nil {
		t.Fatalf("backfillIndex() error: %v", err)
	}

	if len(indexer.articles) != 2 {
		t.Fatalf("indexed %d articles, want 2", len(indexer.articles))
	}

	ids := map[string]bool{}
	for _, article := range indexer.articles {
		ids[article.ID] = true
	}
	if !ids["article-1"] || !ids["article-2"] {
		t.Errorf("indexed article IDs = %v, want article-1 and article-2", ids)
	}
}

func TestBackfillIndexWithoutStoredArticles(t *testing.T) {
	dbPath := newTestDBPath(t)

	seed, err := storage.NewBoltStore(dbPath, false)
	if err != nil {
		t.Fatalf("creating database: %v", err)
	}
	if err := seed.Close(); err != nil {
		t.Fatalf("closing database: %v", err)
	}

	indexer := &fakeIndexer{}
	if err := backfillIndex(context.Background(), storage.NewBoltReader(dbPath), indexer); err != nil {
		t.Fatalf("backfillIndex() error: %v", err)
	}

	if len(indexer.articles) != 0 {
		t.Errorf("indexed %d articles from an empty database, want 0", len(indexer.articles))
	}
}
