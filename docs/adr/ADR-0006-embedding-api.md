# ADR-0006: Go 嵌入 API——高层习惯化 API + 低层 Stack API 双层设计

- **Status**: Accepted（签名细节随 Phase 10 实现修订）
- **Date**: 2026-12-12

## Context

主提示词 §18：提供符合 Go 习惯且稳定的公开 API；示例形态
`lua.NewState()/Close/OpenLibs/DoString/Call`；支持选择性库加载、
LoadString/File/Reader、ProtectedCall、Global Get/Set、Stack Push/Pop、
Value Conversion、Go Function/Module、Userdata、Registry、Reference Handle、
Coroutine、Context Cancellation、指令/内存预算、Debug Hook；
Go 与 Lua 双向调用；多独立 State；Host 生命周期与错误边界；
明确并发安全、所有权、Value 生命周期、Root、Close 后行为、取消、
错误类型及转换规则。不要求 C ABI。

候选方案：

1. 仅低层 C 风格 Stack API 的 Go 直译：嵌入体验差，Go 用户需要
   手动管理索引栈。
2. 仅高层反射式 API：无法表达多返回、vararg、userdata 等 Lua 语义。
3. **双层**：低层 Stack API（忠实但 Go 化）+ 高层便捷 API（Call/DoString
   /类型转换），高层构建在低层之上。

## Decision

采用**方案 3：双层 API**：

- **低层**（`lua` 包）：`State` 对象暴露栈操作
  （`Push`/`Pop`/`Top`/`Get`/`Set`/`Insert`/`Remove`、类型检查
  `IsNil/IsNumber/...`、`Check*` 参数校验族），语义对应 C API 但
  以 Go 值（`lua.Value` 公开包装）交换，索引从 1 起兼容习惯。
- **高层**：`NewState/Close/OpenLibs/OpenBaseLibs/DoString/DoFile/
  LoadString/LoadFile/LoadReader/Call/PCall/Gets/Sets/Register/
  CreateRegistry...`；`Call(name, args...) ([]lua.Value, error)`
  风格；Go 函数注册为 Lua function（`L.Register("f", func(...)`)），
  支持多返回值与 error 传播。
- **Userdata**：`L.NewUserdata(goValue)` + metatable/`__gc` 注册；
  Go 值生命周期由 Lua GC（ADR-0004）管理，host 持有引用须用
  Reference（显式 Ref/Unref，Close 后 Ref 失效并明确报错）。
- **Registry / Reference**：`RegistryRef` 句柄类型；Close 后使用
  返回明确错误（不 panic）。
- **并发安全**：一个 `State` **不**支持多 goroutine 并发使用
  （文档明确：同一 State 的并发策略 = 单 goroutine 所有权，
  跨 goroutine 传递须显式 handoff）；多 State 可并行（每 State
  独立 GC/栈）。race 测试覆盖并行多 State。
- **Context Cancellation**：`WithContext(ctx)`；ctx 取消映射为
  VM 错误（指令预算/时间预算触发，ADR-0010），不强行杀 goroutine。
- **错误模型**：所有可失败 API 返回 `error`；Lua error 值
  （string/table/thread）包装为 `*lua.Error`（保留原值与 traceback）；
  Go panic 在保护边界被捕获并转换（ADR-0008），不穿透 API。
- **Close 后行为**：所有操作返回 `ErrStateClosed` 类明确错误；
  `defer L.Close()` 幂等。
- **Debug Hook**：`L.SetHook(...)` 对应 `debug.sethook` 语义
  （line/call/return/count hook），Phase 10 实现。

## Alternatives

- 单层 Stack API：拒绝（嵌入体验）。
- 反射自动绑定（struct 映射 table）：拒绝为默认（语义丢失：
  多返回、nil 歧义）；可作为 examples 中的可选模式记录。
- goroutine 隔离每个 State：不需要（State 本身非并发安全，
  由调用方保证）。

## Consequences

- 正面：Go 用户低门槛（高层）+ 精确控制（低层）；错误/所有权/
  生命周期规则书面化，可测试。
- 负面：双层维护成本；API 稳定性承诺需要文档与兼容矩阵
  （docs/compatibility/embedding.md）。
- 风险：高层 API 签名一旦发布难以变更 → Phase 10 前以 examples +
  文档评审收敛签名（本 ADR 为基准，签名修订须更新 ADR）。

## Validation

- examples/embedding、native_function、userdata、coroutine、sandbox
  全部可编译可运行（CI 验证）。
- API 行为测试：Close 后操作、Ref 失效、多 State 并行 race、
  ctx 取消、Go panic 穿透保护边界。
- 文档：docs/api/ 完整 GoDoc + 使用指南（中英）。