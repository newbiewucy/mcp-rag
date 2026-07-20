# GraphRAG 设计与实现方案

本文档定义 `mcp-rag` 项目中的 GraphRAG 怎么做。目标不是为了“加一个图数据库显得高级”，而是让书籍知识库在以下问题上明显强于纯向量 RAG：

- 概念之间的关系、上下游、因果链路。
- 跨章节理论体系总结。
- 多个模型、方法、人物、术语之间的对比。
- “A 如何影响 B”“某理论由哪些部分组成”这类结构化问题。

核心结论：GraphRAG 在本项目中作为 **RAG 增强分支**，不替代文本 RAG。所有图谱结论必须回链到原文 chunk，最终回答仍要有 citation。

## 1. 业界最佳实践取舍

GraphRAG 建议采用“两阶段”架构：

```text
离线 Indexing：书籍文本 -> chunk -> 实体/关系/声明抽取 -> 图谱写入 -> 社区/主题摘要
在线 Query：问题 -> 意图识别 -> 实体链接 -> 图查询 -> 原文 grounding -> 与文本证据融合 -> LLM 回答
```

这样做的原因：

- 图谱抽取成本高，适合离线任务，不适合每次问答实时全书抽取。
- 在线查询要快，应该只做实体链接、图查询、证据回链和融合。
- 图谱边本身不是最终证据，必须绑定原文 `chunk_id`。
- GraphRAG 最适合结构关系，不适合替代原文定位和细节查找。

本项目采用三个查询模式：

| 模式 | 适用问题 | 数据来源 |
| --- | --- | --- |
| Local GraphRAG | 某个实体的关系、上下游、定义网络 | 实体邻域 + 原文 chunk |
| Global GraphRAG | 全书主题、方法论结构、整体脉络 | 社区摘要 + 关键实体 |
| Hybrid GraphRAG | 对比、推导链、复杂解释 | 图谱关系 + BM25/向量文本证据 |

## 2. 总体架构

```mermaid
flowchart TD
    subgraph Offline["离线图谱构建"]
        A["Book Chunks"] --> B["GraphExtractNode"]
        B --> C["EntityNormalizeNode"]
        C --> D["RelationNormalizeNode"]
        D --> E["EvidenceValidateNode"]
        E --> F["Neo4jWriteNode"]
        F --> G["CommunityDetectNode 可选"]
        G --> H["CommunitySummaryNode 可选"]
    end

    subgraph Online["在线 GraphRAG 查询"]
        Q["User Query"] --> I["IntentRouteNode"]
        I --> J["EntityLinkNode"]
        J --> K["GraphQueryPlanNode"]
        K --> L["Neo4jGraphQueryNode"]
        L --> M["GraphEvidenceGroundingNode"]
        M --> N["GraphTextMergeNode"]
        N --> O["LLMAnswerNode"]
        O --> P["CitationVerify + SelfCheck"]
    end

    F --> L
```

## 3. 图数据模型

### 3.1 节点类型

```text
(:Book)
(:Chapter)
(:Chunk)
(:Entity)
(:Claim)
(:Community)
```

### 3.2 关系类型

```text
(:Book)-[:HAS_CHAPTER]->(:Chapter)
(:Chapter)-[:HAS_CHUNK]->(:Chunk)
(:Chunk)-[:MENTIONS]->(:Entity)
(:Entity)-[:RELATES_TO]->(:Entity)
(:Claim)-[:SUPPORTED_BY]->(:Chunk)
(:Claim)-[:ABOUT]->(:Entity)
(:Entity)-[:IN_COMMUNITY]->(:Community)
(:Community)-[:SUMMARIZED_BY]->(:Claim)
```

### 3.3 属性设计

#### Book

```json
{
  "book_id": "book_xxx",
  "title": "string",
  "author": "string",
  "format": "pdf|epub|md|txt",
  "created_at": "datetime"
}
```

#### Chapter

