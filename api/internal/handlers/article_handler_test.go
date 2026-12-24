package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abuft/go-news/domain"
)

// serveArticleRoutes routes a request through a mux with the article routes
// registered and returns the recorded response.
func serveArticleRoutes(t *testing.T, reader domain.ArticleReader, method, target string) *httptest.ResponseRecorder {
	t.Helper()

	h := NewArticleHandlers(reader)

	mux := http.NewServeMux()
	mux.HandleFunc("/articles", h.HandleArticles)
	mux.HandleFunc("/articles/recent", h.HandleRecent)

	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	return rec
}

func TestHandleArticlesReturnsJSON(t *testing.T) {
	reader := &fakeReader{articles: []*domain.Article{
		{ID: "article-1", Title: "First"},
		{ID: "article-2", Title: "Second"},
	}}

	rec := serveArticleRoutes(t, reader, http.MethodGet, "/articles?count=2")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want %q", got, "application/json")
	}

	var got []*domain.Article
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decoding response body: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("response contains %d articles, want 2", len(got))
	}
	if got[0].ID != "article-1" || got[1].ID != "article-2" {
		t.Errorf("article IDs = [%s %s], want [article-1 article-2]", got[0].ID, got[1].ID)
	}
	if reader.lastN != 2 {
		t.Errorf("GetRecent called with n = %d, want 2", reader.lastN)
	}
}

func TestHandleRecentReturnsJSON(t *testing.T) {
	reader := &fakeReader{articles: []*domain.Article{
		{ID: "article-1", Title: "First"},
		{ID: "article-2", Title: "Second"},
	}}

	rec := serveArticleRoutes(t, reader, http.MethodGet, "/articles/recent?limit=1")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}

	var got []*domain.Article
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decoding response body: %v", err)
	}
	if len(got) != 1 || got[0].ID != "article-1" {
		t.Fatalf("response = %+v, want only article-1", got)
	}
	if reader.lastN != 1 {
		t.Errorf("GetRecent called with n = %d, want 1", reader.lastN)
	}
}

func TestHandleRecentDefaults(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  int
	}{
		{name: "no limit", query: "", want: 10},
		{name: "zero falls back to default", query: "?limit=0", want: 10},
		{name: "negative falls back to default", query: "?limit=-1", want: 10},
		{name: "non-numeric falls back to default", query: "?limit=abc", want: 10},
		{name: "count works as an alias", query: "?count=3", want: 3},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &fakeReader{}

			rec := serveArticleRoutes(t, reader, http.MethodGet, "/articles/recent"+tt.query)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
			}
			if reader.lastN != tt.want {
				t.Errorf("GetRecent called with n = %d, want %d", reader.lastN, tt.want)
			}
		})
	}
}

func TestArticleHandlerMethodNotAllowed(t *testing.T) {
	for _, target := range []string{"/articles", "/articles/recent"} {
		t.Run(target, func(t *testing.T) {
			rec := serveArticleRoutes(t, &fakeReader{}, http.MethodPost, target)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
			}
		})
	}
}

func TestArticleHandlerStorageError(t *testing.T) {
	for _, target := range []string{"/articles", "/articles/recent"} {
		t.Run(target, func(t *testing.T) {
			reader := &fakeReader{err: errors.New("storage unavailable")}

			rec := serveArticleRoutes(t, reader, http.MethodGet, target)

			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
			}
			if body := rec.Body.String(); !strings.Contains(body, "failed to load articles") {
				t.Errorf("body = %q, want it to mention the load failure", body)
			}
		})
	}
}
