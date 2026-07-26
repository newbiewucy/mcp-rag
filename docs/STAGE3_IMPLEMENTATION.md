# 阶段 3 实现说明

阶段 3 的目标是把 `search_book` 从普通函数链路升级为 Eino Agent Graph 编排。当前阶段已接入真实 Eino `compose.Graph`，并把基础 RAG 拆成确定性节点；LLM/Ollama 生成保留到阶段 4。

## 已完成内容

- 新增 `internal/agent` 模块。
- 引入 Eino：`github.com/cloudwego/eino`。
- 使用 Eino `compose.NewGraph`、`AddLambdaNode`、`AddEdge`、`Compile`、`Invoke` 编排搜索流程。
- 定义显式 `SearchState`：
  - `request_id`
  - `book_id`
  - `query`
  - `top_k`
  - `docs`
  - `evidence`
  - `prompts`
  - `answer`
  - `self_check`
  - `trace`
- `search_book` 已改为通过 Agent Graph 执行。
- 新增 Prompt 构建节点，为阶段 4 LLM 生成做准备。
- 新增 CitationVerify 节点，确定性校验引用必须来自当前证据。
- 新增 SelfCheck 节点：
  - 有证据但无 citation，标记高风险。
  - 无证据时只能安全拒答。
  - 引用不属于当前 book/evidence 时标记失败。
- 新增节点级 trace，返回每个节点的耗时、状态和摘要。

## 当前 Graph

```text
START
  -> input_normalize
  -> book_resolve
  -> retrieval
  -> prompt_build
  -> answer_generate
  -> citation_verify
  -> self_check
  -> format_result
  -> END
```

节点说明：

| 节点 | 职责 |
| --- | --- |
| `input_normalize` | 清理 query、限制 top_k、创建 request_id |
| `book_resolve` | 解析并校验 book_id，加载书籍元数据 |
| `retrieval` | 在当前书籍 chunk 中执行 BM25 |
| `prompt_build` | 构造受控 RAG Prompt |
| `answer_generate` | 当前阶段生成抽取式答案 |
| `citation_verify` | 确认 citation 来自当前 evidence |
| `self_check` | 执行确定性 Self-RAG 自检 |
| `format_result` | 补全 trace 总耗时 |

## search_book 输出变化

`search_book` 保持阶段 2 的结构，并新增 `self_check` 和更完整的 `trace`。

```json
{
  "status": "ok",
  "message": "book searched through agent graph",
  "data": {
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
      "graph_name": "book_rag_stage3",
      "source": "bm25",
      "top_k": 5,
      "retrieved_count": 2,
      "duration_ms": 12,
      "nodes": [
        {"name": "input_normalize", "status": "ok", "duration_ms": 0},
        {"name": "retrieval", "status": "ok", "duration_ms": 1, "summary": "2 hits"}
      ]
    }
  }
}
```

## 设计取舍

- 当前采用确定性 Graph，而不是开放式 Agent，保证书籍问答可复现、可测试。
- LLM 生成没有在阶段 3 强行接入，避免 Ollama 本地模型成为基础测试阻塞点。
- `answer_generate` 是可替换节点，阶段 4 会替换为 Ollama ChatModel 节点。
- Self-RAG 当前是确定性校验，阶段 4 会增加 LLM 语义自检。
- MCP 层只转发参数并返回 Graph 输出，业务逻辑集中在 `internal/agent`。

## 验收方式

```powershell
$env:GOCACHE="$PWD\\.gocache"
go test ./...
go build ./cmd/mcp-rag
```

测试覆盖：

- Eino Graph 编译和运行。
- 完整 Graph trace。
- 有证据时 citation 和 SelfCheck 通过。
- 无证据时安全拒答并通过 SelfCheck。
- MCP 端到端 `load_book -> search_book` 仍可用。

## 下一阶段

阶段 4 接入 Ollama：

- 新增 `internal/llm`。
- 将 `answer_generate` 替换为 LLM 节点。
- 将 `self_check` 扩展为 LLM 语义自检。
- 保留当前确定性 CitationVerify 作为第一层防线。
