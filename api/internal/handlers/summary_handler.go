package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/abuft/go-news/domain"
	"github.com/abuft/go-news/summarizer"
)

// summaryTimeout is how long the LLM may take to answer. Local CPU-only
// inference of a few hundred tokens can take several minutes, so the budget is
// deliberately generous.
const summaryTimeout = 5 * time.Minute

type SummaryHandlers struct {
	// articles supplies the most recent articles summarized when the request
	// does not focus on a topic. It only needs read access, so the API can pass
	// its short-lived BoltReader.
	articles domain.ArticleReader
	// searcher finds the articles a topic-focused summary is based on. It is
	// nil when the search services were unavailable at startup.
	searcher domain.Searchable
	// summarizer generates the summary. It is nil when the LLM could not be
	// initialized.
	summarizer *summarizer.Summarizer
	// timeout bounds a single summarization request.
	timeout time.Duration
}

// NewSummaryHandlers returns SummaryHandlers that read articles from articles.
// searcher selects articles for topic-focused summaries and summarizer writes
// the summary text; both may be nil, in which case the matching requests answer
// 503 Service Unavailable.
func NewSummaryHandlers(articles domain.ArticleReader, searcher domain.Searchable, summarizer *summarizer.Summarizer) *SummaryHandlers {
	return &SummaryHandlers{
		articles:   articles,
		searcher:   searcher,
		summarizer: summarizer,
		timeout:    summaryTimeout,
	}
}

type SummaryResponse struct {
	Summary      string    `json:"summary"`
	ArticleCount int       `json:"article_count"`
	FocusTopic   string    `json:"focus_topic,omitempty"`
	GeneratedAt  time.Time `json:"generated_at"`
}

// HandleSummary handles GET /summary
//
// Query Parameters:
//
//	prompt=<topic> - find articles about this topic via vector search, then summarize
//	count=<n>      - number of articles to summarize (default: 10, max: 20)
func (sh *SummaryHandlers) HandleSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Summaries need the LLM; report a clear status instead of a 404 when it
	// could not be initialized at startup.
	if sh.summarizer == nil {
		http.Error(w, "summarization is unavailable", http.StatusServiceUnavailable)
		return
	}

	prompt := strings.TrimSpace(r.URL.Query().Get("prompt"))
	count := 10
	if s := r.URL.Query().Get("count"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 && n <= 20 {
			count = n
		}
	}

	// The budget is generous because local CPU-only inference is slow; when it
	// is exhausted the request is reported as 504 instead of an empty summary.
	ctx, cancel := context.WithTimeout(r.Context(), sh.timeout)
	defer cancel()

	var articles []*domain.Article
	if prompt != "" {
		// Topic-focused summaries need the search store to select the
		// articles; report a clear status when it is unavailable.
		if sh.searcher == nil {
			http.Error(w, "semantic search is unavailable", http.StatusServiceUnavailable)
			return
		}

		// Query-focused path: delegate to Searchable, which internally
		// embeds the query string, queries Qdrant, and fetches full
		// articles from Storage (bbolt)
		results, err := sh.searcher.Search(ctx, prompt, count)
		if err != nil {
			log.Printf("Error searching articles: %v", err)
			http.Error(w, "Failed to search articles: "+err.Error(), http.StatusInternalServerError)
			return
		}
		articles = make([]*domain.Article, 0, len(results))
		for _, result := range results {
			articles = append(articles, result.Article)
		}
	} else {
		// General path: fetch the most recent articles from the reader
		var err error
		articles, err = sh.articles.GetRecent(count)
		if err != nil {
			log.Printf("Error fetching recent articles: %v", err)
			http.Error(w, "Failed to fetch recent articles: "+err.Error(), http.StatusInternalServerError)
			return
		}
	}

	if len(articles) == 0 {
		http.Error(w, "No articles found for summarization", http.StatusNotFound)
		return
	}

	summarizeStart := time.Now()
	summary, err := sh.summarizer.Summarize(ctx, articles, prompt)
	if err != nil {
		log.Printf("Error summarizing articles: %v", err)
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			http.Error(w, fmt.Sprintf("Summarization timed out after %s, the model may need more time on this hardware", sh.timeout),
				http.StatusGatewayTimeout)
		case errors.Is(err, summarizer.ErrEmptySummary):
			http.Error(w, "Summarization model returned an empty response", http.StatusBadGateway)
		default:
			http.Error(w, "Failed to summarize articles: "+err.Error(), http.StatusInternalServerError)
		}
		return
	}

	log.Printf("summary: %d articles, topic=%q, generated in %s", len(articles), prompt, time.Since(summarizeStart))

	w.Header().Set("Content-Type", "application/json")
	response := SummaryResponse{
		Summary:      summary,
		ArticleCount: len(articles),
		FocusTopic:   prompt,
		GeneratedAt:  time.Now(),
	}
	if err := json.NewEncoder(w).Encode(response); err != nil {
		log.Printf("Error encoding summary response: %v", err)
		http.Error(w, "Failed to encode summary response: "+err.Error(), http.StatusInternalServerError)
		return
	}
}
