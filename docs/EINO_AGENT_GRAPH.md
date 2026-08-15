# Eino Agent Graph 编排设计

本文档单独定义 `mcp-rag` 的 Eino Agent Graph 编排方案。目标是采用接近业界生产级 RAG Agent 的做法：确定性流程优先、证据优先、可观测、可降级、可测试，而不是把关键路径交给 LLM 自由发挥。

> 实现状态：本文定义的顶层条件 Graph、三类检索路由、证据分支和一次修复环已经落地。Vector、reranker、Neo4j 通过可插拔接口预留，未配置时会在 trace 中明确降级到 BM25；详见 [STAGE3_IMPLEMENTATION.md](STAGE3_IMPLEMENTATION.md)。

## 1. 设计结论

本项目不建议做“完全开放式 Agent”。GraphRAG 的专项落地方案见 [GRAPHRAG_DESIGN.md](GRAPHRAG_DESIGN.md)。最优方案是：

- 用 Eino Graph / Workflow 承载主流程。
- 用 Eino Tool 封装检索、章节读取、图谱查询等外部能力。
- 用 State 显式传递 `book_id`、query、证据、答案、自检结果。
- 让 LLM 只在受控节点中完成意图识别、答案生成、自检修复。
- 对每一步设置超时、错误码、日志、降级策略。

原因：

- 书籍知识库问答的核心不是“让模型自主探索”，而是“让模型基于证据可靠回答”。
- 面试和工程交付都更看重可复现、可调试、可解释。
- Graph 化流程便于替换 BM25、Milvus、reranker、远程 LLM API、Neo4j，而不影响 MCP 入口。

## 2. 总体流程

```mermaid
flowchart TD
    A["MCP search_book 调用"] --> B["InputNormalizeNode"]
    B --> C["SessionLoadNode"]
    C --> D["BookResolveNode"]
    D --> E["IntentRouteNode"]

    E -->|原文定位/定义/解释| F1["TextRetrievalBranch"]
    E -->|概念关系/对比/体系| F2["GraphRetrievalBranch"]
    E -->|不确定| F3["HybridRetrievalBranch"]

    F1 --> G["EvidenceMergeNode"]
    F2 --> G
    F3 --> G

    G --> H["EvidenceFilterNode"]
    H -->|证据不足| I["NoEvidenceAnswerNode"]
    H -->|证据充分| J["PromptBuildNode"]

    J --> K["LLMAnswerNode"]
    K --> L["CitationVerifyNode"]
    L --> M["SelfCheckNode"]

    M -->|通过| N["FormatMCPResultNode"]
    M -->|需修复且未超限| O["RepairRouteNode"]
    O --> F3
    M -->|修复超限| P["SafeFallbackNode"]
    I --> N
    P --> N
```

## 3. 核心 State 设计

State 是 Graph 的主线，不允许节点之间用隐式全局变量传递业务数据。

```go
type SearchState struct {
    RequestID string
    SessionID string

    ToolName string
    BookID   string
    Book     BookMeta

    RawQuery        string
    NormalizedQuery string
    Intent          QueryIntent

    RetrievalHits []Evidence
    GraphHits     []GraphEvidence
    Evidence      []Evidence

    PromptMessages []Message
    DraftAnswer    AnswerDraft
    SelfCheck      SelfCheckResult
    FinalAnswer    MCPAnswer

    RetryCount int
    StartedAt  time.Time
    Trace      []NodeTrace
}
```

关键约束：

- `BookID` 在 `BookResolveNode` 后必须存在。
- 所有 Retrieval 和 Graph 节点都必须读取 State 中的 `BookID`。
- `Evidence` 是 LLM 生成的唯一事实来源。
- `RetryCount` 默认最多 1 次，避免反复自检导致响应不可控。

## 4. 节点职责

### 4.1 InputNormalizeNode

目标：把 MCP 参数转换为标准查询状态。

输入：

- `query`
- `book_id`
- `top_k`
- `session_id`

