package summarizer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/abuft/go-news/domain"
	"github.com/tmc/langchaingo/llms"
)

// fakeModel is an llms.Model with canned output.
type fakeModel struct {
	content string
	err     error
	// wait blocks until the context is done before answering, mimicking a
	// generation that outlives the request deadline.
	wait bool
}

func (m fakeModel) GenerateContent(ctx context.Context, _ []llms.MessageContent, _ ...llms.CallOption) (*llms.ContentResponse, error) {
	if m.wait {
		<-ctx.Done()
		// langchaingo's Ollama client returns an empty choice and a nil error
		// when the response body read is interrupted.
		return &llms.ContentResponse{Choices: []*llms.ContentChoice{{Content: ""}}}, nil
	}
	if m.err != nil {
		return nil, m.err
	}

	return &llms.ContentResponse{Choices: []*llms.ContentChoice{{Content: m.content}}}, nil
}

func (m fakeModel) Call(context.Context, string, ...llms.CallOption) (string, error) {
	return "", errors.New("not implemented")
}

func testArticles() []*domain.Article {
	return []*domain.Article{{ID: "article-1", Title: "First", Description: "Desc"}}
}

func TestSummarizeTrimsResponse(t *testing.T) {
	s := &Summarizer{llm: fakeModel{content: "  a digest  \n"}}

	got, err := s.Summarize(context.Background(), testArticles(), "")
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if got != "a digest" {
		t.Errorf("summary = %q, want %q", got, "a digest")
	}
}

func TestSummarizeEmptyResponseIsError(t *testing.T) {
	s := &Summarizer{llm: fakeModel{content: " \n\t "}}

	_, err := s.Summarize(context.Background(), testArticles(), "")
	if !errors.Is(err, ErrEmptySummary) {
		t.Fatalf("error = %v, want ErrEmptySummary", err)
	}
}

func TestSummarizeCanceledContextIsError(t *testing.T) {
	s := &Summarizer{llm: fakeModel{wait: true}}

	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()

	_, err := s.Summarize(ctx, testArticles(), "")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want it to wrap context.DeadlineExceeded", err)
	}
}

func TestSummarizeRequiresArticles(t *testing.T) {
	s := &Summarizer{llm: fakeModel{content: "unused"}}

	if _, err := s.Summarize(context.Background(), nil, ""); err == nil {
		t.Fatal("Summarize with no articles returned no error")
	}
}
