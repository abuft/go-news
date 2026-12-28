package reader

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>Test Feed</title>
    <description>Test description</description>
    <link>https://example.com</link>
    <item>
      <title>First article</title>
      <description>First description</description>
      <link>https://example.com/first</link>
      <guid>article-1</guid>
      <pubDate>Wed, 23 Dec 2026 12:00:00 GMT</pubDate>
    </item>
    <item>
      <title>Second article</title>
      <description>Second description</description>
      <link>https://example.com/second</link>
      <guid>article-2</guid>
    </item>
  </channel>
</rss>`

// newFeedServer serves body as an RSS document.
func newFeedServer(t *testing.T, body string) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)

	return server
}

func TestFetchFeed(t *testing.T) {
	server := newFeedServer(t, testRSS)

	feed, err := NewRSSReader().FetchFeed(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("FetchFeed() error: %v", err)
	}

	if feed.Title != "Test Feed" {
		t.Errorf("Title = %q, want %q", feed.Title, "Test Feed")
	}
	if feed.Description != "Test description" {
		t.Errorf("Description = %q, want %q", feed.Description, "Test description")
	}
	if feed.Link != "https://example.com" {
		t.Errorf("Link = %q, want %q", feed.Link, "https://example.com")
	}
	if len(feed.Articles) != 2 {
		t.Fatalf("feed contains %d articles, want 2", len(feed.Articles))
	}

	first := feed.Articles[0]
	if first.ID != "article-1" {
		t.Errorf("first article ID = %q, want %q", first.ID, "article-1")
	}
	if first.Title != "First article" {
		t.Errorf("first article Title = %q, want %q", first.Title, "First article")
	}
	if first.Description != "First description" {
		t.Errorf("first article Description = %q, want %q", first.Description, "First description")
	}
	if first.Link != "https://example.com/first" {
		t.Errorf("first article Link = %q, want %q", first.Link, "https://example.com/first")
	}
	if first.FeedTitle != "Test Feed" {
		t.Errorf("first article FeedTitle = %q, want %q", first.FeedTitle, "Test Feed")
	}
	wantPublished := time.Date(2026, time.December, 23, 12, 0, 0, 0, time.UTC)
	if first.Published == nil {
		t.Fatalf("first article Published = nil, want %v", wantPublished)
	}
	if !first.Published.Equal(wantPublished) {
		t.Errorf("first article Published = %v, want %v", first.Published, wantPublished)
	}

	second := feed.Articles[1]
	if second.ID != "article-2" {
		t.Errorf("second article ID = %q, want %q", second.ID, "article-2")
	}
	if second.Published != nil {
		t.Errorf("second article Published = %v, want nil", second.Published)
	}
}

func TestFetchFeedHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "feed not found", http.StatusNotFound)
	}))
	t.Cleanup(server.Close)

	if _, err := NewRSSReader().FetchFeed(context.Background(), server.URL); err == nil {
		t.Fatal("FetchFeed() error = nil, want error for HTTP 404")
	}
}

func TestFetchFeedInvalidDocument(t *testing.T) {
	server := newFeedServer(t, "this is not a feed")

	if _, err := NewRSSReader().FetchFeed(context.Background(), server.URL); err == nil {
		t.Fatal("FetchFeed() error = nil, want error for an unparseable document")
	}
}

func TestFetchFeedUsesLinkOrGeneratedArticleID(t *testing.T) {
	body := `<?xml version="1.0"?>
<rss version="2.0"><channel>
<title>Test Feed</title><link>https://example.com</link>
<item><title>Link fallback</title><link>https://example.com/link-fallback</link></item>
<item><title>Generated fallback</title><description>No guid or link</description></item>
</channel></rss>`
	server := newFeedServer(t, body)

	feed, err := NewRSSReader().FetchFeed(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("FetchFeed() error: %v", err)
	}
	if len(feed.Articles) != 2 {
		t.Fatalf("feed contains %d articles, want 2", len(feed.Articles))
	}
	if feed.Articles[0].ID != "https://example.com/link-fallback" {
		t.Errorf("link fallback ID = %q, want link", feed.Articles[0].ID)
	}
	if feed.Articles[1].ID == "" || !strings.HasPrefix(feed.Articles[1].ID, "generated:") {
		t.Errorf("generated fallback ID = %q, want generated: prefix", feed.Articles[1].ID)
	}
}

func TestFetchFeedContextCanceled(t *testing.T) {
	server := newFeedServer(t, testRSS)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := NewRSSReader().FetchFeed(ctx, server.URL); err == nil {
		t.Fatal("FetchFeed() error = nil, want error for a canceled context")
	}
}
