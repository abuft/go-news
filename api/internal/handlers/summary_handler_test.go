package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abuft/go-news/domain"
	"github.com/abuft/go-news/summarizer"
)

// newTestSummarizer returns a Summarizer whose Ollama calls are answered by
// handler, so the tests do not need a real Ollama instance.
func newTestSummarizer(t *testing.T, handler http.HandlerFunc) *summarizer.Summarizer {
	t.Helper()

	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	s, err := summarizer.New(summarizer.Config{OllamaURL: srv.URL, Model: "llama3"})
	if err != nil {
		t.Fatalf("creating summarizer: %v", err)
	}

	return s
}

// writeChatResponse writes a minimal non-streaming Ollama chat response.
func writeChatResponse(w http.ResponseWriter, content string) {
	resp, _ := json.Marshal(map[string]any{
		"model":   "llama3",
		"message": map[string]string{"role": "assistant", "content": content},
		"done":    true,
	})
	_, _ = w.Write(resp)
}

func serveSummary(t *testing.T, h *SummaryHandlers, target string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	h.HandleSummary(rec, httptest.NewRequest(http.MethodGet, target, nil))

	return rec
}

func TestSummaryHandlerUnavailable(t *testing.T) {
	h := NewSummaryHandlers(&fakeReader{}, nil, nil)

	rec := serveSummary(t, h, "/summary")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}

func TestSummaryHandlerSummarizesRecentArticles(t *testing.T) {
	s := newTestSummarizer(t, func(w http.ResponseWriter, _ *http.Request) {
		writeChatResponse(w, "  a short digest  ")
	})
	reader := &fakeReader{articles: []*domain.Article{{ID: "article-1", Title: "First"}}}
	h := NewSummaryHandlers(reader, nil, s)

	rec := serveSummary(t, h, "/summary?count=1")

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusOK, rec.Body.String())
	}
	if reader.lastN != 1 {
		t.Errorf("GetRecent called with n = %d, want 1", reader.lastN)
	}

	var got SummaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	if got.Summary != "a short digest" {
		t.Errorf("summary = %q, want %q", got.Summary, "a short digest")
	}
	if got.ArticleCount != 1 {
		t.Errorf("article_count = %d, want 1", got.ArticleCount)
	}
}

func TestSummaryHandlerTopicRequiresSearch(t *testing.T) {
	s := newTestSummarizer(t, func(http.ResponseWriter, *http.Request) {
		t.Error("the summarizer must not be called without a search store")
	})
	h := NewSummaryHandlers(&fakeReader{articles: []*domain.Article{{ID: "article-1"}}}, nil, s)

	rec := serveSummary(t, h, "/summary?prompt=football")

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}

func TestSummaryHandlerTimeout(t *testing.T) {
	s := newTestSummarizer(t, func(_ http.ResponseWriter, r *http.Request) {
		// Consume the request body so net/http watches the connection for the
		// client's cancellation, then never answer. When the handler's deadline
		// fires, the client aborts and this context is canceled, which also lets
		// the test server shut down.
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	})
	h := NewSummaryHandlers(&fakeReader{articles: []*domain.Article{{ID: "article-1"}}}, nil, s)
	h.timeout = 25 * time.Millisecond

	rec := serveSummary(t, h, "/summary")

	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusGatewayTimeout, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, "timed out") {
		t.Errorf("body = %q, want it to mention the timeout", body)
	}
}

func TestSummaryHandlerEmptyModelResponse(t *testing.T) {
	s := newTestSummarizer(t, func(w http.ResponseWriter, _ *http.Request) {
		writeChatResponse(w, "")
	})
	h := NewSummaryHandlers(&fakeReader{articles: []*domain.Article{{ID: "article-1"}}}, nil, s)

	rec := serveSummary(t, h, "/summary")

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusBadGateway, rec.Body.String())
	}
}
