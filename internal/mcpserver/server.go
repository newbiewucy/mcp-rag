package mcpserver

import (
	"log/slog"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"mcp-rag/internal/config"
	"mcp-rag/internal/storage"
)

type Dependencies struct {
	Config config.Config
	Store  *storage.JSONStore
	Logger *slog.Logger
}

func New(cfg config.Config, store *storage.JSONStore, logger *slog.Logger) *mcp.Server {
	deps := Dependencies{
		Config: cfg,
		Store:  store,
		Logger: logger,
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