处理：

- 去除空白、控制字符。
- 限制 query 长度。
- 设置默认 `top_k=5`。
- 生成 `request_id`。

输出效果：

- `RawQuery`
- `NormalizedQuery`
- `RequestID`

失败：

- query 为空，返回 `INVALID_ARGUMENT`。

### 4.2 SessionLoadNode

目标：恢复会话上下文，但不让会话覆盖显式参数。

处理：

- 如果 MCP 参数传入 `book_id`，优先使用参数。
- 如果没有传入，则从 Redis 或本地 session store 查找最近使用的 `book_id`。
- 如果仍无 book，且系统只有一本书，可自动选择。

输出效果：

- `SessionID`
- 可能补全 `BookID`

失败：

- 多本书且无 `book_id`，返回 `BOOK_REQUIRED`。

### 4.3 BookResolveNode

目标：校验书籍存在并加载元数据。

处理：

- 从 SQLite 或 Store 读取 Book。
- 校验索引状态是否为 `indexed`。
- 注入书名、章节数、索引版本。

输出效果：

- `Book`
- 确认有效 `BookID`

失败：

- `BOOK_NOT_FOUND`
- `BOOK_NOT_INDEXED`

### 4.4 IntentRouteNode

目标：判断问题适合走文本 RAG、GraphRAG 或混合检索。

建议实现：

- 第一版用规则路由。
- 第二版用轻量 LLM 分类。
- 分类失败默认走 Hybrid，保证召回充分。

意图枚举：

```go
type QueryIntent string

const (
    IntentDefinition QueryIntent = "definition"
    IntentLookup     QueryIntent = "lookup"
    IntentExplain    QueryIntent = "explain"
    IntentCompare    QueryIntent = "compare"
    IntentRelation   QueryIntent = "relation"
    IntentSystem     QueryIntent = "system"
    IntentHybrid     QueryIntent = "hybrid"
)
```

路由规则：

| 问题类型 | 示例 | 分支 |
| --- | --- | --- |
| 原文定位 | “第 3 章怎么定义 RAG？” | TextRetrieval |
| 概念解释 | “什么是 Self-RAG？” | TextRetrieval |
| 概念对比 | “向量检索和图谱检索区别？” | Hybrid |
| 关系链路 | “A 如何影响 B？” | GraphRetrieval |
| 体系总结 | “这本书的方法论结构是什么？” | Hybrid |

输出效果：

- `Intent`
- `RouteDecision`

### 4.5 TextRetrievalBranch

目标：召回原文证据。

推荐内部子流程：

```text
BM25RetrieveNode
VectorRetrieveNode
FusionNode
RerankNode
AdjacentChunkExpandNode
```

业界较好的做法：

- BM25 和向量检索并行执行。
- 使用 RRF 融合，避免不同分数体系不可比。
- reranker 只处理融合后的 top_n，控制延迟。
- 对 top 命中的相邻 chunk 做小范围扩展，提高上下文完整性。
- 保留所有原始 `chunk_id`，便于引用核验。

输出效果：

- `RetrievalHits`

失败：

- 向量库不可用时降级 BM25。
- reranker 不可用时降级融合分。
- 两路都无结果时进入 `NoEvidenceAnswerNode`。

### 4.6 GraphRetrievalBranch

目标：处理概念关系、上下游、对比、理论链路问题。

推荐内部子流程：

```text
EntityExtractNode
GraphQueryNode
PathRankNode
GraphEvidenceGroundingNode
```

处理：

- 从 query 中抽取实体和关系意图。
- Neo4j 查询必须加 `book_id` 条件。
- 查询结果必须回链到 `evidence_chunk_id`。
- 图谱结论不能单独进入 LLM，必须补充原文 grounding。

输出效果：

- `GraphHits`
- grounded `Evidence`

失败：

- Neo4j 不可用时降级 TextRetrieval。
- 图谱无结果时降级 Hybrid。

### 4.7 HybridRetrievalBranch

