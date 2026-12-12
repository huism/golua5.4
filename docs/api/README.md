# API 文档（Go Embedding SDK）

> Phase 10 起随实现填充。本文档当前为结构占位，内容随代码落地。

## 计划结构

- `api/state.md`：State 生命周期（NewState/Close、所有权、
  并发策略、Close 后行为）。
- `api/values.md`：Value 类型与 Go 转换规则（含大整数、NUL 字符串、
  NaN/Inf、error 值类型）。
- `api/calling.md`：Go↔Lua 双向调用（Register、Call/PCall、多返回、
  vararg、userdata、Reference、Registry）。
- `api/limits.md`：资源预算与受限模式（ADR-0010 对应 API）。
- `api/errors.md`：错误类型（`*lua.Error` 等）、traceback、
  panic 边界策略。

兼容矩阵：`docs/compatibility/embedding.md`（Phase 10 起）。
示例：`examples/`（每个子目录可独立 `go run`，CI 验证）。