```json
{
  "chapter_id": "chapter_xxx",
  "book_id": "book_xxx",
  "title": "string",
  "order": 1,
  "page_from": 1,
  "page_to": 20
}
```

#### Chunk

```json
{
  "chunk_id": "chunk_xxx",
  "book_id": "book_xxx",
  "chapter_id": "chapter_xxx",
  "chapter_title": "string",
  "chunk_index": 12,
  "text": "原文片段",
  "page": 32
}
```

#### Entity

```json
{
  "entity_id": "entity_xxx",
  "book_id": "book_xxx",
  "name": "检索增强生成",
  "canonical_name": "RAG",
  "type": "Concept|Method|Person|Organization|Theory|Metric|Tool|Other",
  "aliases": ["RAG", "Retrieval-Augmented Generation"],
  "description": "只基于书中证据生成的简短描述"
}
```

#### RELATES_TO

```json
{
  "book_id": "book_xxx",
  "relation": "improves|depends_on|part_of|contrasts_with|causes|uses|defines|explains|evaluates|related_to",
  "description": "关系解释",
  "confidence": 0.86,
  "evidence_chunk_id": "chunk_xxx",
  "evidence_quote": "原文短引文",
  "source": "llm_extract",
  "created_at": "datetime"
}
```

#### Claim

```json
{
  "claim_id": "claim_xxx",
  "book_id": "book_xxx",
  "text": "书中支持的事实性声明",
  "confidence": 0.82,
  "evidence_chunk_id": "chunk_xxx"
}
```

## 4. Neo4j 约束与索引

每个实体都必须带 `book_id`，避免不同书籍中的同名概念混在一起。

```cypher
CREATE CONSTRAINT book_id_unique IF NOT EXISTS
FOR (b:Book)
REQUIRE b.book_id IS UNIQUE;

CREATE CONSTRAINT chapter_id_unique IF NOT EXISTS
FOR (c:Chapter)
REQUIRE c.chapter_id IS UNIQUE;

CREATE CONSTRAINT chunk_id_unique IF NOT EXISTS
FOR (c:Chunk)
REQUIRE c.chunk_id IS UNIQUE;

CREATE CONSTRAINT entity_key_unique IF NOT EXISTS
FOR (e:Entity)
REQUIRE (e.book_id, e.canonical_name, e.type) IS UNIQUE;

CREATE INDEX entity_book_name IF NOT EXISTS
FOR (e:Entity)
ON (e.book_id, e.canonical_name);

CREATE INDEX relation_book IF NOT EXISTS
FOR ()-[r:RELATES_TO]-()
ON (r.book_id);

CREATE FULLTEXT INDEX entity_fulltext IF NOT EXISTS
FOR (e:Entity)
ON EACH [e.name, e.canonical_name, e.description];
```

如果使用 Neo4j 向量索引做实体语义链接，可增加：

```cypher
CREATE VECTOR INDEX entity_embedding IF NOT EXISTS
FOR (e:Entity)
ON (e.embedding)
OPTIONS {
  indexConfig: {
    `vector.dimensions`: 768,
    `vector.similarity_function`: 'cosine'
  }
};
```

## 5. 离线图谱构建流程

离线构建由 MCP 工具 `extract_book_graph` 触发，也可以在 `load_book` 后异步启动。

```mermaid
sequenceDiagram
    participant Client as MCP Client
    participant MCP as MCP Server
    participant Eino as Eino Graph
    participant LLM as Ollama LLM
    participant Neo4j as Neo4j
    participant SQLite as SQLite

    Client->>MCP: extract_book_graph(book_id)
    MCP->>Eino: Run GraphBuildWorkflow
    Eino->>SQLite: Load chunks by book_id
    loop each batch
        Eino->>LLM: Extract entities/relations/claims
        LLM-->>Eino: JSON extraction result
        Eino->>Eino: Normalize + validate
        Eino->>Neo4j: MERGE nodes and relationships
    end
    Eino->>Neo4j: Optional community detection
    Eino->>SQLite: Update graph_index_status
    Eino-->>MCP: graph stats
```

