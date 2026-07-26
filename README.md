# Eino + MCP 书籍知识库 Agent

面向 Cursor、Claude Desktop 等 MCP 客户端的全 Go 书籍知识库 Agent 项目。项目目标不是简单做一个“文件搜索工具”，而是完成一条可展示、可面试讲解、可逐步工程化的 AI 应用链路：MCP 协议接入、Eino Agent 编排、书籍解析、RAG 检索、引用式回答、Self-RAG 自检，并预留 GraphRAG 知识图谱增强。

## 1. 项目合理性分析

这个项目方向是合理的，尤其适合作为 Go AI 应用、企业知识库、Agent 工程方向的求职项目。

核心原因：

- MCP 是客户端和外部工具之间的标准协议，适合展示“AI 工具服务化”能力。
- Eino 是 Go 生态中面向 LLM 应用编排的框架，适合承载 Agent、RAG、Graph、Tool、State 等业务逻辑。
- 书籍知识库比普通网页 RAG 更适合做可控演示，因为书籍有章节、页码、目录、引用边界。
- 多书隔离、引用溯源、Self-RAG 自检、GraphRAG 扩展都是面试中容易讲清楚的工程点。

但原始设想中有几处需要收敛：

- 7 天内同时完成 PDF、EPUB、Milvus、BM25、reranker、Ollama、Redis、Claude/Cursor 联调，风险较高。
- `go-mcp` 需要明确具体 SDK。建议优先选官方 Go SDK `modelcontextprotocol/go-sdk`，避免依赖不稳定第三方封装。
- PDF 解析质量不可控，真实工程中应把 PDF 作为适配器而不是核心链路阻塞点。
- 本地 bge-reranker 量化模型接入成本高，第一版可以先做接口和可插拔重排器。
- GraphRAG 不应进入 MVP 必做链路，否则会拖慢主线闭环。

结论：项目可行，但应该按“可演示 MVP -> 工程增强 -> 图谱加分”的路线推进。

## 2. 推荐最终架构

```mermaid
flowchart LR
    Client["Cursor / Claude Desktop"] --> MCP["MCP 接入层"]
    MCP --> Agent["Eino Agent 编排层"]
    Agent --> Router["意图路由"]
    Router --> RAG["向量 + BM25 检索"]
    Router --> Graph["GraphRAG 查询"]
    RAG --> Rerank["重排与过滤"]
    Graph --> Merge["证据融合"]
    Rerank --> Merge
    Merge --> LLM["Ollama LLM 推理"]
    LLM --> Check["Self-RAG 自检"]
    Check --> Result["结构化 MCP 返回"]

    Loader["Book Loader"] --> Chunk["章节感知分块"]
    Chunk --> VectorDB["Milvus"]
    Chunk --> MetaDB["SQLite"]
    Chunk --> GraphDB["Neo4j 可选"]
    Agent --> Cache["Redis 会话缓存"]
```

分层职责：

- MCP 接入层：只做协议、工具注册、参数校验、错误返回。
- Eino 编排层：负责 State、Tool 调用、Graph 流程、路由、自检。
- 资源引擎层：负责书籍解析、检索、重排、LLM、图谱。
- 持久存储层：负责 SQLite、Milvus、Redis、Neo4j。

## 3. 阶段化实现计划

Agent 编排的详细设计见 [docs/EINO_AGENT_GRAPH.md](docs/EINO_AGENT_GRAPH.md)。GraphRAG 的落地方案见 [docs/GRAPHRAG_DESIGN.md](docs/GRAPHRAG_DESIGN.md)。阶段 0 的实现说明见 [docs/STAGE0_IMPLEMENTATION.md](docs/STAGE0_IMPLEMENTATION.md)，阶段 1 的实现说明见 [docs/STAGE1_IMPLEMENTATION.md](docs/STAGE1_IMPLEMENTATION.md)，阶段 2 的实现说明见 [docs/STAGE2_IMPLEMENTATION.md](docs/STAGE2_IMPLEMENTATION.md)，阶段 3 的实现说明见 [docs/STAGE3_IMPLEMENTATION.md](docs/STAGE3_IMPLEMENTATION.md)。

### 阶段 0：项目骨架与技术定型

目标效果：仓库能启动一个 MCP stdio 服务，客户端可以看到工具列表。

技术路径：

- 初始化 Go module。
- 建立 `cmd/`、`internal/`、`pkg/`、`configs/`、`docs/`。
- 引入配置、日志、错误码、统一响应结构。
- 确认 MCP SDK 选型，建议优先使用官方 Go SDK。
- 建立本地 JSON 或 SQLite 最小元数据存储。

交付物：