目标：复杂问题默认走混合召回。

流程：

- 并行执行 TextRetrieval 和 GraphRetrieval。
- 图谱失败不影响文本召回。
- 文本召回失败时仍可返回图谱关系，但必须标记证据不足。

输出效果：

- `RetrievalHits`
- `GraphHits`

### 4.8 EvidenceMergeNode

目标：把文本证据和图谱证据合并成统一 Evidence。

处理：

- 按 `chunk_id` 去重。
- 相同章节证据按顺序合并。
- 图谱证据按 `evidence_chunk_id` 拉取原文。
- 记录来源：`bm25`、`vector`、`graph`、`expanded`。

输出效果：

- `Evidence`

### 4.9 EvidenceFilterNode

目标：防止低质量证据进入 LLM。

过滤规则：

- 分数低于阈值丢弃。
- 与 query 完全无词面或语义关联的证据丢弃。
- 超出 token budget 的证据按章节多样性裁剪。
- 每次最多给 LLM 8-12 段证据。

输出效果：

- 可直接进入 prompt 的证据包。

失败：

- 证据为空，进入 `NoEvidenceAnswerNode`。

### 4.10 PromptBuildNode

目标：构建严格受控的生成 Prompt。

Prompt 组成：

- System：角色、边界、禁止外部知识。
- Developer：输出格式、引用规则、失败策略。
- User：原始问题。
- Context：证据列表。

核心约束：

```text
你只能基于 <evidence> 中的内容回答。
每个关键结论必须引用 evidence_id。
如果证据不足，明确说明无法从当前书籍判断。
不要使用书外知识补充答案。
```

输出效果：

- `PromptMessages`

### 4.11 LLMAnswerNode

目标：调用 OpenAI Responses API 或 OpenAI 兼容 API 生成结构化草稿。

推荐输出格式：

```json
{
  "conclusion": "string",
  "reasoning": ["string"],
  "citations": [
    {
      "evidence_id": "ev_1",
      "claim": "string"
    }
  ],
  "confidence": "high|medium|low"
}
```

工程要求：

- 设置超时。
- 设置最大输出长度。
- JSON 解析失败时做一次修复解析。
- 模型不可用返回 `LLM_UNAVAILABLE`。

### 4.12 CitationVerifyNode

目标：在 Self-RAG 前做确定性引用校验。

检查：

- citation 的 `evidence_id` 是否存在。
- 每个关键 claim 是否至少有一个 citation。
- answer 是否引用了未提供的章节、页码或书名。

输出效果：

- 更新 `DraftAnswer`
- 生成 `CitationVerifyResult`

失败：

- 引用缺失可进入 SelfCheck 修复。
- 引用伪造直接标记为高风险。

### 4.13 SelfCheckNode

目标：用第二个受控 LLM 调用检查幻觉和引用质量。

检查维度：

- 是否回答了问题。
- 是否存在证据不支持的断言。
- 是否遗漏关键证据。
- 是否跨书。
- 是否需要重新检索。

输出格式：

```json
{
  "passed": true,
  "risk": "low",
  "issues": [],
  "repair_query": ""
}
```

最佳实践：

- SelfCheck 不直接生成最终答案，只给判断和修复建议。
- 修复最多一次。
- 修复后的答案仍要再次经过 CitationVerify。

### 4.14 RepairRouteNode

目标：当自检失败时，决定如何修复。

策略：

- 证据不足：用 `repair_query` 重新 Hybrid 检索。
- 引用不匹配：回到 PromptBuildNode，要求只使用已有证据。
- 答案跑题：回到 LLMAnswerNode。
- 修复次数超限：进入 SafeFallbackNode。

### 4.15 NoEvidenceAnswerNode

目标：没有证据时给出安全答案。

输出：

```json
{
  "conclusion": "未在当前书籍中找到足够相关的原文依据。",
  "reasoning": ["检索结果为空，因此不生成事实性结论。"],
  "citations": [],
  "self_check": {
    "passed": true,
    "risk": "low"
  }
}
```