### 5.1 GraphBuildWorkflow

```text
GraphBuildInputNode
  -> LoadChunksNode
  -> ChunkBatchNode
  -> GraphExtractNode
  -> ExtractJSONRepairNode
  -> EntityNormalizeNode
  -> RelationNormalizeNode
  -> EvidenceValidateNode
  -> Neo4jWriteNode
  -> GraphQualityReportNode
  -> OptionalCommunityNode
  -> BuildResultNode
```

### 5.2 ChunkBatchNode

目标：把 chunk 分批送入 LLM，控制 token 和成本。

建议：

- 每批 3-5 个 chunk。
- 每批不超过模型上下文的 50%。
- 保留 `chunk_id`、章节、页码。
- 失败批次可单独重试。

输出效果：

- `GraphExtractBatch`

### 5.3 GraphExtractNode

目标：从原文中抽取实体、关系、声明。

Prompt 约束：

```text
你是书籍知识图谱抽取器。
只能抽取 evidence 中明确出现或可直接支持的信息。
不要使用外部知识。
每个 entity、relation、claim 必须给出 evidence_chunk_id。
relation 必须给出 evidence_quote。
不确定的内容不要输出。
输出严格 JSON。
```

推荐 JSON 输出：

```json
{
  "entities": [
    {
      "name": "RAG",
      "canonical_name": "Retrieval-Augmented Generation",
      "type": "Method",
      "aliases": ["检索增强生成"],
      "description": "先检索相关原文，再让模型基于证据生成答案",
      "evidence_chunk_id": "chunk_001",
      "confidence": 0.91
    }
  ],
  "relations": [
    {
      "subject": "GraphRAG",
      "subject_type": "Method",
      "predicate": "improves",
      "object": "Vector RAG",
      "object_type": "Method",
      "description": "GraphRAG 在概念关系和跨章节结构化推理上增强向量 RAG",
      "evidence_chunk_id": "chunk_002",
      "evidence_quote": "图谱可以保留概念之间的上下游关系、对比关系和推导路径",
      "confidence": 0.88
    }
  ],
  "claims": [
    {
      "text": "多书籍知识库必须强制隔离数据",
      "about": ["book_id", "数据隔离"],
      "evidence_chunk_id": "chunk_003",
      "confidence": 0.94
    }
  ]
}
```

### 5.4 EntityNormalizeNode

目标：解决同义词、缩写、大小写、中英文混写。

规则：

- 英文缩写保留为 alias。
- `canonical_name` 优先使用书中主要叫法。
- 同一 `book_id` 内 `(canonical_name, type)` 唯一。
- 不跨书合并实体。

示例：

```text
检索增强生成、RAG、Retrieval-Augmented Generation
=> canonical_name: RAG
=> aliases: ["检索增强生成", "Retrieval-Augmented Generation"]
```

### 5.5 RelationNormalizeNode

目标：避免关系类型无限膨胀。

建议维护一组通用 predicate：

```text
defines
part_of
depends_on
uses
improves
contrasts_with
causes
leads_to
evaluates
explains
similar_to
related_to
```

LLM 抽取出的自由关系需要映射到上述枚举；无法映射时用 `related_to`，但 description 必须保留原始含义。

### 5.6 EvidenceValidateNode

目标：防止把幻觉三元组写入图数据库。

校验规则：

- `evidence_chunk_id` 必须存在且属于当前 `book_id`。
- `evidence_quote` 必须能在 chunk 文本中模糊匹配。
- `confidence < 0.65` 的关系不写入主图，可写入待审核表。
- subject/object 至少一个必须能在证据文本附近出现。
- 不允许关系跨 `book_id`。

### 5.7 Neo4jWriteNode

写入策略：

