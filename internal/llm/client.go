package llm

import (
	"context"
	"errors"
	"time"
)

const (
	ProviderOpenAIResponses  = "openai_responses"
	ProviderOpenAICompatible = "openai_compatible"
)

var ErrNotConfigured = errors.New("LLM API is not configured")

type Config struct {
	Provider        string
	BaseURL         string
	APIKey          string
	Model           string
	Timeout         time.Duration
	MaxOutputTokens int
	MaxRetries      int
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Request struct {
	Messages        []Message
	MaxOutputTokens int
}

type Response struct {
	Content  string
	Model    string
	Provider string
}

type Client interface {
	Generate(ctx context.Context, request Request) (Response, error)
}
