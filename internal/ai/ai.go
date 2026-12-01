package ai

import (
	"context"
	"fmt"

	"github.com/allisonhere/tide/internal/config"
)

// Summarizer generates a short summary of an article.
type Summarizer interface {
	Summarize(ctx context.Context, title, content string) (string, error)
	ProviderName() string
}

// New returns the configured Summarizer, or an error if none is configured.
func New(cfg config.AIConfig) (Summarizer, error) {
	switch cfg.Provider {
	case "openai":
		if cfg.OpenAIKey == "" {
			return nil, fmt.Errorf("no OpenAI API key set")
		}
		return &openAI{key: cfg.OpenAIKey}, nil
	case "claude":
		if cfg.ClaudeKey == "" {
			return nil, fmt.Errorf("no Claude API key set")
		}
		return &claude{key: cfg.ClaudeKey}, nil
	case "gemini":
		if cfg.GeminiKey == "" {
			return nil, fmt.Errorf("no Gemini API key set")
		}
		return &gemini{key: cfg.GeminiKey}, nil
	case "ollama":
		u := cfg.OllamaURL
		if u == "" {
			u = "http://localhost:11434"
		}
		m := cfg.OllamaModel
		if m == "" {
			m = "llama3.2"
		}
		return &ollama{url: u, model: m}, nil
	default:
		return nil, fmt.Errorf("no AI provider configured")
	}
}

// Reply limits in tokens. Group replies need room for three full themes and
// their JSON.
const (
	defaultOutputTokens = 300
	groupOutputTokens   = 1000
)

type outputTokensKey struct{}

func withOutputTokens(ctx context.Context, limit int) context.Context {
	return context.WithValue(ctx, outputTokensKey{}, limit)
}

// outputTokens is the reply limit a provider should request for ctx.
func outputTokens(ctx context.Context) int {
	if limit, ok := ctx.Value(outputTokensKey{}).(int); ok {
		return limit
	}
	return defaultOutputTokens
}

const summaryPrompt = "Summarize this article in 3-5 sentences. Be concise and factual. Return only the summary, no preamble.\n\nTitle: %s\n\n%s"

func truncateContent(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// Generator is the generic text capability exposed through permission-checked
// asynchronous plugin jobs. Provider credentials stay in the Tide process.
type Generator interface {
	Generate(context.Context, string) (string, error)
}

func Generate(ctx context.Context, cfg config.AIConfig, prompt string) (string, error) {
	provider, err := New(cfg)
	if err != nil {
		return "", err
	}
	generator, ok := provider.(Generator)
	if !ok {
		return "", fmt.Errorf("provider does not support text generation")
	}
	return generator.Generate(ctx, prompt)
}
