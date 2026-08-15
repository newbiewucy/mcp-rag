package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxResponseBytes = 2 << 20

type HTTPClient struct {
	config Config
	client *http.Client
}

type APIError struct {
	StatusCode int
	Message    string
	Retryable  bool
}

func (e APIError) Error() string {
	if e.StatusCode == 0 {
		return e.Message
	}
	return fmt.Sprintf("LLM API returned HTTP %d: %s", e.StatusCode, e.Message)
}

func NewHTTPClient(config Config) *HTTPClient {
	config.Provider = strings.ToLower(strings.TrimSpace(config.Provider))
	if config.Provider == "" {
		config.Provider = ProviderOpenAIResponses
	}
	config.BaseURL = strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	if config.BaseURL == "" {
		config.BaseURL = "https://api.openai.com/v1"
	}
	config.Model = strings.TrimSpace(config.Model)
	if config.Timeout <= 0 {
		config.Timeout = 30 * time.Second
	}
	if config.MaxOutputTokens <= 0 {
		config.MaxOutputTokens = 1200
	}
	if config.MaxRetries < 0 {
		config.MaxRetries = 0
	}
	return &HTTPClient{
		config: config,
		client: &http.Client{Timeout: config.Timeout},
	}
}

func (c *HTTPClient) Generate(ctx context.Context, request Request) (Response, error) {
	if strings.TrimSpace(c.config.APIKey) == "" || c.config.Model == "" {
		return Response{}, ErrNotConfigured
	}

	var endpoint string
	var payload any
	maxTokens := request.MaxOutputTokens
	if maxTokens <= 0 {
		maxTokens = c.config.MaxOutputTokens
	}
	switch c.config.Provider {
	case ProviderOpenAIResponses:
		endpoint = c.config.BaseURL + "/responses"
		payload = responsesRequest{
			Model:           c.config.Model,
			Input:           request.Messages,
			MaxOutputTokens: maxTokens,
		}
	case ProviderOpenAICompatible:
		endpoint = c.config.BaseURL + "/chat/completions"
		payload = chatCompletionsRequest{
			Model:     c.config.Model,
			Messages:  request.Messages,
			MaxTokens: maxTokens,
		}
	default:
		return Response{}, fmt.Errorf("unsupported LLM provider %q", c.config.Provider)
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return Response{}, fmt.Errorf("encode LLM request: %w", err)
	}

	var lastErr error
	for attempt := 0; attempt <= c.config.MaxRetries; attempt++ {
		if attempt > 0 {
			if err := waitForRetry(ctx, time.Duration(attempt)*150*time.Millisecond); err != nil {
				return Response{}, err
			}
		}
		content, responseModel, err := c.call(ctx, endpoint, body)
		if err == nil {
			return Response{Content: content, Model: responseModel, Provider: c.config.Provider}, nil
		}
		lastErr = err
		var apiErr APIError
		if !errorsAsAPIError(err, &apiErr) || !apiErr.Retryable {
			break
		}
	}
	return Response{}, lastErr
}

func (c *HTTPClient) call(ctx context.Context, endpoint string, body []byte) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.config.APIKey)

	resp, err := c.client.Do(req)
	if err != nil {
		return "", "", APIError{Message: err.Error(), Retryable: ctx.Err() == nil}
	}
	defer resp.Body.Close()

	content, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := strings.TrimSpace(string(content))
		if len(message) > 500 {
			message = message[:500]
		}
		return "", "", APIError{
			StatusCode: resp.StatusCode,
			Message:    message,
			Retryable:  resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500,
		}
	}

	switch c.config.Provider {
	case ProviderOpenAIResponses:
		return parseResponsesResponse(content)
	case ProviderOpenAICompatible:
		return parseChatCompletionsResponse(content)
	default:
		return "", "", fmt.Errorf("unsupported LLM provider %q", c.config.Provider)
	}
}

type responsesRequest struct {
	Model           string    `json:"model"`
	Input           []Message `json:"input"`
	MaxOutputTokens int       `json:"max_output_tokens"`
}

type responsesResponse struct {
	Model  string `json:"model"`
	Output []struct {
		Type    string `json:"type"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"output"`
}

func parseResponsesResponse(body []byte) (string, string, error) {
	var response responsesResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return "", "", fmt.Errorf("decode Responses API response: %w", err)
	}
	var text strings.Builder
	for _, output := range response.Output {
		for _, item := range output.Content {
			if item.Type == "output_text" && item.Text != "" {
				if text.Len() > 0 {
					text.WriteByte('\n')
				}
				text.WriteString(item.Text)
			}
		}
	}
	if strings.TrimSpace(text.String()) == "" {
		return "", response.Model, fmt.Errorf("Responses API returned no output text")
	}
	return strings.TrimSpace(text.String()), response.Model, nil
}

type chatCompletionsRequest struct {
	Model     string    `json:"model"`
	Messages  []Message `json:"messages"`
	MaxTokens int       `json:"max_tokens"`
}

type chatCompletionsResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

func parseChatCompletionsResponse(body []byte) (string, string, error) {
	var response chatCompletionsResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return "", "", fmt.Errorf("decode Chat Completions response: %w", err)
	}
	if len(response.Choices) == 0 || strings.TrimSpace(response.Choices[0].Message.Content) == "" {
		return "", response.Model, fmt.Errorf("Chat Completions API returned no output text")
	}
	return strings.TrimSpace(response.Choices[0].Message.Content), response.Model, nil
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func errorsAsAPIError(err error, target *APIError) bool {
	value, ok := err.(APIError)
	if ok {
		*target = value
	}
	return ok
}
