package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestResponsesAPIGenerate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer secret" {
			t.Fatalf("unexpected authorization header")
		}
		var request responsesRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if request.Model != "test-model" || request.MaxOutputTokens != 321 {
			t.Fatalf("unexpected request: %+v", request)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"test-model-1","output":[{"type":"message","content":[{"type":"output_text","text":"answer"}]}]}`))
	}))
	defer server.Close()

	client := NewHTTPClient(Config{
		Provider: ProviderOpenAIResponses,
		BaseURL:  server.URL + "/v1",
		APIKey:   "secret",
		Model:    "test-model",
		Timeout:  time.Second,
	})
	response, err := client.Generate(context.Background(), Request{
		Messages:        []Message{{Role: "user", Content: "question"}},
		MaxOutputTokens: 321,
	})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if response.Content != "answer" || response.Model != "test-model-1" {
		t.Fatalf("unexpected response: %+v", response)
	}
}

func TestCompatibleAPIRetriesServerError(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		if calls.Add(1) == 1 {
			http.Error(w, "temporary", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"model":"compatible-model","choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer server.Close()

	client := NewHTTPClient(Config{
		Provider:   ProviderOpenAICompatible,
		BaseURL:    server.URL,
		APIKey:     "secret",
		Model:      "compatible-model",
		Timeout:    time.Second,
		MaxRetries: 1,
	})
	response, err := client.Generate(context.Background(), Request{Messages: []Message{{Role: "user", Content: "question"}}})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if response.Content != "ok" || calls.Load() != 2 {
		t.Fatalf("unexpected response/calls: %+v %d", response, calls.Load())
	}
}

func TestGenerateRequiresConfiguration(t *testing.T) {
	client := NewHTTPClient(Config{})
	if _, err := client.Generate(context.Background(), Request{}); err != ErrNotConfigured {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
}
