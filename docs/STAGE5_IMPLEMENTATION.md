# 阶段 5 实现说明：工程化存储与缓存

阶段 5 将默认元数据存储从单文件 JSON 升级为 SQLite，并增加可选 Redis 会话/查询缓存。LLM 仍通过阶段 4 的远程 API 调用，不需要本地部署模型。Milvus 保留为可插拔向量检索边界；没有 embedding/Milvus 服务时，Agent Graph 会明确降级到 BM25。

## 已完成内容

- 默认使用纯 Go SQLite 驱动，不依赖 CGO、GCC 或本机 SQLite 安装。
- 建立版本化 schema：`books`、`chapters`、`chunks`、`ingest_jobs`。
- 导入过程使用事务，书籍、章节、chunk 与任务状态原子提交。
- 启用外键和级联删除，删除书籍时同步删除章节与 chunk。
- 服务重启后可从 `.mcp-rag/books.db` 恢复书籍和检索数据。
- SQLite 首次启动且数据库为空时，自动迁移旧 `.mcp-rag/metadata.json`。
- 增加 `delete_book`、`list_ingest_jobs`、`system_status` MCP 工具。
- 使用 Viper 合并 YAML 与环境变量配置，环境变量优先。
- 可选接入 Redis：保存 session 当前书籍、缓存显式 `book_id` 查询结果。
- Redis 启用但不可达时，启动阶段自动降级为内存 session 与无查询缓存。
- Redis 查询 key 强制包含 `book_id`，删除书籍时清理对应缓存。
- Milvus 未启用或尚未提供 embedding 服务时，Graph trace 保留 `vector_retriever_unavailable` 降级信息。

## SQLite schema

```text
books 1 -> N chapters 1 -> N chunks
  |
  +-> ingest_jobs（保留导入历史）
```

数据库启用：

- `PRAGMA foreign_keys = ON`
- `PRAGMA journal_mode = WAL`
- `PRAGMA busy_timeout = 5000`
- `PRAGMA user_version = 1`

## 配置

复制示例配置后启动：

```powershell
Copy-Item configs/config.example.yaml configs/config.yaml
go run ./cmd/mcp-rag
```

也可以只使用环境变量：

```powershell
$env:MCP_RAG_STORAGE_DRIVER="sqlite"
$env:MCP_RAG_SQLITE_PATH="C:\data\mcp-rag\books.db"
$env:MCP_RAG_REDIS_ENABLED="true"
$env:MCP_RAG_REDIS_ADDRESS="redis.example:6379"
$env:MCP_RAG_REDIS_PASSWORD="secret"
go run ./cmd/mcp-rag
```

Redis 与 Milvus 默认关闭。API Key、Redis 密码等敏感值只应通过环境变量注入，不要写入仓库配置。

## 新增 MCP 工具

### `list_ingest_jobs`

返回最近的同步导入任务，包括 `job_id`、`book_id`、状态和完成时间。

### `delete_book`

必须显式传入 `book_id`。删除 SQLite 中的书籍、章节与 chunk，并尽力清理 Redis 查询缓存。

### `system_status`

返回当前存储驱动，以及 Redis/Milvus 是否启用、是否降级。它不暴露密码、API Key 或完整 Prompt。

## 验收

```powershell
$env:GOCACHE="$PWD\.gocache"
go test ./...
go vet ./...
go build ./cmd/mcp-rag
```

专项测试覆盖 SQLite 重启恢复、`book_id` 隔离、schema migration、强制重建、级联删除、旧 JSON 迁移、导入状态，以及 Redis 不可用时的 session 回退。
