package mcpserver

import (
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mcp-rag/internal/agent"
	"mcp-rag/internal/config"
	"mcp-rag/internal/llm"
	"mcp-rag/internal/storage"
)

type Dependencies struct {
	Config   config.Config
	Store    *storage.JSONStore
	LLM      llm.Client
	Sessions agent.SessionStore
	Logger   *slog.Logger
}

func New(cfg config.Config, store *storage.JSONStore, logger *slog.Logger) *mcp.Server {
	var client llm.Client
	if cfg.LLMEnabled {
		client = llm.NewHTTPClient(llm.Config{
			Provider:        cfg.LLMProvider,
			BaseURL:         cfg.LLMBaseURL,
			APIKey:          cfg.LLMAPIKey,
			Model:           cfg.LLMModel,
			Timeout:         cfg.LLMTimeout,
			MaxOutputTokens: cfg.LLMMaxOutputTokens,
			MaxRetries:      cfg.LLMMaxRetries,
		})
	}
	return NewWithLLM(cfg, store, client, logger)
}

func NewWithLLM(cfg config.Config, store *storage.JSONStore, client llm.Client, logger *slog.Logger) *mcp.Server {
	deps := Dependencies{
		Config:   cfg,
		Store:    store,
		LLM:      client,
		Sessions: agent.NewMemorySessionStore(),
		Logger:   logger,
	}

	server := mcp.NewServer(&mcp.Implementation{
		Name:    cfg.ServerName,
		Version: cfg.ServerVersion,
	}, nil)

	registerTools(server, deps)
	return server
}

func StdioTransport() *mcp.StdioTransport {
	return &mcp.StdioTransport{}
}