- `Book`、`Chapter`、`Chunk` 用 `MERGE`。
- `Entity` 用 `(book_id, canonical_name, type)` 合并。
- `RELATES_TO` 不只按实体对合并，还要保留 `relation` 和 `evidence_chunk_id`。
- 多条证据支持同一关系时，可以保留多条边，或者增加 `evidence_count`。

Cypher 示例：

```cypher
MERGE (s:Entity {
  book_id: $book_id,
  canonical_name: $subject_canonical,
  type: $subject_type
})
ON CREATE SET
  s.name = $subject_name,
  s.aliases = $subject_aliases,
  s.description = $subject_description

MERGE (o:Entity {
  book_id: $book_id,
  canonical_name: $object_canonical,
  type: $object_type
})
ON CREATE SET
  o.name = $object_name,
  o.aliases = $object_aliases,
  o.description = $object_description

MATCH (c:Chunk {chunk_id: $evidence_chunk_id, book_id: $book_id})
MERGE (s)-[r:RELATES_TO {
  book_id: $book_id,
  relation: $relation,
  evidence_chunk_id: $evidence_chunk_id
}]->(o)
SET
  r.description = $description,
  r.confidence = $confidence,
  r.evidence_quote = $evidence_quote,
  r.updated_at = datetime()

MERGE (c)-[:MENTIONS]->(s)
MERGE (c)-[:MENTIONS]->(o);
```

## 6. 社区摘要与全局 GraphRAG

如果只做实体关系图，GraphRAG 已经能支持局部关系问题；如果要支持“全书主题是什么”“这本书的方法论结构是什么”，需要增加社区摘要。

推荐做法：

1. 按实体关系图做社区发现。
2. 每个 community 收集核心实体、核心关系、代表 chunk。
3. 调用 LLM 生成 community summary。
4. 在线查询全局问题时，先召回 community summary，再回链代表证据。

可选实现路径：

- 有 Neo4j GDS：使用 Louvain / Leiden / Weakly Connected Components。
- 无 Neo4j GDS：先用 Go 做 connected components 或按章节聚类。
- MVP：不做社区发现，只做 Local GraphRAG 和 Hybrid GraphRAG。

Community 节点：

```json
{
  "community_id": "community_xxx",
  "book_id": "book_xxx",
  "level": 0,
  "title": "RAG 系统工程化",
  "summary": "该社区围绕检索、重排、引用校验和自检构成完整 RAG 流程",
  "entity_count": 18,
  "relation_count": 42,
  "representative_chunk_ids": ["chunk_1", "chunk_5"]
}
```

## 7. 在线 GraphRAG 查询流程

### 7.1 查询分支

```text
GraphIntentNode
  -> EntityLinkNode
  -> GraphQueryPlanNode
  -> Neo4jQueryNode
  -> GraphPathRankNode
  -> EvidenceGroundingNode
  -> GraphTextMergeNode
  -> PromptBuildNode
  -> LLMAnswerNode
  -> CitationVerifyNode
  -> SelfCheckNode
```

### 7.2 EntityLinkNode

目标：把用户问题中的自然语言概念链接到图谱实体。

策略：

- 规则匹配：实体名、alias、canonical_name。
- Neo4j full-text 查询。
- 可选：实体 embedding 向量召回。
- 多候选时用 LLM 或 reranker 判断。

Cypher 示例：

```cypher
CALL db.index.fulltext.queryNodes('entity_fulltext', $query, {limit: 10})
YIELD node, score
WHERE node.book_id = $book_id
RETURN node.entity_id AS entity_id,
       node.canonical_name AS name,
       node.type AS type,
       node.description AS description,
       score
ORDER BY score DESC
LIMIT $limit;
```

输出：

```json
{
  "linked_entities": [
    {
      "entity_id": "entity_rag",
      "name": "RAG",
      "score": 0.92
    }
  ]
}
```

### 7.3 GraphQueryPlanNode

目标：根据意图生成图查询计划，不让 LLM 直接拼接任意 Cypher。

