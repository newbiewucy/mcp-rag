package config

import "testing"

func TestLoadEnablesConfiguredAPILLM(t *testing.T) {
	t.Setenv("MCP_RAG_LLM_API_KEY", "secret")
	t.Setenv("MCP_RAG_LLM_PROVIDER", "openai_compatible")
	t.Setenv("MCP_RAG_LLM_BASE_URL", "https://example.test/v1")
	t.Setenv("MCP_RAG_LLM_MODEL", "test-model")
	t.Setenv("MCP_RAG_LLM_TIMEOUT_SECONDS", "12")
	t.Setenv("MCP_RAG_LLM_MAX_OUTPUT_TOKENS", "800")
	t.Setenv("MCP_RAG_LLM_MAX_RETRIES", "2")

	config := Load()
	if !config.LLMEnabled {
		t.Fatal("expected LLM to be enabled when API key is configured")
	}
	if config.LLMProvider != "openai_compatible" || config.LLMModel != "test-model" {
		t.Fatalf("unexpected LLM config: %+v", config)
	}
	if config.LLMTimeout.Seconds() != 12 || config.LLMMaxOutputTokens != 800 || config.LLMMaxRetries != 2 {
		t.Fatalf("unexpected limits: %+v", config)
	}
}

func TestLoadCanDisableLLMExplicitly(t *testing.T) {
	t.Setenv("MCP_RAG_LLM_API_KEY", "secret")
	t.Setenv("MCP_RAG_LLM_ENABLED", "false")
	if config := Load(); config.LLMEnabled {
		t.Fatal("expected explicitly disabled LLM")
	}
}
