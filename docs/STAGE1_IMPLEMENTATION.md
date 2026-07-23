# 阶段 1 实现说明

阶段 1 的目标是完成书籍导入与章节感知分块。当前实现保持依赖轻量，先用本地 JSON 存储验证 ingest 主链路，后续阶段再替换为 SQLite、Milvus 和 Eino Graph。

## 已完成内容

- 新增 `internal/ingest` 模块。
- 实现 `BookLoader` 接口和 `FileLoader`。
- 支持格式：
  - TXT
  - Markdown / MD
  - EPUB
- PDF 暂不启用，返回清晰错误，后续作为独立适配器接入。
- 实现章节识别：
  - Markdown `#`、`##`、`###` 标题。
  - 中文 `第 x 章/节/篇/回`。
  - 英文 `Chapter N`。
- 实现章节优先分块：
  - 默认块大小 900 字符。
  - 默认 overlap 120 字符。
  - chunk 携带 `book_id`、`chapter_id`、`chapter_title`、`index`、`token_size`。
- 扩展 JSON metadata store：
  - `books`
  - `chapters`
  - `chunks`
- `load_book` 已从占位工具升级为真实导入工具。
- `get_chapter` 已支持按章节标题读取原文。
- `list_books` 返回书籍章节数、chunk 数和状态。

## 工具行为

### load_book

输入：

```json
{
  "path": "C:\\books\\demo.md",
  "title": "Demo Book",
  "force_reindex": false
}
```

输出：

```json
{
  "status": "ok",
  "message": "book indexed",
  "data": {
    "book_id": "book_xxx",
    "title": "Demo Book",
    "format": "md",
    "chapter_count": 3,
    "chunk_count": 12,
    "status": "indexed"
  }
}
```

重复导入同一路径和标题时会拒绝覆盖；传入 `force_reindex=true` 可重建。

### get_chapter

输入：

```json
{
  "book_id": "book_xxx",
  "chapter": "第一章 起点"
}
```

输出包含章节正文和该章节关联的 `chunk_ids`。

## 当前限制

- EPUB 解析采用标准库 zip + HTML 文本抽取，足够支撑 MVP，但不是排版级解析。
- PDF 未接入，避免阶段一被解析质量拖慢。
- JSON store 是阶段性实现；正式工程版会替换为 SQLite。
- `search_book` 仍属于阶段 2，不在本阶段实现。

## 验收方式

```powershell
$env:GOCACHE="$PWD\\.gocache"
go test ./...
```

测试覆盖：

- 章节识别。
- 分块元数据。
- 长段落 overlap 分块。
- JSON store 写入、读取、单书默认解析。
- 多书时要求显式 `book_id`。
- MCP 端到端 `load_book -> get_chapter`。