查询计划枚举：

```text
NEIGHBORHOOD
PATH_BETWEEN
COMPARE_ENTITIES
COMMUNITY_SUMMARY
CLAIM_LOOKUP
```

计划结构：

```json
{
  "plan_type": "PATH_BETWEEN",
  "start_entity": "GraphRAG",
  "end_entity": "Vector RAG",
  "max_depth": 2,
  "relation_filter": ["improves", "contrasts_with", "uses"]
}
```

安全要求：

- LLM 只能输出计划 JSON。
- Go 代码根据计划选择预定义 Cypher 模板。
- 不接受 LLM 直接生成的 Cypher。

### 7.4 Neo4jQueryNode

#### 邻域查询

```cypher
MATCH (e:Entity {book_id: $book_id, canonical_name: $entity})
MATCH path = (e)-[r:RELATES_TO*1..2]-(n:Entity)
WHERE all(rel IN relationships(path) WHERE rel.book_id = $book_id)
RETURN path
LIMIT $limit;
```

#### 两实体路径查询

```cypher
MATCH (a:Entity {book_id: $book_id, canonical_name: $start_entity})
MATCH (b:Entity {book_id: $book_id, canonical_name: $end_entity})
MATCH path = shortestPath((a)-[:RELATES_TO*1..3]-(b))
WHERE all(rel IN relationships(path) WHERE rel.book_id = $book_id)
RETURN path
LIMIT 5;
```

#### 概念对比查询

```cypher
MATCH (a:Entity {book_id: $book_id, canonical_name: $left_entity})
MATCH (b:Entity {book_id: $book_id, canonical_name: $right_entity})
OPTIONAL MATCH (a)-[ra:RELATES_TO]-(na:Entity)
WHERE ra.book_id = $book_id
OPTIONAL MATCH (b)-[rb:RELATES_TO]-(nb:Entity)
WHERE rb.book_id = $book_id
RETURN a, collect(DISTINCT {rel: ra, node: na}) AS left_context,
       b, collect(DISTINCT {rel: rb, node: nb}) AS right_context;
```

#### 社区摘要查询

```cypher
MATCH (e:Entity {book_id: $book_id})-[:IN_COMMUNITY]->(c:Community {book_id: $book_id})
WHERE e.canonical_name IN $entities
RETURN c.community_id AS community_id,
       c.title AS title,
       c.summary AS summary,
       c.representative_chunk_ids AS chunk_ids
ORDER BY c.entity_count DESC
LIMIT $limit;
```

### 7.5 GraphPathRankNode

目标：对图查询结果排序，避免把弱关系送进 LLM。

排序特征：

- 路径长度越短越好。
- 关系 confidence 越高越好。
- 证据 chunk 与 query 文本越相关越好。
- 来自多个章节重复支持的关系更可信。
- `contrasts_with`、`part_of`、`depends_on` 等强语义关系优先于 `related_to`。

简单分数：

```text
score = relation_confidence * 0.4
      + text_relevance * 0.3
      + relation_strength * 0.2
      + chapter_diversity * 0.1
      - path_length_penalty
```

### 7.6 EvidenceGroundingNode

目标：把图谱关系回链到原文证据。

处理：

- 根据 `evidence_chunk_id` 从 SQLite 或 Chunk Store 读取原文。
- 每条图谱关系生成一条 `GraphEvidence`。
- 如果找不到原文 chunk，该关系不能进入最终证据。

GraphEvidence：

```go
type GraphEvidence struct {
    EvidenceID string
    BookID string
    Subject string
    Predicate string
    Object string
    Description string
    Confidence float64
    EvidenceChunkID string
    EvidenceQuote string
    Chapter string
    Page int
}
```

### 7.7 GraphTextMergeNode

目标：把图谱证据和文本 RAG 证据统一输入给 LLM。

融合规则：

