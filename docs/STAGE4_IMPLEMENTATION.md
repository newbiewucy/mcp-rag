# 阶段 4 实现说明：远程 LLM API

阶段 4 将 `LLMAnswerNode` 从固定抽取式回答升级为远程 LLM API 生成。项目不要求安装或运行本地模型，同时保留无 API 配置时的离线降级能力。阶段 3 的条件分支和修复环保持不变。

## 已完成内容

- 新增 `internal/llm` 模块和可替换的 `llm.Client` 接口。
- 支持两种协议：
  - `openai_responses`：OpenAI Responses API，路径为 `/v1/responses`。
  - `openai_compatible`：兼容 Chat Completions 的服务，路径为 `/chat/completions`。
- 支持 Bearer API Key、请求超时、最大输出 token 和有限重试。
- `llm_answer` 在有证据且 API 已启用时调用 LLM。
- 模型必须输出 `conclusion`、`reasoning` 和 `citation_ids` JSON。
- `citation_ids` 会映射回当前检索证据；未知 ID 会被确定性引用校验拦截。
- 引用校验通过后，可使用第二次 API 调用执行语义 Self-RAG。
- API 未配置时保留 Stage 3 抽取式回答；API 已配置但调用失败时返回 `LLM_UNAVAILABLE`。
- API 返回非法 JSON 或非法自检结果时返回 `LLM_INVALID_OUTPUT`。
- Trace 新增 `generation_mode` 和 `model`。

## 当前 Graph

完整条件图见 [阶段 3 实现说明](STAGE3_IMPLEMENTATION.md)。阶段 4 作用于其中的受控生成和自检节点：

```text
EvidenceFilter
  -> PromptBuild
  -> LLMAnswer              # API 或 extractive fallback
  -> CitationVerify         # 确定性校验
  -> SelfCheck              # 可选 API 语义自检
  -> passed / RepairRoute / SafeFallback
```

## OpenAI Responses API 配置

```powershell
$env:MCP_RAG_LLM_API_KEY="your-api-key"
$env:MCP_RAG_LLM_PROVIDER="openai_responses"
$env:MCP_RAG_LLM_BASE_URL="https://api.openai.com/v1"
$env:MCP_RAG_LLM_MODEL="gpt-5.4-mini"
$env:MCP_RAG_LLM_SELF_CHECK="true"
go run ./cmd/mcp-rag
```

## OpenAI 兼容服务配置

不同服务的 Base URL 和模型名由服务商决定：

```powershell
$env:MCP_RAG_LLM_API_KEY="your-api-key"
$env:MCP_RAG_LLM_PROVIDER="openai_compatible"
$env:MCP_RAG_LLM_BASE_URL="https://provider.example/v1"
$env:MCP_RAG_LLM_MODEL="provider-model-name"
go run ./cmd/mcp-rag
```

## 完整环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `MCP_RAG_LLM_ENABLED` | 有 API Key 时为 `true` | 是否启用远程生成 |
| `MCP_RAG_LLM_PROVIDER` | `openai_responses` | API 协议 |
| `MCP_RAG_LLM_BASE_URL` | `https://api.openai.com/v1` | API 根地址 |
| `MCP_RAG_LLM_API_KEY` | 空 | Bearer API Key，不得提交到仓库 |
| `MCP_RAG_LLM_MODEL` | `gpt-5.4-mini` | 模型 ID |
| `MCP_RAG_LLM_TIMEOUT_SECONDS` | `30` | 单次 HTTP 超时 |
| `MCP_RAG_LLM_MAX_EVIDENCE_CHARS` | `12000` | 进入 Prompt 的证据字符预算 |
| `MCP_RAG_LLM_MAX_OUTPUT_TOKENS` | `1200` | 答案最大输出 token |
| `MCP_RAG_LLM_MAX_RETRIES` | `1` | 429、5xx 和临时网络错误重试次数 |
| `MCP_RAG_LLM_SELF_CHECK` | `true` | 是否执行第二次语义自检 |

## 安全边界

- API Key 只从环境变量读取，不写日志和持久化文件。
- 模型只能看到当前 `book_id` 检索出的证据。
- 没有证据时不会调用 API，直接安全拒答。
- 模型声明的 citation 必须属于本次 evidence。
- 401、403 等客户端错误不重试；429、5xx 和临时网络错误按配置有限重试。

## 验收

测试使用 `httptest.Server` 和内存 Fake LLM，不消耗真实 API 配额：

```powershell
go test ./...
go vet ./...
go build ./cmd/mcp-rag
```

覆盖 Responses API 请求、兼容 Chat API、重试、结构化生成、语义自检、伪造 citation 拦截和离线降级。
