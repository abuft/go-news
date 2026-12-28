package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abuft/go-news/domain"
)

// fakeSearchable is a domain.Searchable that records its arguments.
type fakeSearchable struct {
	results   []*domain.SearchResult
	err       error
	lastQuery string
	lastLimit int
}

func (f *fakeSearchable) Search(_ context.Context, query string, limit int) ([]*domain.SearchResult, error) {
	f.lastQuery = query
	f.lastLimit = limit
	return f.results, f.err
}

func serveSearch(t *testing.T, searchable domain.Searchable, target string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	NewSearchHandlers(searchable).HandleSearch(rec, req)

	return rec
}

func TestSearchHandlerUnavailable(t *testing.T) {
	rec := serveSearch(t, nil, "/search?q=test")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	if body := rec.Body.String(); !strings.Contains(body, "unavailable") {
		t.Errorf("body = %q, want it to mention that search is unavailable", body)
	}
}

func TestSearchHandlerPassesQueryAndLimit(t *testing.T) {
	searchable := &fakeSearchable{results: []*domain.SearchResult{
		{Article: &domain.Article{ID: "article-1", Title: "First"}, Score: 0.9},
	}}

	rec := serveSearch(t, searchable, "/search?q=football&limit=3")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if searchable.lastQuery != "football" {
		t.Errorf("query = %q, want %q", searchable.lastQuery, "football")
	}
	if searchable.lastLimit != 3 {
		t.Errorf("limit = %d, want 3", searchable.lastLimit)
	}
	if body := rec.Body.String(); !strings.Contains(body, "article-1") {
		t.Errorf("body = %q, want it to contain the result article", body)
	}
}

func TestSearchHandlerDefaultLimit(t *testing.T) {
	searchable := &fakeSearchable{}

	rec := serveSearch(t, searchable, "/search?q=football")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if searchable.lastLimit != 10 {
		t.Errorf("limit = %d, want 10", searchable.lastLimit)
	}
}

func TestSearchHandlerMethodNotAllowed(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/search?q=test", nil)
	NewSearchHandlers(&fakeSearchable{}).HandleSearch(rec, req)

	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
	}
}

func TestSearchHandlerMissingQuery(t *testing.T) {
	rec := serveSearch(t, &fakeSearchable{}, "/search")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestSearchHandlerTrimsQuery(t *testing.T) {
	searchable := &fakeSearchable{}

	rec := serveSearch(t, searchable, "/search?q=%20%20football%20%20")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if searchable.lastQuery != "football" {
		t.Errorf("query = %q, want %q", searchable.lastQuery, "football")
	}
}

func TestSearchHandlerInvalidLimit(t *testing.T) {
	rec := serveSearch(t, &fakeSearchable{}, "/search?q=football&limit=abc")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestSearchHandlerSearchError(t *testing.T) {
	searchable := &fakeSearchable{err: errors.New("qdrant unavailable")}

	rec := serveSearch(t, searchable, "/search?q=football")

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if body := rec.Body.String(); !strings.Contains(body, "Search error") {
		t.Errorf("body = %q, want it to mention the search error", body)
	}
}