- 图谱关系提供结构。
- 文本 chunk 提供原文上下文。
- 同一个 `chunk_id` 的证据合并。
- 图谱证据没有原文 grounding 时降权或丢弃。
- 输出最多 10-12 条证据。

Prompt 中要区分：

```text
<graph_evidence>
G1: GraphRAG --improves--> Vector RAG
证据: chunk_12, 第 2 章, "图谱可以保留概念之间的上下游关系..."
</graph_evidence>

<text_evidence>
T1: chunk_13, 第 2 章, "GraphRAG 通常把向量召回的文本证据..."
</text_evidence>
```

## 8. MCP 工具设计

### 8.1 extract_book_graph

作用：对指定书籍构建或重建知识图谱。

输入：

```json
{
  "book_id": "book_xxx",
  "mode": "incremental",
  "batch_size": 4,
  "min_confidence": 0.65,
  "with_community": false
}
```

字段说明：

| 字段 | 说明 |
| --- | --- |
| `book_id` | 必填，目标书籍 |
| `mode` | `incremental` 或 `rebuild` |
| `batch_size` | 每批抽取 chunk 数 |
| `min_confidence` | 低于该值不写入主图 |
| `with_community` | 是否生成社区摘要 |

输出：

```json
{
  "book_id": "book_xxx",
  "status": "completed",
  "entity_count": 126,
  "relation_count": 284,
  "claim_count": 73,
  "skipped_low_confidence": 19,
  "failed_batches": 0,
  "duration_ms": 43821
}
```

### 8.2 query_entity_relation

作用：查询实体关系、路径、上下游。

输入：

```json
{
  "book_id": "book_xxx",
  "query": "GraphRAG 和向量 RAG 的关系是什么？",
  "entities": ["GraphRAG", "向量 RAG"],
  "query_type": "compare",
  "max_depth": 2,
  "top_k": 5
}
```

输出：

```json
{
  "book_id": "book_xxx",
  "query_type": "compare",
  "entities": ["GraphRAG", "向量 RAG"],
  "relations": [
    {
      "subject": "GraphRAG",
      "predicate": "improves",
      "object": "向量 RAG",
      "description": "GraphRAG 弥补纯向量检索对结构关系不敏感的问题",
      "confidence": 0.88,
      "citation": {
        "chunk_id": "chunk_002",
        "chapter": "第二章 图谱增强",
        "quote": "图谱可以保留概念之间的上下游关系、对比关系和推导路径"
      }
    }
  ],
  "answer": {
    "conclusion": "GraphRAG 不是替代向量 RAG，而是在概念关系和推导链路问题上增强它。",
    "citations": ["chunk_002"]
  }
}
```

### 8.3 search_book 中的 GraphRAG 自动分支

`search_book` 不要求用户显式知道 GraphRAG。Eino Graph 会根据意图自动决定：

```text
定义/定位问题 -> Text RAG
关系/对比/体系问题 -> Hybrid GraphRAG
全书主题问题 -> Global GraphRAG
```

## 9. Eino Graph 编排落地

### 9.1 离线构建 Graph

```go
type GraphBuildState struct {
    RequestID string
    BookID string
    Mode string
    BatchSize int
    MinConfidence float64
    WithCommunity bool

    Chunks []Chunk
    Batches []ChunkBatch
    Extracted []GraphExtraction
    Validated GraphValidationResult
    Stats GraphBuildStats
}
```

节点：

```text
ValidateGraphBuildInputNode
LoadBookChunksNode
CreateChunkBatchesNode
ExtractGraphBatchNode
RepairExtractionJSONNode
NormalizeEntitiesNode
NormalizeRelationsNode
ValidateEvidenceNode
WriteNeo4jNode
BuildCommunityNode
SummarizeCommunityNode
FormatGraphBuildResultNode
```

### 9.2 在线查询 Graph

