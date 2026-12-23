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

// fakeReader is an in-memory domain.ArticleReader that records the requested
// article count.
type fakeReader struct {
	articles []*domain.Article
	err      error
	lastN    int
}

func (f *fakeReader) GetRecent(n int) ([]*domain.Article, error) {
	f.lastN = n
	if f.err != nil {
		return nil, f.err
	}
	if n > len(f.articles) {
		n = len(f.articles)
	}
	return f.articles[:n], nil
}

func (f *fakeReader) GetByID(id string) (*domain.Article, error) {
	for _, article := range f.articles {
		if article.ID == id {
			return article, nil
		}
	}
	return nil, nil
}

// serveArticles routes a request through the real mux and returns the recorded
// response.
func serveArticles(t *testing.T, reader domain.ArticleReader, method, target string) *httptest.ResponseRecorder {
	t.Helper()

	mux := http.NewServeMux()
	New(reader).RegisterRoutes(mux)

	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	return rec
}

func TestArticlesHandlerReturnsJSON(t *testing.T) {
	reader := &fakeReader{articles: []*domain.Article{
		{ID: "article-1", Title: "First"},
		{ID: "article-2", Title: "Second"},
	}}

	rec := serveArticles(t, reader, http.MethodGet, "/articles?count=2")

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

func TestArticlesHandlerDefaultCount(t *testing.T) {
	reader := &fakeReader{}

	rec := serveArticles(t, reader, http.MethodGet, "/articles")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if reader.lastN != 10 {
		t.Errorf("GetRecent called with n = %d, want 10", reader.lastN)
	}
}

func TestArticlesHandlerCountParsing(t *testing.T) {
	tests := []struct {
		name  string
		query string
		want  int
	}{
		{name: "valid count", query: "?count=3", want: 3},
		{name: "zero falls back to default", query: "?count=0", want: 10},
		{name: "negative falls back to default", query: "?count=-5", want: 10},
		{name: "non-numeric falls back to default", query: "?count=abc", want: 10},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := &fakeReader{}

			rec := serveArticles(t, reader, http.MethodGet, "/articles"+tt.query)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
			}
			if reader.lastN != tt.want {
				t.Errorf("GetRecent called with n = %d, want %d", reader.lastN, tt.want)
			}
		})
	}
}

func TestArticlesHandlerMethodNotAllowed(t *testing.T) {
	rec := serveArticles(t, &fakeReader{}, http.MethodPost, "/articles")

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
	}
}

func TestArticlesHandlerStorageError(t *testing.T) {
	reader := &fakeReader{err: errors.New("storage unavailable")}

	rec := serveArticles(t, reader, http.MethodGet, "/articles")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if body := rec.Body.String(); !strings.Contains(body, "failed to load articles") {
		t.Errorf("body = %q, want it to mention the load failure", body)
	}
}