- `go run ./cmd/mcp-rag`
- `tools/list` 可返回 `load_book`、`list_books`、`search_book`、`get_chapter`
- README 中包含客户端配置示例

### 阶段 1：书籍导入与分块

目标效果：可以导入一本 TXT/Markdown/EPUB 书籍，并生成带章节信息的文本块。

技术路径：

- 实现 `BookLoader` 接口：
  - `Load(path) -> BookDocument`
  - `BookDocument` 包含 title、format、chapters、raw text、metadata。
- 第一优先级支持 TXT/Markdown。
- 第二优先级支持 EPUB。
- PDF 放到增强任务中，避免早期被解析质量拖住。
- 实现章节识别：
  - Markdown 标题。
  - 中文“第 x 章/节/篇”。
  - 英文 `Chapter N`。
- 实现分块策略：
  - 章节优先。
  - 目标长度 600-1000 tokens 或 800-1200 中文字符。
  - overlap 10%-15%。
  - 每个 chunk 携带 `book_id`、`chapter`、`page`、`chunk_index`。

交付物：

- `load_book` 返回 `book_id`、章节数、chunk 数。
- SQLite 写入书籍元数据。
- 分块结果可查询、可复现、可测试。

### 阶段 2：基础 RAG 检索闭环

目标效果：用户可以对指定书籍提问，系统返回有引用的答案。

技术路径：

- 实现 BM25 检索作为第一版基线。
- 接入 embedding 模型后加入向量检索。
- 检索融合策略：
  - BM25 top_k。
  - Vector top_k。
  - RRF 或加权分数融合。
- 实现轻量 reranker 接口：
  - MVP 可先按分数和章节去重。
  - 后续替换为 bge-reranker。
- 统一证据结构：
  - `text`
  - `chapter`
  - `page`
  - `score`
  - `source_id`

交付物：

- `search_book` 返回 `conclusion`、`reasoning`、`citations`。
- 无引用时拒绝生成确定性结论。
- 单测覆盖 BM25、分块、book_id 隔离。

### 阶段 3：Eino Agent Graph 编排

目标效果：业务逻辑从普通函数升级为 Eino Graph，可展示 Agent 工程能力。

技术路径：

- 定义全局 State：
  - `session_id`
  - `book_id`
  - `query`
  - `retrieved_chunks`
  - `draft_answer`
  - `self_check_result`
- 封装 Eino Tools：
  - `RetrievalTool`
  - `ChapterTool`
  - `BookMetaTool`
- 构建基础 Graph：
  - `InputNormalize -> Retrieval -> PromptBuild -> LLMGenerate -> SelfCheck -> FormatMCPResult`
- Prompt 模板分三类：
  - 系统约束：只基于书籍原文回答。
  - 任务提示：要求分步推理和引用。
  - 自检提示：检查无引用结论、跨书内容、引用不匹配。

交付物：

- `search_book` 内部走 Eino Graph。
- 日志能显示每个节点耗时和输入输出摘要。
- 失败时能定位是检索、生成还是自检失败。

### 阶段 4：LLM 与本地私有化

目标效果：系统可以调用本地 Ollama 模型生成自然语言答案。

技术路径：

- 封装 `LLMClient` 接口。
- 实现 Ollama 适配器。
- 推荐默认模型：
  - 中文问答：Qwen2.5 或 Qwen3 系列本地模型。
  - 英文技术书：Llama 3 系列或 Qwen coder 类模型。
- 增加超时、重试、最大上下文长度控制。
- 对引用内容做 token 预算裁剪。

交付物：

- 无外部 API 依赖。
- 模型不可用时返回清晰 MCP 错误。
- 回答中每个关键结论都能落到 citation。

### 阶段 5：工程化存储与缓存

目标效果：从演示版升级为可长期运行的本地知识库服务。

技术路径：

- SQLite：
  - `books`
  - `chapters`
  - `chunks`
  - `ingest_jobs`
- Milvus：
  - 小规模可单 collection + `book_id` filter。
  - 面试展示可讲“按书 collection 隔离”的优缺点。
- Redis：
  - session state。
  - 高频 query 检索缓存。
  - ingest job 状态。
- 配置使用 Viper。
- 日志使用 Zap 或 slog，二选一即可，避免过度堆栈。

交付物：

- 服务重启后书籍和索引仍可用。
- 支持查看导入状态。
- 支持删除书籍及其索引。

### 阶段 6：GraphRAG 可选增强

目标效果：对概念关系、理论对比、上下游链路问题，系统能使用知识图谱增强回答。

技术路径：

- 新增 MCP 工具：
  - `extract_book_graph`
  - `query_entity_relation`
