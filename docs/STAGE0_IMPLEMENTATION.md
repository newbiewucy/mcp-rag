# 阶段 0 实现说明

阶段 0 的目标是建立可运行的 MCP 服务骨架，并完成关键技术定型。此阶段不实现书籍解析、检索、LLM 生成和 GraphRAG，只保证协议入口、目录边界和后续扩展点稳定。

## 已完成内容

- 初始化 Go module。
- 建立 `cmd/`、`internal/`、`configs/`、`docs/`。
- 使用官方 MCP Go SDK：`github.com/modelcontextprotocol/go-sdk`。
- 使用 stdio transport，适配 Cursor / Claude Desktop MCP 客户端。
- 引入配置加载、结构化日志、错误码、统一工具响应结构。
- 建立本地 JSON 元数据存储：`.mcp-rag/metadata.json`。
- 注册必做 MCP 工具：
  - `load_book`
  - `list_books`
  - `search_book`
  - `get_chapter`

## 技术定型

| 模块 | 阶段 0 选择 | 后续演进 |
| --- | --- | --- |
| MCP SDK | `modelcontextprotocol/go-sdk` | 持续使用官方 SDK |
| Transport | stdio | 可选增加 streamable HTTP |
| 配置 | 环境变量 + 示例 YAML | Stage 5 可接 Viper |
| 日志 | Go `slog` | 保持或替换为 zap |
| 元数据 | JSON 文件 | Stage 5 替换为 SQLite |
| Agent 编排 | 预留 Eino 边界 | Stage 3 接入 Eino Graph |

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `MCP_RAG_SERVER_NAME` | `mcp-rag` | MCP server name |
| `MCP_RAG_SERVER_VERSION` | `0.1.0-stage0` | MCP server version |
| `MCP_RAG_DATA_DIR` | `.mcp-rag` | 本地数据目录 |
| `MCP_RAG_LOG_LEVEL` | `info` | `debug`、`info`、`warn`、`error` |

## 验收方式

运行测试：

```powershell
$env:GOCACHE="$PWD\\.gocache"
go test ./...
```

启动服务：

```powershell
go run ./cmd/mcp-rag
```

MCP 客户端调用 `tools/list` 应能看到：

```text
load_book
list_books
search_book
get_chapter
```

## 当前限制

- `load_book` 只做参数校验和阶段提示，Stage 1 实现解析和分块。
- `search_book` 只注册工具契约，Stage 2-3 实现检索和 Eino Graph。
- `get_chapter` 只注册工具契约，Stage 1 实现章节存储和读取。
- 元数据目前使用 JSON 文件，正式工程版切换 SQLite。
