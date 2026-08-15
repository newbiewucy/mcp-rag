# 阶段 3 实现说明：设计版 Eino Agent Graph

阶段 3 已按 [EINO_AGENT_GRAPH.md](EINO_AGENT_GRAPH.md) 的顶层流程重构为带条件分支和一次有界修复环的 Eino Graph。Graph 保持证据优先和确定性控制；阶段 4 的远程 LLM API 作为受控节点接入，不改变主编排结构。

## 当前 Graph

```mermaid
flowchart TD
    A["START"] --> B["InputNormalizeNode"]
    B --> C["SessionLoadNode"]
    C --> D["BookResolveNode"]
    D --> E["IntentRouteNode"]

    E -->|text| F1["TextRetrievalBranch"]
    E -->|graph| F2["GraphRetrievalBranch"]
    E -->|hybrid| F3["HybridRetrievalBranch"]
    F1 --> G["EvidenceMergeNode"]
    F2 --> G
    F3 --> G
    G --> H["EvidenceFilterNode"]

    H -->|empty| I["NoEvidenceAnswerNode"]
    H -->|sufficient| J["PromptBuildNode"]
    J --> K["LLMAnswerNode"]
    K --> L["CitationVerifyNode"]
    L --> M["SelfCheckNode"]

    M -->|passed| N["FormatMCPResultNode"]
    M -->|repairable| O["RepairRouteNode"]
    M -->|repair limit| P["SafeFallbackNode"]
    O -->|new evidence| F3
    O -->|citation repair| J
    O -->|answer repair| K
    I --> N
    P --> N
    N --> Z["END"]
```

Eino 使用 `AddBranch` 构建意图、证据、自检和修复四个条件分支，默认 `AnyPredecessor` 模式允许修复环；`WithMaxRunSteps(50)` 提供运行时上限，业务层另将修复次数限制为 1。

## 节点与当前实现

| 设计节点 | 当前实现 |
| --- | --- |
| InputNormalize | 清理控制字符、限制 query 4000 字符、限制 top_k、生成 request_id |
| SessionLoad | 显式 book_id 优先；否则从共享内存 SessionStore 恢复；Redis 可后续替换 |
| BookResolve | 校验 book_id、书籍存在性和 `indexed` 状态，并回写会话 |
| IntentRoute | 规则识别 definition、lookup、explain、compare、relation、system、hybrid |
| TextRetrieval | BM25 与可选 Vector 并行；RRF 融合；可选 reranker；相邻 chunk 扩展 |
| GraphRetrieval | 调用可插拔 GraphRetriever，强制 book_id 和 evidence_chunk_id；不可用时回退 Text |
| HybridRetrieval | 文本召回加可选图召回；图能力失败不阻塞文本结果 |
| EvidenceMerge | 按 chunk_id 去重，将图结果回链到当前书籍原文 |
| EvidenceFilter | 过滤空、跨书和非正分证据，控制数量并优先章节多样性 |
| NoEvidenceAnswer | 不调用 LLM，直接安全拒答 |
| PromptBuild | 注入书名、book_id、证据边界、JSON 与 citation 规则 |
| LLMAnswer | 阶段 4 API 已配置时生成；否则抽取式降级 |
| CitationVerify | 确定性校验 citation 属于当前 book 和 evidence |
| SelfCheck | 确定性检查加可选 LLM 语义检查 |
| RepairRoute | 证据问题回 Hybrid；引用问题回 Prompt；答案问题回 LLM |
| SafeFallback | 一次修复仍失败时返回安全降级答案 |
| FormatMCPResult | 汇总 answer、self_check、trace 和总耗时 |

## 可插拔能力与真实状态

- `VectorRetriever`：接口和并行/RRF 流程已实现，仓库暂未提供 Milvus 适配器；缺失时 trace 标记 `vector_retriever_unavailable`。
- `Reranker`：接口和降级流程已实现，暂未提供模型适配器；缺失时保留融合分数。
- `GraphRetriever`：接口、路由、grounding 和降级流程已实现，暂未提供 Neo4j 适配器；Graph 路由会回退 BM25。
- `SessionStore`：当前使用共享内存实现，服务重启后不保留；后续可替换 Redis。

因此，当前编排结构已经与设计方案一致，但没有把尚未部署的外部基础设施描述成已完成能力。

## State 与 Trace

`SearchState` 显式携带：

- request/session/tool/book/query
- intent 和 route
- BM25、Vector、Graph、融合后 Evidence
- Prompt、Answer、Citation 和 SelfCheck
- retry_count、repair_target 和 max_repair_count
- 节点 Trace 与降级原因

每个节点记录安全的 input/output 摘要、状态、耗时和错误码，不记录完整书籍正文或完整 Prompt。最终 Trace 额外返回 intent、route、命中数、graph 命中数、修复次数、生成模式、模型和降级列表。

## 验收

测试覆盖：

- Text、Graph、Hybrid 三条真实条件路径。
- Vector + BM25 融合和 reranker 注入。
- Graph evidence 回链到当前 book chunk。
- 多书环境中的 session book_id 恢复。
- 无证据直接进入 NoEvidence。
- 引用伪造触发一次修复。
- 修复成功和修复超限 SafeFallback。
- API 生成与语义 Self-RAG。

```powershell
go test ./...
go vet ./...
go build ./cmd/mcp-rag
```