- 新增 Eino Tools：
  - `GraphExtractTool`
  - `GraphQueryTool`
- 三元组结构：
  - `subject`
  - `predicate`
  - `object`
  - `book_id`
  - `chapter`
  - `evidence_chunk_id`
  - `confidence`
- Neo4j 查询必须强制带 `book_id`。
- 增加意图路由：
  - 定义、原文定位、细节解释：走 RAG。
  - 关系、对比、体系、推导链：走 GraphRAG 或混合检索。

交付物：

- 能查询某个概念的上下游关系。
- 能对两个概念做书内依据对比。
- README 中有 GraphRAG 示例和架构图。

## 4. 推荐目录结构

```text
mcp-rag/
  cmd/
    mcp-rag/
      main.go
  internal/
    agent/
      graph.go
      state.go
      prompts.go
      tools.go
    mcpserver/
      server.go
      tools.go
      errors.go
    ingest/
      loader.go
      chunker.go
      pdf.go
      epub.go
    retrieval/
      bm25.go
      vector.go
      fusion.go
      rerank.go
    llm/
      client.go
      ollama.go
    storage/
      sqlite.go
      milvus.go
      redis.go
      neo4j.go
    graph/
      extract.go
      query.go
    config/
      config.go
  configs/
    config.example.yaml
  docs/
    PROJECT_SPEC.md
    API.md
    ARCHITECTURE.md
  scripts/
    dev.ps1
    test.ps1
  testdata/
    books/
  README.md
  go.mod
```

## 5. MCP 工具设计

### load_book

导入并索引书籍。

输入：

```json
{
  "path": "C:\\books\\rag.md",
  "title": "RAG Handbook",
  "force_reindex": false
}
```

输出：

```json
{
  "book_id": "book_abc123",
  "title": "RAG Handbook",
  "chapter_count": 12,
  "chunk_count": 348,
  "status": "indexed"
}
```

### list_books

列出书籍元数据。

### search_book

基于书籍原文问答。

输入：

```json
{
  "book_id": "book_abc123",
  "query": "GraphRAG 相比向量检索解决了什么问题？",
  "top_k": 5
}
```

输出必须包含：

- `conclusion`
- `reasoning`
- `citations`
- `self_check`

### get_chapter

读取指定章节原文。

### extract_book_graph

可选工具。对书籍批量抽取实体关系。

### query_entity_relation

可选工具。查询概念关系、路径和对比。

## 6. 面试讲解重点

- MCP 和 Eino 职责分离：MCP 是协议网关，Eino 是业务编排核心。
- 多书隔离：State、检索过滤、向量库、图数据库、Prompt 五层隔离。
- Self-RAG：无引用不回答，引用不匹配则重检索或降级。
- GraphRAG：解决纯向量检索对概念关系、体系结构、跨章节推导不敏感的问题。
- Go 工程化：接口隔离、上下文取消、日志追踪、可插拔存储、可测试检索。

## 7. 本仓库当前状态

当前仓库已经包含一个轻量 Go MVP 骨架：

- MCP stdio JSON-RPC 服务。
- `load_book`、`list_books`、`search_book`、`get_chapter`。
- TXT/Markdown/EPUB 基础解析。
- 章节感知分块。
- Go 原生 BM25 检索。
- JSON 本地持久化。

它用于验证协议和核心 RAG 闭环。正式版本应按上面的阶段计划逐步替换为 Eino、SQLite、Milvus、Ollama 和可选 Neo4j。

## 8. 本地运行

```powershell
$env:GOCACHE="$PWD\\.gocache"
go test ./...
go run ./cmd/mcp-rag
```

Claude Desktop 或 Cursor MCP 配置示例：

```json
{
  "mcpServers": {
    "mcp-rag": {
      "command": "go",
      "args": ["run", "C:\\Users\\Admin\\Documents\\mcp-rag\\cmd\\mcp-rag"],
      "env": {
        "MCP_RAG_DATA_DIR": "C:\\Users\\Admin\\Documents\\mcp-rag\\.mcp-rag"
      }
    }
  }
}
```

当前 Stage 3 版本已使用官方 MCP Go SDK 注册 `load_book`、`list_books`、`search_book`、`get_chapter`。其中 `load_book` 已支持 TXT/Markdown/EPUB 导入、章节识别和分块，`get_chapter` 已支持读取章节原文，`search_book` 已通过 Eino Graph 执行 BM25 检索、Prompt 构建、引用校验和 Self-RAG 硬自检；LLM 生成会在后续阶段补齐。

## 9. 参考

- [Eino 官方文档](https://www.cloudwego.io/docs/eino/)
- [Model Context Protocol 官方文档](https://modelcontextprotocol.io/)
- [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk)
