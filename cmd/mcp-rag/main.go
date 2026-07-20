package main

import (
	"context"
	"log/slog"
	"os"

	"mcp-rag/internal/config"
	"mcp-rag/internal/mcpserver"
	"mcp-rag/internal/storage"
)

func main() {
	cfg := config.Load()
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))

	store, err := storage.OpenJSONStore(cfg.DataDir)
	if err != nil {
		logger.Error("open metadata store", "error", err)
		os.Exit(1)
	}

	server := mcpserver.New(cfg, store, logger)
	if err := server.Run(context.Background(), mcpserver.StdioTransport()); err != nil {
		logger.Error("mcp server stopped", "error", err)
		os.Exit(1)
	}
}
