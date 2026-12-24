package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/abuft/go-news/domain"
)

type SearchHandlers struct {
	searchable domain.Searchable
}

func NewSearchHandlers(searchable domain.Searchable) *SearchHandlers {
	return &SearchHandlers{
		searchable: searchable,
	}
}

func (sh *SearchHandlers) HandleSearch(w http.ResponseWriter, r *http.Request) {
	// Parse the query parameter from the request
	query := r.URL.Query().Get("q")
	if query == "" {
		http.Error(w, "Missing query parameter 'q'", http.StatusBadRequest)
		return
	}

	limitStr := r.URL.Query().Get("limit")
	limit := 10 // Default limit
	if limitStr != "" {
		var err error
		limit, err = strconv.Atoi(limitStr)
		if err != nil || limit <= 0 {
			http.Error(w, "Invalid limit parameter", http.StatusBadRequest)
			return
		}
	}

	// Perform the search using the searchable interface
	results, err := sh.searchable.Search(r.Context(), query, limit)
	if err != nil {
		http.Error(w, fmt.Sprintf("Search error: %v", err), http.StatusInternalServerError)
		return
	}

	// Return the search results as JSON
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(results); err != nil {
		http.Error(w, fmt.Sprintf("Failed to encode results: %v", err), http.StatusInternalServerError)
		return
	}
}
