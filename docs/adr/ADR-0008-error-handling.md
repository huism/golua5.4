# ADR-0008: 错误处理——Lua error 值为一等公民，panic/recover 仅作安全网

- **Status**: Accepted
- **Date**: 2026-12-12

## Context

主提示词 §12：「正确管理栈、帧、寄存器、Upvalue、协程、GC Root、
错误对象及宿主函数返回值。避免无限 Go 递归；支持深递归、栈溢出、
非法指令、无限循环中断、取消、嵌套 pcall、Native Panic 边界。
**不能把 panic/recover 当作全部 Lua 错误语义**。」
Lua 语义要点：error 值可以是 string/table/thread；`error(obj, level)`
的 level 语义；pcall/xpcall 捕获；traceback；元方法内错误；
`__close`/`__gc` 中的错误；协程间错误传播（resume 返回错误）；
memory/stack 溢出的特定错误消息。

候选方案：

1. Go error 贯穿 VM 内部：与 Lua「错误是值、可被捕获、可携带数据」
   语义冲突，多返回/yield 交互复杂。
2. panic/recover 作为唯一机制：违反 §12 明令；且 Go panic 无法表达
   level/traceback/错误值类型。
3. **混合**：Lua 层错误值 + 受控的 panic 通道（仅用于不可继续执行的
   内部异常，在保护边界统一转换）。

## Decision

采用**方案 3**：

- **Lua error 值**：`error(obj, level)` 的 obj 原样保留
  （string/table/thread）；VM 内部以 `luaError` 结构承载
  {value, level, traceback 帧}。
- **传播通道**：VM run loop 内错误以**显式控制流**传播
  （run loop 返回错误状态，不用 panic）；保护调用边界
  （pcall/xpcall/官方 API 的 protected call）负责捕获并恢复
  栈/帧到保护点。
- **panic 安全网**：仅两类情形允许 Go panic 穿透到保护边界：
  (a) 内部不变量被破坏（编程错误，转换后记录为内部错误并登记）；
  (b) native Go 函数 panic（§12 Native Panic 边界）——在保护边界
  recover，转换为 Lua error（消息含原生 panic 摘要），**不**让
  panic 穿越 API 边界进入 host。host 可通过 API 选项声明
  「panic 透传」策略（默认不透传）。
- **栈溢出**：显式栈/帧深度预算（ADR-0010），超限产生
  "stack overflow"/"C stack overflow" 类错误消息（与官方对齐并记录），
  而非 Go 栈真实溢出；Go 递归深度同样受预算约束（避免无限 Go 递归）。
- **无限循环中断/取消**：指令计数钩子 + `context.Context`
  （ADR-0010）；中断以 Lua error 形式注入。
- **traceback**：错误携带帧链快照；`debug.traceback` 语义实现；
  协程切换时帧链正确拼接。
- **元方法/关闭中的错误**：`__close`/`__gc`/元方法内错误按官方
  规则处理（pcall 保护、错误替换/追加规则），逐条测试。
- **错误消息格式**：与官方 5.4.9 对齐为高优先目标
  （`chunkname:line: message` 前缀规则），差异记录于
  compatibility/errors.md。

## Alternatives

- 纯 Go error：拒绝（语义冲突）。
- 纯 panic/recover：拒绝（§12 禁止；level/值类型无法表达）。
- 错误对象池 + 显式状态机全替换 panic：作为目标形态（本 ADR 即此），
  panic 仅存安全网角色。

## Consequences

- 正面：Lua 错误语义完整（值、level、traceback、跨协程、保护边界）；
  host 侧错误边界清晰（`*lua.Error`）。
- 负面：run loop 错误路径比 panic 方案繁琐；需要不变量测试
  确保无 panic 泄漏路径。
- 风险：native 函数 panic 的恢复后状态一致性（栈/帧回滚）——
  Phase 5/10 专项测试。

## Validation

- 单元测试：error 值类型（string/table/thread）、level 0/1、
  pcall/xpcall 嵌套、traceback 格式、协程错误传播。
- 差分测试：错误消息与官方 5.4.9 逐条对比（含行号前缀）。
- 栈溢出/深递归测试（预算触发，非 Go 崩溃）。
- native panic 恢复测试：API 边界无 panic 泄漏、状态可继续使用。
- fuzz：恶意脚本/字节码不产生未恢复 panic。