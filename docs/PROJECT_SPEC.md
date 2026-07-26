# 项目规范

本文档定义 `mcp-rag` 的工程规范、模块边界、接口契约和验收标准。目标是让项目既能作为求职展示，也能按真实工程方式继续扩展。

## 1. 项目定位

`mcp-rag` 是一个全 Go 单体服务，通过 MCP 协议对外提供书籍知识库工具。内部使用 Eino 编排 Agent、RAG、Self-RAG 和可选 GraphRAG 流程。

阶段 0 的实现状态见 [STAGE0_IMPLEMENTATION.md](STAGE0_IMPLEMENTATION.md)，阶段 1 的实现状态见 [STAGE1_IMPLEMENTATION.md](STAGE1_IMPLEMENTATION.md)，阶段 2 的实现状态见 [STAGE2_IMPLEMENTATION.md](STAGE2_IMPLEMENTATION.md)，阶段 3 的实现状态见 [STAGE3_IMPLEMENTATION.md](STAGE3_IMPLEMENTATION.md)。

核心原则：

- MCP 层不写业务逻辑，只做协议适配。
- Agent 层不直接操作数据库，只调用工具接口。
- 检索层必须返回可溯源证据。
- LLM 生成不得脱离证据。
- 所有查询必须绑定 `book_id`，避免跨书污染。

## 2. 技术选型规范

### 必选技术

| 模块 | 技术 | 用途 |
| --- | --- | --- |
| MCP | `modelcontextprotocol/go-sdk` | stdio MCP 服务与工具注册 |
| Agent 编排 | Eino | Graph、Tool、State、Prompt |
| 元数据 | SQLite | 书籍、章节、chunk、任务状态 |
| 检索基线 | BM25 | 关键词召回和调试基准 |
| LLM | Ollama | 本地私有化生成 |
| 日志 | slog 或 zap | 结构化日志 |
| 配置 | Viper 或 envconfig | 配置加载 |

### 可选技术

| 模块 | 技术 | 触发条件 |
| --- | --- | --- |
| 向量库 | Milvus | 进入工程增强阶段 |
| 缓存 | Redis | 需要会话缓存和检索缓存 |
| 重排 | bge-reranker | 检索质量成为瓶颈 |
| 图数据库 | Neo4j | 进入 GraphRAG 阶段 |
| PDF | pdfcpu 或外部抽取器 | TXT/EPUB 链路稳定后 |

## 3. 目录规范

```text
cmd/mcp-rag/         程序入口
internal/agent/      Eino Graph、State、Prompt、Agent Tool 编排
internal/mcpserver/  MCP SDK 适配、工具注册、协议错误
internal/ingest/     书籍解析、章节识别、文本分块
internal/retrieval/  BM25、向量检索、融合、重排
internal/llm/        Ollama 与模型接口
internal/storage/    SQLite、Milvus、Redis、Neo4j 存储适配
internal/graph/      图谱抽取和图查询
internal/config/     配置结构和加载
configs/             示例配置
docs/                架构、API、项目规范
scripts/             本地开发脚本
testdata/            测试书籍和固定样例
```

当前 MVP 中部分目录尚未拆分完成，后续重构应向上述结构收敛。

## 4. 数据模型规范

### Book

```go
type Book struct {
    ID        string
    Title     string
    Author    string
    Format    string
    FilePath   string
    CreatedAt time.Time
    UpdatedAt time.Time
}
```

### Chapter

```go
type Chapter struct {
    ID      string
    BookID  string
    Title   string
    Order   int
    PageFrom int
    PageTo   int
}
```

### Chunk

```go
type Chunk struct {
    ID        string
    BookID    string
    ChapterID string
    Index     int
    Text      string
    TokenSize int
    Metadata  map[string]string
}
```

### Evidence

```go
type Evidence struct {
    ChunkID string
    BookID  string
    Chapter string
    Page    int
    Text    string
    Score   float64
    Source  string
}
```

## 5. MCP 工具规范

所有 MCP 工具必须满足：

- 输入使用 JSON Schema 声明。
- 输出同时适合人读和机器解析。
- 错误返回明确的错误码、错误信息和可恢复建议。
- 不把内部异常栈直接暴露给客户端。
- 涉及书籍内容的工具必须校验 `book_id`。

必做工具：

- `load_book`
- `list_books`
- `search_book`
- `get_chapter`

增强工具：

- `delete_book`
- `reindex_book`
- `extract_book_graph`
- `query_entity_relation`

## 6. Agent Graph 规范

详细节点编排、State、分支、降级和观测设计见 [EINO_AGENT_GRAPH.md](EINO_AGENT_GRAPH.md)。GraphRAG 的离线构建、Neo4j 建模和在线查询设计见 [GRAPHRAG_DESIGN.md](GRAPHRAG_DESIGN.md)。

基础 RAG Graph：

```text
InputNormalize
  -> BookResolve
  -> Retrieval
  -> Rerank
  -> PromptBuild
  -> LLMGenerate
  -> SelfCheck
  -> FormatResult
```

GraphRAG Graph：

```text
InputNormalize
  -> IntentRoute
  -> RetrievalBranch
  -> GraphBranch
  -> EvidenceMerge
  -> LLMGenerate
  -> SelfCheck
  -> FormatResult
```

State 字段：

