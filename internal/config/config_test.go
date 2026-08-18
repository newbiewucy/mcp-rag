package config

import (
	"os"
	"path/filepath"
	"testing"
)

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

func TestLoadStage5StorageDefaults(t *testing.T) {
	t.Setenv("MCP_RAG_CONFIG", "")
	t.Setenv("MCP_RAG_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	config, err := LoadWithError()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if config.StorageDriver != "sqlite" {
		t.Fatalf("expected sqlite default, got %q", config.StorageDriver)
	}
	if config.SQLitePath != filepath.Join(config.DataDir, "books.db") {
		t.Fatalf("unexpected sqlite path: %q", config.SQLitePath)
	}
}

func TestLoadReadsYAMLAndEnvironmentOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	content := []byte("storage:\n  driver: json\nredis:\n  enabled: true\n  address: yaml-redis:6379\n")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("MCP_RAG_CONFIG", path)
	t.Setenv("MCP_RAG_REDIS_ADDRESS", "env-redis:6379")
	config, err := LoadWithError()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if config.StorageDriver != "json" || !config.RedisEnabled || config.RedisAddress != "env-redis:6379" {
		t.Fatalf("unexpected merged config: %+v", config)
	}
}

func TestLoadCanDisableLLMExplicitly(t *testing.T) {
	t.Setenv("MCP_RAG_LLM_API_KEY", "secret")
	t.Setenv("MCP_RAG_LLM_ENABLED", "false")
	if config := Load(); config.LLMEnabled {
		t.Fatal("expected explicitly disabled LLM")
	}
}
