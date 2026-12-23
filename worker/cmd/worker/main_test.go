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
