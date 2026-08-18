package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"mcp-rag/internal/config"
	"mcp-rag/internal/mcpserver"
	"mcp-rag/internal/storage"
)

func main() {
	cfg, err := config.LoadWithError()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load config:", err)
		os.Exit(1)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))

	store, err := openStore(cfg)
	if err != nil {
		logger.Error("open metadata store", "error", err)
		os.Exit(1)
	}
	defer store.Close()
	logger.Info("storage ready", "driver", cfg.StorageDriver, "sqlite_path", cfg.SQLitePath,
		"redis_enabled", cfg.RedisEnabled, "milvus_enabled", cfg.MilvusEnabled)

	server := mcpserver.New(cfg, store, logger)
	if err := server.Run(context.Background(), mcpserver.StdioTransport()); err != nil {
		logger.Error("mcp server stopped", "error", err)
		os.Exit(1)
	}
}

func openStore(cfg config.Config) (storage.Store, error) {
	switch cfg.StorageDriver {
	case "json":
		return storage.OpenJSONStore(filepath.Clean(cfg.DataDir))
	case "", "sqlite":
		store, err := storage.OpenSQLiteStore(cfg.SQLitePath)
		if err != nil {
			return nil, err
		}
		if _, err := storage.MigrateJSONToSQLite(cfg.DataDir, store); err != nil {
			store.Close()
			return nil, err
		}
		return store, nil
	default:
		return nil, fmt.Errorf("unsupported storage driver %q", cfg.StorageDriver)
	}
}
