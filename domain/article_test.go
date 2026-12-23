package domain

import (
	"encoding/json"
	"testing"
	"time"
)

// TestArticleJSONShape locks down the JSON representation of Article. This is
// the format storage persists to the database and the API sends to clients.
func TestArticleJSONShape(t *testing.T) {
	published := time.Date(2026, time.December, 23, 12, 0, 0, 0, time.UTC)
	article := Article{
		ID:          "article-1",
		Title:       "Headline",
		Description: "Summary",
		Link:        "https://example.com/article-1",
		Published:   &published,
		FeedTitle:   "Example News",
	}

	data, err := json.Marshal(article)
	if err != nil {
		t.Fatalf("failed to marshal article: %v", err)
	}

	want := `{"ID":"article-1","Title":"Headline","Description":"Summary","Link":"https://example.com/article-1","Published":"2026-12-23T12:00:00Z","FeedTitle":"Example News"}`
	if string(data) != want {
		t.Fatalf("unexpected JSON:\n got: %s\nwant: %s", data, want)
	}

	var decoded Article
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("failed to unmarshal article: %v", err)
	}

	if decoded.ID != article.ID {
		t.Errorf("decoded ID = %q, want %q", decoded.ID, article.ID)
	}
	if decoded.Title != article.Title {
		t.Errorf("decoded Title = %q, want %q", decoded.Title, article.Title)
	}
	if decoded.Description != article.Description {
		t.Errorf("decoded Description = %q, want %q", decoded.Description, article.Description)
	}
	if decoded.Link != article.Link {
		t.Errorf("decoded Link = %q, want %q", decoded.Link, article.Link)
	}
	if decoded.FeedTitle != article.FeedTitle {
		t.Errorf("decoded FeedTitle = %q, want %q", decoded.FeedTitle, article.FeedTitle)
	}
	if decoded.Published == nil {
		t.Fatalf("decoded Published = nil, want %v", published)
	}
	if !decoded.Published.Equal(published) {
		t.Errorf("decoded Published = %v, want %v", decoded.Published, published)
	}
}

// TestArticleJSONNilPublished verifies that an article without a publication
// date is encoded with a null date and decodes back to a nil pointer.
func TestArticleJSONNilPublished(t *testing.T) {
	data, err := json.Marshal(Article{ID: "article-2", Title: "No date"})
	if err != nil {
		t.Fatalf("failed to marshal article: %v", err)
	}

	want := `{"ID":"article-2","Title":"No date","Description":"","Link":"","Published":null,"FeedTitle":""}`
	if string(data) != want {
		t.Fatalf("unexpected JSON:\n got: %s\nwant: %s", data, want)
	}

	var decoded Article
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("failed to unmarshal article: %v", err)
	}
	if decoded.Published != nil {
		t.Errorf("decoded Published = %v, want nil", decoded.Published)
	}
}
