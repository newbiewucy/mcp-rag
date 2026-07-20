package config

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

type Config struct {
	ServerName    string
	ServerVersion string
	DataDir       string
	LogLevel      slog.Level
}

func Load() Config {
	return Config{
		ServerName:    env("MCP_RAG_SERVER_NAME", "mcp-rag"),
		ServerVersion: env("MCP_RAG_SERVER_VERSION", "0.1.0-stage0"),
		DataDir:       cleanPath(env("MCP_RAG_DATA_DIR", ".mcp-rag")),
		LogLevel:      parseLogLevel(env("MCP_RAG_LOG_LEVEL", "info")),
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
