# 阶段 2 实现说明

阶段 2 的目标是完成基础 RAG 检索闭环：用户可以通过 `search_book` 对指定书籍提问，系统返回带原文引用的抽取式答案。当前阶段不接入 LLM，先用 BM25 建立稳定、可解释、可测试的检索基线。

## 已完成内容

- 新增 `internal/retrieval` 模块。
- 实现 Go 原生 BM25：
  - 英文按词切分。
  - 中文按 bigram 切分。
  - 默认 `top_k=5`，最大 `top_k=20`。
- 定义统一证据结构 `Evidence`：
  - `chunk_id`
  - `book_id`
  - `chapter`
  - `text`
  - `score`
  - `source`
- 实现抽取式答案构造：
  - 有证据时返回 conclusion、reasoning、citations。
  - 无证据时明确拒绝生成事实性结论。
- 扩展 JSON store：
  - 提供 `RetrievalDocuments(book_id)`。
  - 检索前先解析 `book_id`，确保不会跨书读取 chunk。
- `search_book` 已从占位工具升级为真实检索工具。

## 工具行为

### search_book

输入：

```json
{
  "book_id": "book_xxx",
  "query": "知识图谱适合解决什么问题？",
  "top_k": 5
}
```

输出：

```json
{
  "status": "ok",
  "message": "book searched",
  "data": {
    "book_id": "book_xxx",
    "answer": {
      "conclusion": "基于当前书籍中检索到的 1 段原文...",
      "reasoning": [
        "先按当前 book_id 读取该书 chunk，确保不会跨书检索。",
        "使用 BM25 关键词相关性排序，保留章节和 chunk_id 作为引用。",
        "无引用时不输出确定性结论，避免基础阶段产生无依据回答。"
      ],
      "citations": [
        {
          "chunk_id": "chunk_xxx",
          "book_id": "book_xxx",
          "chapter": "第二章 图谱",
          "text": "知识图谱适合表达实体关系。",
          "score": 1.23,
          "source": "bm25"
        }
      ]
    },
    "trace": {
      "source": "bm25",
      "top_k": 5,
      "retrieved_count": 1
    }
  }
}
```

## 当前限制

- 当前是抽取式答案，不做 LLM 综合生成。
- 当前只有 BM25，向量检索、RRF 融合和 reranker 在后续阶段接入。
- 当前 Self-RAG 以“无引用不回答”的硬约束体现，语义自检在阶段 3 接入 Eino + LLM。

## 设计取舍

- BM25 保留为长期基线，即使接入 Milvus 后也不删除。
- 检索层不依赖 JSON store，未来替换 SQLite/Milvus 时只需要更换数据读取适配器。
- `search_book` 先返回可核验 citation，保证后续 LLM 生成有可靠 grounding。

## 验收方式

```powershell
$env:GOCACHE="$PWD\\.gocache"
go test ./...
```

测试覆盖：

- 中文 BM25 检索。
- 英文 BM25 检索。
- 无证据安全降级。
- 多书 chunk 隔离。
- MCP 端到端 `load_book -> search_book`。
- MCP 端到端无证据拒答。