### 4.16 FormatMCPResultNode

目标：转换为 MCP 工具标准返回。

最终结构：

```json
{
  "book_id": "book_xxx",
  "answer": {
    "conclusion": "string",
    "reasoning": ["string"],
    "citations": []
  },
  "self_check": {
    "passed": true,
    "risk": "low",
    "issues": []
  },
  "trace": {
    "request_id": "req_xxx",
    "intent": "hybrid",
    "retrieval_count": 6,
    "duration_ms": 1234
  }
}
```

## 5. Eino 组件映射

建议映射关系：

| 项目概念 | Eino 概念 | 说明 |
| --- | --- | --- |
| 主问答流程 | Graph / Workflow | 固定、可观测、可测试 |
| 检索器 | Tool / Retriever Component | BM25、Milvus、Graph 查询 |
| LLM 调用 | `llm.Client` | Responses API / 兼容 Chat API |
| Prompt | PromptTemplate | 系统、任务、自检模板 |
| 上下文 | State | book_id、证据、答案、trace |
| 分支 | Branch / Conditional Edge | 意图路由和修复路由 |
| 并行召回 | Parallel Node | BM25 与 Vector 并行 |

## 6. MCP 到 Eino 的调用桥接

MCP 工具函数只做薄封装。

```text
MCP tools/call
  -> DecodeArgs
  -> ValidateArgs
  -> Create SearchState
  -> Run Eino Graph
  -> Convert FinalAnswer to MCP result
```

伪代码：

```go
func (h *SearchBookHandler) Call(ctx context.Context, args SearchBookArgs) (SearchBookResult, error) {
    state := SearchState{
        RequestID: newRequestID(),
        SessionID: args.SessionID,
        BookID: args.BookID,
        RawQuery: args.Query,
    }

    out, err := h.graph.Invoke(ctx, state)
    if err != nil {
        return SearchBookResult{}, toMCPError(err)
    }

    return out.FinalAnswer, nil
}
```

## 7. 多书隔离在 Graph 中的落点

必须在以下节点强制执行：

- `BookResolveNode`：确认 book 存在。
- `TextRetrievalBranch`：BM25、Vector 都带 `book_id`。
- `GraphRetrievalBranch`：Cypher 查询带 `book_id` 属性过滤。
- `PromptBuildNode`：注入当前书名和 book_id。
- `CitationVerifyNode`：引用必须来自当前 book。

任何节点发现 `book_id` 缺失，都应立即返回 `BOOK_REQUIRED`，不要默认跨全库检索。

## 8. 失败降级策略

| 失败点 | 降级策略 | 用户可见结果 |
| --- | --- | --- |
| Session 不存在 | 要求传 `book_id` | `BOOK_REQUIRED` |
| Milvus 不可用 | 降级 BM25 | 正常回答，trace 标记 degraded |
| BM25 无结果 | 尝试向量检索 | 正常或证据不足 |
| reranker 不可用 | 使用融合分数 | 正常回答，trace 标记 degraded |
| LLM API 不可用 | 未配置时返回证据摘要；调用失败时报错 | `LLM_UNAVAILABLE` 或抽取式答案 |
| SelfCheck 失败 | 修复一次 | 成功或安全降级 |
| Neo4j 不可用 | 降级文本 RAG | 正常回答，trace 标记 graph_unavailable |

## 9. 可观测性要求

每个节点必须记录：

- `request_id`
- `node_name`
- `book_id`
- `input_summary`
- `output_summary`
- `duration_ms`
- `status`
- `error_code`

Trace 示例：

```json
{
  "request_id": "req_123",
  "nodes": [
    {"name": "IntentRouteNode", "duration_ms": 12, "status": "ok"},
    {"name": "BM25RetrieveNode", "duration_ms": 18, "status": "ok", "hits": 5},
    {"name": "VectorRetrieveNode", "duration_ms": 44, "status": "degraded"},
    {"name": "SelfCheckNode", "duration_ms": 530, "status": "ok"}
  ]
}
```