- `session_id`
- `book_id`
- `query`
- `intent`
- `retrieval_hits`
- `graph_hits`
- `evidence`
- `draft_answer`
- `final_answer`
- `self_check`

## 7. Prompt 规范

Prompt 必须放在 Agent 层统一管理，不允许散落在工具函数中。

系统约束：

- 只能基于当前书籍证据回答。
- 不确定时必须说明证据不足。
- 每个关键结论必须有引用。
- 不允许混入外部知识，除非工具明确允许。

任务模板：

- 普通问答。
- 原文定位。
- 概念解释。
- 对比分析。
- 图谱三元组抽取。

Self-RAG 模板检查项：

- 答案是否包含无引用断言。
- 引用是否支持结论。
- 是否跨书或跨章节误引。
- 是否需要重新检索。

## 8. 检索规范

基础召回：

- BM25 必须保留，作为可解释基线。
- 向量检索必须强制过滤 `book_id`。
- top_k 默认 5，最大 20。

融合规则：

- 第一版使用 RRF。
- 去重维度为 `chunk_id`。
- 同章节相邻 chunk 可以合并，但必须保留原始 chunk_id。

重排规则：

- reranker 不可用时必须降级到融合分数。
- 低于阈值的证据不能进入 LLM 上下文。

## 9. 多书隔离规范

必须至少在四层实现隔离：

- MCP 参数层：用户可显式传入 `book_id`。
- Agent State 层：Graph 全程携带 `book_id`。
- 检索层：所有查询强制过滤 `book_id`。
- 存储层：chunk、embedding、graph node、graph edge 都必须写入 `book_id`。

可选第五层：

- Prompt 层注入当前书名和隔离约束，提醒模型不要跨书回答。

## 10. 错误处理规范

错误类型：

- `BOOK_NOT_FOUND`
- `BOOK_REQUIRED`
- `UNSUPPORTED_FORMAT`
- `INGEST_FAILED`
- `RETRIEVAL_EMPTY`
- `LLM_UNAVAILABLE`
- `SELF_CHECK_FAILED`
- `GRAPH_UNAVAILABLE`

错误返回示例：

```json
{
  "code": "RETRIEVAL_EMPTY",
  "message": "未在当前书籍中找到足够相关的原文依据",
  "recoverable": true,
  "suggestion": "请换一种问法，或确认 book_id 是否正确"
}
```

## 11. 配置规范

示例：

```yaml
server:
  transport: stdio

storage:
  sqlite_path: .mcp-rag/books.db
  data_dir: .mcp-rag

retrieval:
  top_k: 5
  chunk_size: 900
  chunk_overlap: 120

ollama:
  base_url: http://localhost:11434
  model: qwen2.5:7b

milvus:
  enabled: false
  address: localhost:19530

redis:
  enabled: false
  address: localhost:6379

neo4j:
  enabled: false
  uri: bolt://localhost:7687
```

## 12. 日志规范

每次工具调用必须记录：

- `request_id`
- `tool_name`
- `book_id`
- `duration_ms`
- `status`
- `error_code`

禁止记录：

- 完整书籍正文。
- 完整 prompt。
- 用户隐私路径以外的敏感信息。

## 13. 测试规范

最低测试要求：

- 分块测试。
- BM25 中文和英文检索测试。
- 多书隔离测试。
- MCP tools/list 协议测试。
- `search_book` 无结果降级测试。

进入增强阶段后增加：

- SQLite migration 测试。
- Milvus mock 或 integration 测试。
- Ollama 不可用时的错误测试。
- GraphRAG book_id 过滤测试。

## 14. 验收标准

MVP 验收：

- 可以启动 MCP 服务。
- Claude Desktop 或 Cursor 能发现工具。
- 能导入一本 Markdown/TXT 书。
- 能基于书内引用回答问题。
- 无检索证据时不编造答案。

工程版验收：

- 支持 SQLite 持久化。
- 支持向量检索和 BM25 融合。
- 支持 Ollama 生成。
- 支持 Self-RAG 自检。
- 有清晰日志和错误码。

GraphRAG 版验收：

- 能抽取三元组并写入 Neo4j。
- 能查询概念上下游关系。
- 能对比两个概念并返回图谱证据和文本证据。
- 意图路由能在 RAG 和 GraphRAG 间分流。

## 15. Git 与开发规范

- 分支命名：`codex/<feature-name>`。
- 提交粒度：一个提交只做一类变更。
- Go 代码提交前必须运行：

```powershell
$env:GOCACHE="$PWD\\.gocache"
gofmt -w cmd internal
go test ./...
```

- 文档变更应同步更新 README 或 `docs/`。
- 不提交 `.mcp-rag/`、`.gocache/`、本地模型、书籍原文。

## 16. 推荐里程碑

| 里程碑 | 周期 | 结果 |
| --- | --- | --- |
| M0 | 0.5 天 | MCP 服务骨架可运行 |
| M1 | 1-2 天 | 书籍导入、分块、元数据 |
| M2 | 1-2 天 | BM25 检索和引用式回答 |
| M3 | 2-3 天 | Eino Graph + Ollama + Self-RAG |
| M4 | 2-3 天 | SQLite + Milvus + Redis |
| M5 | 3-5 天 | Neo4j GraphRAG 增强 |

建议先完成 M0-M3 作为求职展示主线，再把 M4-M5 作为亮点增强。
