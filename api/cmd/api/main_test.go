package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abuft/go-news/domain"
)

// stubReader is an in-memory domain.ArticleReader.
type stubReader struct {
	articles []*domain.Article
}

func (s stubReader) GetRecent(n int) ([]*domain.Article, error) {
	if n > len(s.articles) {
		n = len(s.articles)
	}
	return s.articles[:n], nil
}

func (s stubReader) GetByID(id string) (*domain.Article, error) {
	for _, article := range s.articles {
		if article.ID == id {
			return article, nil
		}
	}
	return nil, nil
}

// stubSearchable returns a single canned match.
type stubSearchable struct{}

func (stubSearchable) Search(context.Context, string, int) ([]*domain.SearchResult, error) {
	return []*domain.SearchResult{{
		Article: &domain.Article{ID: "article-1", Title: "First"},
		Score:   0.9,
	}}, nil
}

func serve(t *testing.T, method, target string, searchable domain.Searchable) *httptest.ResponseRecorder {
	t.Helper()

	reader := stubReader{articles: []*domain.Article{{ID: "article-1", Title: "First"}}}
	rec := httptest.NewRecorder()
	newMux(reader, searchable, nil).ServeHTTP(rec, httptest.NewRequest(method, target, nil))

	return rec
}

func TestMuxServesExplorer(t *testing.T) {
	rec := serve(t, http.MethodGet, "/", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", got)
	}
	if !strings.Contains(rec.Body.String(), "go-news explorer") {
		t.Error("explorer page does not contain its title")
	}
}

func TestMuxServesDocs(t *testing.T) {
	rec := serve(t, http.MethodGet, "/docs/", nil)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", got)
	}
	if !strings.Contains(rec.Body.String(), `src="../js/docs.js"`) {
		t.Error("docs page does not load the OpenAPI renderer")
	}

	redirect := serve(t, http.MethodGet, "/docs", nil)
	if redirect.Code != http.StatusMovedPermanently {
		t.Errorf("/docs status = %d, want %d", redirect.Code, http.StatusMovedPermanently)
	}
	if got := redirect.Header().Get("Location"); got != "docs/" {
		t.Errorf("/docs redirect Location = %q, want %q", got, "docs/")
	}
}

func TestMuxServesOpenAPISpecs(t *testing.T) {
	jsonRec := serve(t, http.MethodGet, "/openapi.json", nil)

	if jsonRec.Code != http.StatusOK {
		t.Fatalf("/openapi.json status = %d, want %d", jsonRec.Code, http.StatusOK)
	}
	if got := jsonRec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("/openapi.json Content-Type = %q, want application/json", got)
	}

	var spec struct {
		OpenAPI string                     `json:"openapi"`
		Paths   map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(jsonRec.Body.Bytes(), &spec); err != nil {
		t.Fatalf("decoding /openapi.json: %v", err)
	}
	if spec.OpenAPI != "3.0.3" {
		t.Errorf("openapi = %q, want %q", spec.OpenAPI, "3.0.3")
	}
	if _, ok := spec.Paths["/search"]; !ok {
		t.Error("/openapi.json does not document /search")
	}

	yamlRec := serve(t, http.MethodGet, "/openapi.yaml", nil)

	if yamlRec.Code != http.StatusOK {
		t.Fatalf("/openapi.yaml status = %d, want %d", yamlRec.Code, http.StatusOK)
	}
	if got := yamlRec.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/yaml") {
		t.Errorf("/openapi.yaml Content-Type = %q, want application/yaml", got)
	}
	if !strings.HasPrefix(yamlRec.Body.String(), "openapi: 3.0.3") {
		t.Error("/openapi.yaml does not start with the OpenAPI version")
	}
}

func TestMuxServesArticles(t *testing.T) {
	for _, target := range []string{"/articles?count=1", "/articles/recent?limit=1"} {
		t.Run(target, func(t *testing.T) {
			rec := serve(t, http.MethodGet, target, nil)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
			}

			var articles []*domain.Article
			if err := json.Unmarshal(rec.Body.Bytes(), &articles); err != nil {
				t.Fatalf("decoding response: %v", err)
			}
			if len(articles) != 1 || articles[0].ID != "article-1" {
				t.Errorf("articles = %+v, want article-1", articles)
			}
		})
	}
}

func TestMuxSearch(t *testing.T) {
	rec := serve(t, http.MethodGet, "/search?q=first", stubSearchable{})

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), "article-1") {
		t.Error("search response does not contain the match")
	}

	unavailable := serve(t, http.MethodGet, "/search?q=first", nil)
	if unavailable.Code != http.StatusServiceUnavailable {
		t.Errorf("unavailable search status = %d, want %d",
			unavailable.Code, http.StatusServiceUnavailable)
	}
}

func TestMuxSummaryUnavailable(t *testing.T) {
	// newMux is called with a nil summarizer by serve, so the route must
	// answer 503 instead of panicking or falling through to the web UI.
	rec := serve(t, http.MethodGet, "/summary", nil)

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
	if body := rec.Body.String(); !strings.Contains(body, "summarization is unavailable") {
		t.Errorf("body = %q, want it to mention that summarization is unavailable", body)
	}
}

func TestMuxMethodNotAllowed(t *testing.T) {
	tests := []struct {
		name   string
		method string
		target string
	}{
		{name: "search", method: http.MethodPost, target: "/search?q=first"},
		{name: "summary", method: http.MethodPost, target: "/summary"},
		{name: "openapi json", method: http.MethodPost, target: "/openapi.json"},
		{name: "openapi yaml", method: http.MethodPost, target: "/openapi.yaml"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(t, tt.method, tt.target, stubSearchable{})

			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
			}
		})
	}
}

func TestMuxUnknownPathReturnsNotFound(t *testing.T) {
	rec := serve(t, http.MethodGet, "/missing.js", nil)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}
