package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ServerName          string
	ServerVersion       string
	DataDir             string
	LogLevel            slog.Level
	LLMEnabled          bool
	LLMProvider         string
	LLMBaseURL          string
	LLMAPIKey           string
	LLMModel            string
	LLMTimeout          time.Duration
	LLMMaxEvidenceChars int
	LLMMaxOutputTokens  int
	LLMMaxRetries       int
	LLMSelfCheck        bool
}

func Load() Config {
	apiKey := env("MCP_RAG_LLM_API_KEY", "")
	return Config{
		ServerName:          env("MCP_RAG_SERVER_NAME", "mcp-rag"),
		ServerVersion:       env("MCP_RAG_SERVER_VERSION", "0.4.0-stage4-api"),
		DataDir:             cleanPath(env("MCP_RAG_DATA_DIR", ".mcp-rag")),
		LogLevel:            parseLogLevel(env("MCP_RAG_LOG_LEVEL", "info")),
		LLMEnabled:          parseBool(env("MCP_RAG_LLM_ENABLED", strconv.FormatBool(apiKey != ""))),
		LLMProvider:         env("MCP_RAG_LLM_PROVIDER", "openai_responses"),
		LLMBaseURL:          env("MCP_RAG_LLM_BASE_URL", "https://api.openai.com/v1"),
		LLMAPIKey:           apiKey,
		LLMModel:            env("MCP_RAG_LLM_MODEL", "gpt-5.4-mini"),
		LLMTimeout:          time.Duration(parseInt(env("MCP_RAG_LLM_TIMEOUT_SECONDS", "30"), 30)) * time.Second,
		LLMMaxEvidenceChars: parseInt(env("MCP_RAG_LLM_MAX_EVIDENCE_CHARS", "12000"), 12000),
		LLMMaxOutputTokens:  parseInt(env("MCP_RAG_LLM_MAX_OUTPUT_TOKENS", "1200"), 1200),
		LLMMaxRetries:       parseInt(env("MCP_RAG_LLM_MAX_RETRIES", "1"), 1),
		LLMSelfCheck:        parseBool(env("MCP_RAG_LLM_SELF_CHECK", "true")),
	}
}

func env(key string, fallback string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	return value
}

func cleanPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

func parseLogLevel(value string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func parseBool(value string) bool {
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	return err == nil && parsed
}

func parseInt(value string, fallback int) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}
