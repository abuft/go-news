// Package handlers contains the HTTP handlers that expose stored articles over
// the API.
package handlers

import (
	"net/http"

	"github.com/abuft/go-news/domain"
)

// Handlers serves the API's HTTP endpoints using an article reader.
//
// Deprecated: use ArticleHandler, which serves both /articles and
// /articles/recent.
type Handlers struct {
	articles *ArticleHandler
}

// New returns Handlers that read articles from articles.
func New(articles domain.ArticleReader) *Handlers {
	return &Handlers{
		articles: NewArticleHandlers(articles),
	}
}

// RegisterRoutes registers the API's routes on mux.
func (h *Handlers) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/articles", h.articles.HandleArticles)
}
