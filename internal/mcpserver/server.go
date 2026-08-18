package mcpserver

import (
	"context"
	"log/slog"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mcp-rag/internal/agent"
	cachepkg "mcp-rag/internal/cache"
	"mcp-rag/internal/config"
	"mcp-rag/internal/llm"
	"mcp-rag/internal/storage"
)

type SearchCache interface {
	GetSearch(ctx context.Context, bookID string, query string, topK int, model string) (agent.SearchResult, bool, error)
	SetSearch(ctx context.Context, bookID string, query string, topK int, model string, result agent.SearchResult) error
	DeleteBook(ctx context.Context, bookID string) error
}

type Dependencies struct {
	Config   config.Config
	Store    storage.Store
	LLM      llm.Client
	Sessions agent.SessionStore
	Cache    SearchCache
	Logger   *slog.Logger
}

func New(cfg config.Config, store storage.Store, logger *slog.Logger) *mcp.Server {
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
	sessions := agent.SessionStore(agent.NewMemorySessionStore())
	var searchCache SearchCache
	if cfg.RedisEnabled {
		redisCache := cachepkg.NewRedisCache(cachepkg.RedisConfig{
			Address: cfg.RedisAddress, Password: cfg.RedisPassword, DB: cfg.RedisDB, TTL: cfg.RedisTTL,
		})
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := redisCache.Ping(ctx)
		cancel()
		if err == nil {
			sessions = cachepkg.FallbackSessionStore{Primary: redisCache, Fallback: sessions}
			searchCache = redisCache
			logger.Info("redis cache ready", "address", cfg.RedisAddress)
		} else {
			_ = redisCache.Close()
			logger.Warn("redis unavailable; using memory session and uncached search", "error", err)
		}
	}
	return newServer(cfg, store, client, sessions, searchCache, logger)
}

func NewWithLLM(cfg config.Config, store storage.Store, client llm.Client, logger *slog.Logger) *mcp.Server {
	return newServer(cfg, store, client, agent.NewMemorySessionStore(), nil, logger)
}

func newServer(cfg config.Config, store storage.Store, client llm.Client, sessions agent.SessionStore, searchCache SearchCache, logger *slog.Logger) *mcp.Server {
	deps := Dependencies{
		Config:   cfg,
		Store:    store,
		LLM:      client,
		Sessions: sessions,
		Cache:    searchCache,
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
