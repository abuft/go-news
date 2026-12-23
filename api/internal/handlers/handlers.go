// Package handlers contains the HTTP handlers that expose stored articles over
// the API.
package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/abuft/go-news/domain"
)

// Handlers serves the API's HTTP endpoints using an article reader.
type Handlers struct {
	// articles is the read-only article source used to answer requests.
	articles domain.ArticleReader
}

// New returns Handlers that read articles from articles.
func New(articles domain.ArticleReader) *Handlers {
	return &Handlers{
		articles: articles,
	}
}

// RegisterRoutes registers the API's routes on mux.
func (h *Handlers) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/articles", h.articlesHandler)
}

// articlesHandler handles GET /articles and responds with a JSON array of the
// most recent articles. The number of articles can be limited with the "count"
// query parameter and defaults to 10.
func (h *Handlers) articlesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Default to ten articles unless a valid positive count is provided.
	n := 10
	if countStr := r.URL.Query().Get("count"); countStr != "" {
		if count, err := strconv.Atoi(countStr); err == nil && count > 0 {
			n = count
		}
	}

	articles, err := h.articles.GetRecent(n)
	if err != nil {
		http.Error(w, "failed to load articles", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(articles); err != nil {
		http.Error(w, "failed to encode response", http.StatusInternalServerError)
		return
	}
}
