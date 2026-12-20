# API 文档（Go Embedding SDK）

> 嵌入 API 使用指南（中文，保留英文术语——CLAUDE.md §8；英文译本在
> en/ 目录，文件名一一对应，DOC-005）。代码级
> GoDoc 在 `lua` 包：`lua/doc.go` 为总览（所有权/生命周期/索引口径/
> 错误模型/官方对照与登记偏差），各公开符号带口径注释。本目录指南面向
> 宿主作者，口径以 ADR-0006（含修订记录 R1-R3）与实现为准。

## 五文档

- [state.md](state.md)：State 生命周期——NewState/Options、所有权与
  并发策略、OpenLibs、Close 后行为二分、索引口径、运行线程视图。
- [values.md](values.md)：Value 类型与 Go 转换规则——精选包装、Type/
  TypeName 官方词表、lua_to* 链与失败默认值、Is* 逐函数口径、边界值
  （大整数/NUL/NaN/error 值类型）、Check* 族。
- [calling.md](calling.md)：Go↔Lua 双向调用——执行入口、多返回、
  全局元方法口径、GoFunc 契约、panic 边界、栈交换、Userdata、
  Registry/Reference、协程句柄、Hook。
- [limits.md](limits.md)：资源预算与受限模式——WithLimits 字段表、
  持续性分档、WithContext、WithCapabilities（SEC-003）、消息索引、
  CLI --sandbox、边界声明。
- [errors.md](errors.md)：错误模型——ErrStateClosed/OpError/TypeError/
  *Error、traceback 口径、错误通道映射、取消/预算 cause 链、不变量。

英文译本：en/ 下五文档按文件名一一对应
（state/values/calling/limits/errors）。

## 相关文档

- 兼容矩阵：`docs/compatibility/embedding.md`（官方 C API 对照与登记
  偏差汇总）。
- 安全/资源限制矩阵：`docs/compatibility/security.md`；
  [SECURITY.md](../../SECURITY.md)。
- 架构决策：[ADR-0006](../adr/ADR-0006-embedding-api.md)（嵌入 API，
  含 R1-R3 签名修订记录）、[ADR-0008](../adr/ADR-0008-error-handling.md)
  （错误处理）、[ADR-0010](../adr/ADR-0010-security-resource-limits.md)
  （资源限制）。

## 示例（每子目录可独立 `go run`，CI 验证）

```bash
go run ./examples/embedding        # 生命周期/执行/栈 API/错误边界/并行多 State
go run ./examples/native_function  # Register/NewFunction/多返回/vararg/错误通道
go run ./examples/userdata         # payload 往返/metatable/身份/登记拒绝
go run ./examples/coroutine        # Lua 侧管线 + Go 句柄/yield 契约/CloseThread
go run ./examples/sandbox          # 能力裁剪全类探针 + 预算（SEC-003）
go run ./examples/limits           # 资源预算全类探针 + 持续性/豁免口径（SEC-001/002）
go run ./examples/context          # WithContext 取消语义/轮询口径/协程挂起（API-003）
go run ./examples/hook             # SetHook 事件词表/Debug 视图/错误通道/继承
go run ./examples/loading          # LoadString·LoadFile·LoadReader/PCall/错误对象/dump 往返
```