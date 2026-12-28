package summarizer

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/abuft/go-news/domain"
	"github.com/tmc/langchaingo/llms"
	"github.com/tmc/langchaingo/llms/ollama"
)

// ErrEmptySummary is returned when the model finishes without producing any
// summary text. On slow hardware this usually means the request deadline fired
// while the model was still generating: langchaingo's Ollama client does not
// report errors while reading the response body, so a canceled request comes
// back as an empty response with a nil error.
var ErrEmptySummary = errors.New("model returned an empty summary")

type Config struct {
	OllamaURL string // e.g. "http://localhost:11434"
	Model     string // e.g. "llama3.2:1b"
}

// DefaultConfig returns the default Ollama configuration. The 1B model is
// small enough to produce summaries in well under a minute on CPU-only
// hardware; pick a larger model here for higher-quality output.
func DefaultConfig() Config {
	return Config{
		OllamaURL: "http://localhost:11434",
		Model:     "llama3.2:1b",
	}
}

type Summarizer struct {
	llm llms.Model
}

func New(config Config) (*Summarizer, error) {
	llm, err := ollama.New(
		ollama.WithServerURL(config.OllamaURL),
		ollama.WithModel(config.Model),
	)

	if err != nil {
		return nil, fmt.Errorf("failed to create Ollama LLM: %w", err)
	}

	return &Summarizer{
		llm: llm,
	}, nil
}

// Summarize generates a natural language summary of the provided articles
func (s *Summarizer) Summarize(ctx context.Context, articles []*domain.Article, focusTopic string) (string, error) {
	if len(articles) == 0 {
		return "", fmt.Errorf("no articles provided for summarization")
	}

	result, err := llms.GenerateFromSinglePrompt(
		ctx,
		s.llm,
		s.buildPrompt(articles, focusTopic),
		llms.WithTemperature(0.7),
		llms.WithMaxTokens(300),
	)
	if err != nil {
		return "", fmt.Errorf("failed to generate summary: %w", err)
	}

	// langchaingo ignores read errors on the response body, so a request that
	// is canceled mid-generation (for example by a deadline) can surface as an
	// empty response with a nil error. Report the cancellation instead of
	// returning a silently empty summary.
	if ctxErr := ctx.Err(); ctxErr != nil {
		return "", fmt.Errorf("failed to generate summary: %w", ctxErr)
	}

	summary := strings.TrimSpace(result)
	if summary == "" {
		return "", ErrEmptySummary
	}

	return summary, nil
}

const topicPrompt = `You are summarizing news articles related to: "%[1]s"

Focus on information relevant to "%[1]s". Create a cohesive summary that answers
what's new or important about this topic. If articles cover different aspects
organize your summary logically.`

const generalPrompt = `You are summarizing recent news articles.

Create a brief news digest covering the key stories. If articles are related,
connect them. If they cover different topics, mention each briefly.
Keep it concise and informative.`

func (s *Summarizer) buildPrompt(articles []*domain.Article, focusTopic string) string {
	var sb strings.Builder

	if focusTopic != "" {
		fmt.Fprintf(&sb, topicPrompt, focusTopic)
	} else {
		sb.WriteString(generalPrompt)
	}

	sb.WriteString("\n\nArticles to summarize:\n\n")
	for i, article := range articles {
		fmt.Fprintf(&sb, "%d. Title: %s\n", i+1, article.Title)
		if article.Description != "" {
			fmt.Fprintf(&sb, "   Summary: %s\n", article.Description)
		}
	}

	sb.WriteString("Your summary (2-3 paragraphs): \n")
	return sb.String()
}