日志不能记录完整书籍原文和完整 Prompt，只记录摘要、证据 ID、长度和分数。

## 10. 性能目标

MVP：

- BM25 检索小于 100 ms。
- 单次问答小于 5 秒，不含首次模型加载。
- `top_k` 默认 5。

工程版：

- BM25 与向量召回并行。
- Milvus 查询小于 300 ms。
- reranker 小于 800 ms。
- LLM 超时默认 30 秒。
- SelfCheck 超时默认 15 秒。

GraphRAG：

- 实体抽取离线执行。
- 在线图查询小于 500 ms。
- 复杂路径查询设置最大深度，建议 2-3 跳。

## 11. 推荐实现顺序

### Step 1：定义 State 和节点接口

效果：

- Graph 的输入输出稳定。
- 后续替换检索和 LLM 不影响 MCP。

完成标准：

- `SearchState`、`Evidence`、`Answer`、`SelfCheckResult` 类型稳定。
- 每个节点能单测。

### Step 2：把现有 search_book 改成线性 Graph

流程：

```text
InputNormalize -> BookResolve -> BM25Retrieve -> EvidenceFilter -> ExtractiveAnswer -> FormatResult
```

效果：

- 即使还没接 LLM，也能先跑通 Eino Graph。

### Step 3：接入 PromptBuild 和远程 API LLMAnswer

效果：

- 从抽取式答案升级为生成式答案。
- 输出仍强制带 citation。

### Step 4：加入 CitationVerify 和 SelfCheck

效果：

- 防止伪造引用。
- 无证据或证据不支持时安全降级。

### Step 5：并行检索与融合

效果：

- BM25 + Vector + RRF。
- Milvus 不可用时仍能演示。

### Step 6：加入 IntentRoute 和 GraphRAG 分支

效果：

- 普通问答走 RAG。
- 概念关系和对比问题走 Hybrid。
- 图谱成为加分项，不影响基础问答稳定性。

## 12. 测试矩阵

| 测试 | 目标 |
| --- | --- |
| `InputNormalizeNode` 空 query | 返回 `INVALID_ARGUMENT` |
| `BookResolveNode` 错误 book_id | 返回 `BOOK_NOT_FOUND` |
| `BM25RetrieveNode` 单书检索 | 只返回当前 book 的 chunk |
| `EvidenceFilterNode` 空证据 | 进入 NoEvidence |
| `LLMAnswerNode` 非 JSON 输出 | 尝试修复解析 |
| `CitationVerifyNode` 伪造 evidence_id | 标记失败 |
| `SelfCheckNode` 无引用断言 | 要求修复 |
| `RepairRouteNode` 超限 | 进入 SafeFallback |
| `HybridRetrievalBranch` Neo4j 不可用 | 降级 TextRetrieval |

## 13. 面试讲解版本

可以这样讲：

> 这个项目没有把 Agent 做成不可控的自由规划器，而是用 Eino Graph 把 RAG 问答拆成确定性节点。MCP 层只负责协议和工具暴露，Graph 层负责 book_id 隔离、意图路由、并行召回、融合重排、受控生成、引用校验和 Self-RAG 自检。这样既能展示 Agent 编排能力，也能保证企业知识库场景最需要的可追踪、可复现和低幻觉。

关键亮点：

- 确定性 Graph，而不是开放式乱跑 Agent。
- BM25 + Vector 并行召回，RRF 融合，reranker 可插拔。
- GraphRAG 只增强复杂关系问题，不阻塞基础链路。
- CitationVerify 是确定性校验，SelfCheck 是语义校验，两层防幻觉。
- 所有节点都有 trace，面试可以直接展示每一步耗时和结果。

## 14. 参考

- [Eino 官方文档](https://www.cloudwego.io/docs/eino/)
- [MCP 官方文档](https://modelcontextprotocol.io/)
- [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk)