```go
type GraphQueryState struct {
    RequestID string
    BookID string
    Query string
    Intent QueryIntent
    LinkedEntities []LinkedEntity
    QueryPlan GraphQueryPlan
    Paths []GraphPath
    GraphEvidence []GraphEvidence
    TextEvidence []Evidence
    MergedEvidence []Evidence
    Answer MCPAnswer
}
```

节点：

```text
GraphIntentNode
EntityLinkNode
GraphQueryPlanNode
Neo4jQueryNode
GraphPathRankNode
EvidenceGroundingNode
TextEvidenceSupplementNode
GraphTextMergeNode
PromptBuildNode
LLMAnswerNode
CitationVerifyNode
SelfCheckNode
FormatMCPResultNode
```

## 10. Go 接口设计

### 10.1 图谱抽取接口

```go
type GraphExtractor interface {
    Extract(ctx context.Context, batch ChunkBatch) (GraphExtraction, error)
}

type GraphExtraction struct {
    Entities []ExtractedEntity
    Relations []ExtractedRelation
    Claims []ExtractedClaim
}
```

### 10.2 图存储接口

```go
type GraphStore interface {
    UpsertBookGraph(ctx context.Context, graph BookGraph) (GraphWriteStats, error)
    LinkEntities(ctx context.Context, bookID string, query string, limit int) ([]LinkedEntity, error)
    QueryNeighborhood(ctx context.Context, req NeighborhoodQuery) ([]GraphPath, error)
    QueryPath(ctx context.Context, req PathQuery) ([]GraphPath, error)
    QueryCommunities(ctx context.Context, req CommunityQuery) ([]CommunityEvidence, error)
}
```

### 10.3 图谱 grounding 接口

```go
type GraphGrounder interface {
    Ground(ctx context.Context, bookID string, paths []GraphPath) ([]GraphEvidence, error)
}
```

## 11. 目录结构

建议新增：

```text
internal/
  graph/
    model.go
    extractor.go
    normalizer.go
    validator.go
    grounder.go
    planner.go
    ranker.go
  storage/
    neo4j.go
    graph_store.go
  agent/
    graph_build_workflow.go
    graph_query_workflow.go
    graph_prompts.go
docs/
  GRAPHRAG_DESIGN.md
```

## 12. 配置

```yaml
graph:
  enabled: true
  min_confidence: 0.65
  max_path_depth: 3
  max_paths: 8
  with_community: false
  extraction_batch_size: 4
  extraction_concurrency: 2

neo4j:
  enabled: true
  uri: bolt://localhost:7687
  username: neo4j
  password: password
  database: neo4j

ollama:
  graph_extract_model: qwen2.5:7b
  graph_answer_model: qwen2.5:7b
```

## 13. 实现路线

### Step 1：图模型与 Neo4j 基础设施

完成效果：

- Neo4j 能创建约束和索引。
- 能写入 Book、Chapter、Chunk、Entity、RELATES_TO。
- 所有数据带 `book_id`。

验收：

- 同名实体在不同书中不会合并。
- 删除一本书时能删除对应图数据。

### Step 2：离线三元组抽取

完成效果：

- `extract_book_graph` 能读取当前书籍 chunk。
- LLM 返回实体、关系、声明 JSON。
- 低置信度或无证据关系不会写入图。

验收：

- 对测试书籍能抽取出稳定实体和关系。
- 每条关系都有 `evidence_chunk_id`。

### Step 3：实体链接与关系查询

完成效果：

- `query_entity_relation` 能根据自然语言 query 找到实体。
- 支持邻域查询、路径查询、对比查询。

验收：

- 查询 “GraphRAG 和向量 RAG 的关系” 能返回关系和原文引用。

### Step 4：接入 search_book 自动分支

完成效果：

- `search_book` 自动识别关系/对比问题。
- 复杂问题走 Hybrid GraphRAG。
- 图谱不可用时降级文本 RAG。

验收：

- 普通定义问题不被图谱拖慢。
- 关系问题能返回图谱路径和文本证据。

### Step 5：社区摘要与全局问题

完成效果：

