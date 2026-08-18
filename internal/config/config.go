package config

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	ServerName          string
	ServerVersion       string
	DataDir             string
	StorageDriver       string
	SQLitePath          string
	LogLevel            slog.Level
	RedisEnabled        bool
	RedisAddress        string
	RedisPassword       string
	RedisDB             int
	RedisTTL            time.Duration
	MilvusEnabled       bool
	MilvusAddress       string
	MilvusCollection    string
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
	config, _ := LoadWithError()
	return config
}

func LoadWithError() (Config, error) {
	v := viper.New()
	setDefaults(v)
	bindEnvironment(v)

	if configPath := strings.TrimSpace(os.Getenv("MCP_RAG_CONFIG")); configPath != "" {
		v.SetConfigFile(configPath)
		if err := v.ReadInConfig(); err != nil {
			return Config{}, err
		}
	} else {
		v.SetConfigName("config")
		v.SetConfigType("yaml")
		v.AddConfigPath("configs")
		v.AddConfigPath(".")
		if err := v.ReadInConfig(); err != nil {
			var notFound viper.ConfigFileNotFoundError
			if !errors.As(err, &notFound) {
				return Config{}, err
			}
		}
	}

	dataDir := cleanPath(v.GetString("storage.data_dir"))
	sqlitePath := strings.TrimSpace(v.GetString("storage.sqlite_path"))
	if sqlitePath == "" {
		sqlitePath = filepath.Join(dataDir, "books.db")
	} else {
		sqlitePath = cleanPath(sqlitePath)
	}
	apiKey := strings.TrimSpace(v.GetString("llm.api_key"))
	llmEnabled := v.GetBool("llm.enabled")
	if !v.IsSet("llm.enabled") {
		llmEnabled = apiKey != ""
	}

	return Config{
		ServerName:          v.GetString("server.name"),
		ServerVersion:       v.GetString("server.version"),
		DataDir:             dataDir,
		StorageDriver:       strings.ToLower(v.GetString("storage.driver")),
		SQLitePath:          sqlitePath,
		LogLevel:            parseLogLevel(v.GetString("logging.level")),
		RedisEnabled:        v.GetBool("redis.enabled"),
		RedisAddress:        v.GetString("redis.address"),
		RedisPassword:       v.GetString("redis.password"),
		RedisDB:             v.GetInt("redis.db"),
		RedisTTL:            time.Duration(v.GetInt("redis.ttl_seconds")) * time.Second,
		MilvusEnabled:       v.GetBool("milvus.enabled"),
		MilvusAddress:       v.GetString("milvus.address"),
		MilvusCollection:    v.GetString("milvus.collection"),
		LLMEnabled:          llmEnabled,
		LLMProvider:         v.GetString("llm.provider"),
		LLMBaseURL:          v.GetString("llm.base_url"),
		LLMAPIKey:           apiKey,
		LLMModel:            v.GetString("llm.model"),
		LLMTimeout:          time.Duration(v.GetInt("llm.timeout_seconds")) * time.Second,
		LLMMaxEvidenceChars: v.GetInt("llm.max_evidence_chars"),
		LLMMaxOutputTokens:  v.GetInt("llm.max_output_tokens"),
		LLMMaxRetries:       v.GetInt("llm.max_retries"),
		LLMSelfCheck:        v.GetBool("llm.semantic_self_check"),
	}, nil
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("server.name", "mcp-rag")
	v.SetDefault("server.version", "0.5.0-stage5-storage")
	v.SetDefault("storage.data_dir", ".mcp-rag")
	v.SetDefault("storage.driver", "sqlite")
	v.SetDefault("storage.sqlite_path", "")
	v.SetDefault("logging.level", "info")
	v.SetDefault("redis.enabled", false)
	v.SetDefault("redis.address", "localhost:6379")
	v.SetDefault("redis.password", "")
	v.SetDefault("redis.db", 0)
	v.SetDefault("redis.ttl_seconds", 1800)
	v.SetDefault("milvus.enabled", false)
	v.SetDefault("milvus.address", "localhost:19530")
	v.SetDefault("milvus.collection", "book_chunks")
	v.SetDefault("llm.provider", "openai_responses")
	v.SetDefault("llm.base_url", "https://api.openai.com/v1")
	v.SetDefault("llm.api_key", "")
	v.SetDefault("llm.model", "gpt-5.4-mini")
	v.SetDefault("llm.timeout_seconds", 30)
	v.SetDefault("llm.max_evidence_chars", 12000)
	v.SetDefault("llm.max_output_tokens", 1200)
	v.SetDefault("llm.max_retries", 1)
	v.SetDefault("llm.semantic_self_check", true)
}

func bindEnvironment(v *viper.Viper) {
	bindings := map[string][]string{
		"server.name":             {"MCP_RAG_SERVER_NAME"},
		"server.version":          {"MCP_RAG_SERVER_VERSION"},
		"storage.data_dir":        {"MCP_RAG_DATA_DIR", "MCP_RAG_STORAGE_DATA_DIR"},
		"storage.driver":          {"MCP_RAG_STORAGE_DRIVER"},
		"storage.sqlite_path":     {"MCP_RAG_SQLITE_PATH", "MCP_RAG_STORAGE_SQLITE_PATH"},
		"logging.level":           {"MCP_RAG_LOG_LEVEL"},
		"redis.enabled":           {"MCP_RAG_REDIS_ENABLED"},
		"redis.address":           {"MCP_RAG_REDIS_ADDRESS"},
		"redis.password":          {"MCP_RAG_REDIS_PASSWORD"},
		"redis.db":                {"MCP_RAG_REDIS_DB"},
		"redis.ttl_seconds":       {"MCP_RAG_REDIS_TTL_SECONDS"},
		"milvus.enabled":          {"MCP_RAG_MILVUS_ENABLED"},
		"milvus.address":          {"MCP_RAG_MILVUS_ADDRESS"},
		"milvus.collection":       {"MCP_RAG_MILVUS_COLLECTION"},
		"llm.enabled":             {"MCP_RAG_LLM_ENABLED"},
		"llm.provider":            {"MCP_RAG_LLM_PROVIDER"},
		"llm.base_url":            {"MCP_RAG_LLM_BASE_URL"},
		"llm.api_key":             {"MCP_RAG_LLM_API_KEY"},
		"llm.model":               {"MCP_RAG_LLM_MODEL"},
		"llm.timeout_seconds":     {"MCP_RAG_LLM_TIMEOUT_SECONDS"},
		"llm.max_evidence_chars":  {"MCP_RAG_LLM_MAX_EVIDENCE_CHARS"},
		"llm.max_output_tokens":   {"MCP_RAG_LLM_MAX_OUTPUT_TOKENS"},
		"llm.max_retries":         {"MCP_RAG_LLM_MAX_RETRIES"},
		"llm.semantic_self_check": {"MCP_RAG_LLM_SELF_CHECK"},
	}
	for key, names := range bindings {
		arguments := append([]string{key}, names...)
		_ = v.BindEnv(arguments...)
	}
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
