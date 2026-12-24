package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/abuft/go-news/domain"
)

// defaultArticleCount is the number of articles returned when the request does
// not provide a valid limit.
const defaultArticleCount = 10

// ArticleHandler serves the article endpoints of the API.
type ArticleHandler struct {
	// articles is the read-only article source used to answer requests.
	articles domain.ArticleReader
}

// NewArticleHandlers returns an ArticleHandler that reads articles from
// articles.
func NewArticleHandlers(articles domain.ArticleReader) *ArticleHandler {
	return &ArticleHandler{
		articles: articles,
	}
}

// HandleArticles handles GET /articles and responds with a JSON array of the
// most recent articles. The number of articles can be limited with the "count"
// query parameter and defaults to 10.
func (h *ArticleHandler) HandleArticles(w http.ResponseWriter, r *http.Request) {
	h.serveRecent(w, r, "count", "limit")
}

// HandleRecent handles GET /articles/recent and responds with a JSON array of
// the most recent articles. The number of articles can be limited with the
// "limit" query parameter and defaults to 10.
func (h *ArticleHandler) HandleRecent(w http.ResponseWriter, r *http.Request) {
	h.serveRecent(w, r, "limit", "count")
}

// serveRecent writes the most recent articles as JSON. The limit is read from
// the first non-empty query parameter named in params, falling back to
// defaultArticleCount when the parameter is missing or invalid.
func (h *ArticleHandler) serveRecent(w http.ResponseWriter, r *http.Request, params ...string) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	n := parseArticleLimit(r, params...)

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

// parseArticleLimit returns the first positive integer found in the query
// parameters named in params. It returns defaultArticleCount when none of the
// parameters is present or when the first present value is invalid.
func parseArticleLimit(r *http.Request, params ...string) int {
	query := r.URL.Query()

	for _, param := range params {
		value := query.Get(param)
		if value == "" {
			continue
		}

		n, err := strconv.Atoi(value)
		if err != nil || n <= 0 {
			return defaultArticleCount
		}

		return n
	}

	return defaultArticleCount
}