- 能回答“这本书的核心主题是什么”。
- 能输出全书方法论结构。

验收：

- 回答包含 community summary 和代表性原文引用。

## 14. 质量评估

### 抽取质量指标

| 指标 | 目标 |
| --- | --- |
| entity precision | 重点实体准确，不大量抽普通词 |
| relation precision | 关系有明确原文支持 |
| evidence coverage | 关系必须能回链 chunk |
| duplicate rate | 同义实体不过度重复 |

### 查询质量指标

| 指标 | 目标 |
| --- | --- |
| answer groundedness | 关键结论有引用 |
| path relevance | 图路径与问题相关 |
| fallback correctness | 图谱不可用时能降级 |
| latency | 在线图查询小于 500ms |

## 15. 测试用例

### 单元测试

- Entity normalize：`RAG`、`检索增强生成` 能合并。
- Relation normalize：自由关系能映射到标准 predicate。
- Evidence validate：伪造 quote 不通过。
- Query planner：对比问题生成 `COMPARE_ENTITIES`。

### 集成测试

- 抽取一本测试书并写入 Neo4j。
- 查询实体邻域只返回当前 `book_id`。
- 两实体路径查询最大深度生效。
- Neo4j 停止时 `search_book` 降级文本 RAG。

### 端到端测试

测试问题：

```text
GraphRAG 相比向量 RAG 解决了什么问题？
Self-RAG 和引用校验是什么关系？
这本书的 RAG 系统由哪些模块组成？
为什么多书籍知识库必须做 book_id 隔离？
```

期望：

- 返回图谱关系。
- 返回原文 citation。
- 不引入书外知识。
- trace 中能看到 GraphRAG 分支。

## 16. 风险与规避

| 风险 | 表现 | 规避 |
| --- | --- | --- |
| LLM 抽取幻觉 | 图里出现书中没有的关系 | evidence quote 校验 + confidence 阈值 |
| 实体重复 | RAG、检索增强生成分成多个实体 | alias + canonical normalize |
| 关系类型爆炸 | 谓词不可控 | predicate 枚举 + description 保留细节 |
| 图查询太慢 | 多跳路径过多 | 最大深度 2-3 + limit + index |
| 图谱回答无依据 | 只引用图边不引用原文 | 关系必须回链 chunk |
| MVP 复杂度失控 | 基础 RAG 迟迟跑不通 | GraphRAG 放阶段 2，不阻塞主链路 |

## 17. 面试讲解版本

可以这样讲：

> 我没有把 GraphRAG 做成简单的“抽三元组然后查 Neo4j”。这个项目里 GraphRAG 是一个离线索引和在线查询分离的增强链路。离线阶段从书籍 chunk 中抽取实体、关系和声明，并且每条边都绑定 evidence_chunk_id；在线阶段先做意图识别和实体链接，再按预定义查询计划查 Neo4j，最后把图谱关系回链到原文 chunk，与向量/BM25 证据融合后再交给 LLM。这样图谱负责结构推理，文本证据负责事实 grounding，Self-RAG 负责最后的幻觉检查。

核心亮点：

- 图谱不替代 RAG，而是增强关系型问题。
- 每条关系都有原文证据，避免“图谱幻觉”。
- LLM 不直接生成 Cypher，只生成查询计划。
- `book_id` 贯穿节点、边、查询、Prompt，保证多书隔离。
- 图谱不可用时自动降级文本 RAG，保证主链路稳定。

## 18. 参考

- [Microsoft GraphRAG 文档](https://microsoft.github.io/graphrag/)
- [Neo4j Cypher 约束文档](https://neo4j.com/docs/cypher-manual/current/schema/constraints/create-constraints/)
- [Neo4j Cypher 索引文档](https://neo4j.com/docs/cypher-manual/current/indexes/)
- [Neo4j Vector Index 文档](https://neo4j.com/docs/cypher-manual/current/indexes/semantic-indexes/vector-indexes/)
