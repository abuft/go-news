package storage_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/abuft/go-news/domain"
	"github.com/abuft/go-news/storage"
)

// newStore creates a read-write BoltStore in a temporary directory and closes
// it when the test finishes.
func newStore(t *testing.T) *storage.BoltStore {
	t.Helper()

	path := filepath.Join(t.TempDir(), "articles.db")
	store, err := storage.NewBoltStore(path, false)
	if err != nil {
		t.Fatalf("NewBoltStore(%q) error: %v", path, err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("closing store: %v", err)
		}
	})

	return store
}

func newArticle(id, title string, published *time.Time) *domain.Article {
	return &domain.Article{
		ID:        id,
		Title:     title,
		Published: published,
	}
}

func timePtr(value time.Time) *time.Time {
	return &value
}

func TestAddArticlesAndGetByID(t *testing.T) {
	store := newStore(t)
	published := time.Date(2026, time.December, 23, 12, 0, 0, 0, time.UTC)
	article := &domain.Article{
		ID:          "article-1",
		Title:       "Headline",
		Description: "Summary",
		Link:        "https://example.com/article-1",
		Published:   &published,
		FeedTitle:   "Example News",
	}

	if err := store.AddArticles(context.Background(), []*domain.Article{article}); err != nil {
		t.Fatalf("AddArticles() error: %v", err)
	}

	got, err := store.GetByID(article.ID)
	if err != nil {
		t.Fatalf("GetByID(%q) error: %v", article.ID, err)
	}
	if got == nil {
		t.Fatalf("GetByID(%q) = nil, want article", article.ID)
	}
	if got.Title != article.Title {
		t.Errorf("Title = %q, want %q", got.Title, article.Title)
	}
	if got.Description != article.Description {
		t.Errorf("Description = %q, want %q", got.Description, article.Description)
	}
	if got.Link != article.Link {
		t.Errorf("Link = %q, want %q", got.Link, article.Link)
	}
	if got.FeedTitle != article.FeedTitle {
		t.Errorf("FeedTitle = %q, want %q", got.FeedTitle, article.FeedTitle)
	}
	if got.Published == nil || !got.Published.Equal(published) {
		t.Errorf("Published = %v, want %v", got.Published, published)
	}
}

func TestAddArticlesOverwritesExistingArticle(t *testing.T) {
	store := newStore(t)

	if err := store.AddArticles(context.Background(), []*domain.Article{newArticle("article-1", "Old title", nil)}); err != nil {
		t.Fatalf("first AddArticles() error: %v", err)
	}
	if err := store.AddArticles(context.Background(), []*domain.Article{newArticle("article-1", "New title", nil)}); err != nil {
		t.Fatalf("second AddArticles() error: %v", err)
	}

	got, err := store.GetByID("article-1")
	if err != nil {
		t.Fatalf("GetByID() error: %v", err)
	}
	if got == nil {
		t.Fatal("GetByID() = nil, want article")
	}
	if got.Title != "New title" {
		t.Errorf("Title = %q, want %q", got.Title, "New title")
	}
}

func TestGetByIDNotFound(t *testing.T) {
	store := newStore(t)

	got, err := store.GetByID("missing")
	if err != nil {
		t.Fatalf("GetByID() error: %v", err)
	}
	if got != nil {
		t.Errorf("GetByID() = %+v, want nil", got)
	}
}

func TestGetRecentSortsNewestFirstAndLimitsResults(t *testing.T) {
	store := newStore(t)

	articles := []*domain.Article{
		newArticle("oldest", "Oldest", timePtr(time.Date(2026, time.December, 21, 12, 0, 0, 0, time.UTC))),
		newArticle("no-date", "No date", nil),
		newArticle("newest", "Newest", timePtr(time.Date(2026, time.December, 23, 12, 0, 0, 0, time.UTC))),
		newArticle("middle", "Middle", timePtr(time.Date(2026, time.December, 22, 12, 0, 0, 0, time.UTC))),
	}
	if err := store.AddArticles(context.Background(), articles); err != nil {
		t.Fatalf("AddArticles() error: %v", err)
	}

	recent, err := store.GetRecent(2)
	if err != nil {
		t.Fatalf("GetRecent(2) error: %v", err)
	}
	if len(recent) != 2 {
		t.Fatalf("GetRecent(2) returned %d articles, want 2", len(recent))
	}
	if recent[0].ID != "newest" || recent[1].ID != "middle" {
		t.Errorf("GetRecent(2) IDs = [%s %s], want [newest middle]", recent[0].ID, recent[1].ID)
	}

	all, err := store.GetRecent(10)
	if err != nil {
		t.Fatalf("GetRecent(10) error: %v", err)
	}
	wantOrder := []string{"newest", "middle", "oldest", "no-date"}
	if len(all) != len(wantOrder) {
		t.Fatalf("GetRecent(10) returned %d articles, want %d", len(all), len(wantOrder))
	}
	for i, want := range wantOrder {
		if all[i].ID != want {
			t.Errorf("article %d ID = %q, want %q", i, all[i].ID, want)
		}
	}
}

func TestGetRecentEmptyDatabase(t *testing.T) {
	store := newStore(t)

	got, err := store.GetRecent(5)
	if err != nil {
		t.Fatalf("GetRecent() error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("GetRecent() returned %d articles, want 0", len(got))
	}
}

func TestGetRecentRejectsNonPositiveLimit(t *testing.T) {
	store := newStore(t)

	for _, n := range []int{0, -1} {
		got, err := store.GetRecent(n)
		if err != nil {
			t.Fatalf("GetRecent(%d) error: %v", n, err)
		}
		if len(got) != 0 {
			t.Errorf("GetRecent(%d) returned %d articles, want 0", n, len(got))
		}
	}
}

func TestAddArticlesRejectsNilAndEmptyID(t *testing.T) {
	store := newStore(t)

	if err := store.AddArticles(context.Background(), []*domain.Article{nil}); err == nil {
		t.Fatal("AddArticles() with a nil article returned no error")
	}
	if err := store.AddArticles(context.Background(), []*domain.Article{{Title: "Missing ID"}}); err == nil {
		t.Fatal("AddArticles() with an empty article ID returned no error")
	}
}

func TestBoltReaderReadsWithoutHoldingTheLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "articles.db")

	writer, err := storage.NewBoltStore(path, false)
	if err != nil {
		t.Fatalf("NewBoltStore() error: %v", err)
	}
	if err := writer.AddArticles(context.Background(), []*domain.Article{newArticle("article-1", "Headline", nil)}); err != nil {
		t.Fatalf("AddArticles() error: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("closing writer: %v", err)
	}

	reader := storage.NewBoltReader(path)

	// The reader must not hold a long-lived handle: the worker has to be able
	// to open the same file for writing while the reader exists.
	concurrentWriter, err := storage.NewBoltStore(path, false)
	if err != nil {
		t.Fatalf("writer could not open database while reader exists: %v", err)
	}
	if err := concurrentWriter.Close(); err != nil {
		t.Fatalf("closing concurrent writer: %v", err)
	}

	recent, err := reader.GetRecent(1)
	if err != nil {
		t.Fatalf("GetRecent() error: %v", err)
	}
	if len(recent) != 1 || recent[0].ID != "article-1" {
		t.Fatalf("GetRecent() = %+v, want article-1", recent)
	}

	article, err := reader.GetByID("article-1")
	if err != nil {
		t.Fatalf("GetByID() error: %v", err)
	}
	if article == nil || article.Title != "Headline" {
		t.Fatalf("GetByID() = %+v, want article with title %q", article, "Headline")
	}
}
