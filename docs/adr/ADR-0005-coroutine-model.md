# ADR-0005: 协程模型——显式 VM 状态挂起/恢复，而非 goroutine 替代

- **Status**: Accepted（TD-002：native 重入语义待 Phase 6 前细化）
- **Date**: 2026-12-12

## Context

主提示词 §14：完整实现 create/resume/yield/status/running/wrap/isyieldable/
close；状态 running/suspended/normal/dead；验证嵌套、多次切换、参数传递、
错误、资源关闭、to-be-closed、跨 yield 的 protected call、元方法 yield
和禁止 yield 的边界。**「优先显式 VM 状态；goroutine 不是 Lua Coroutine
的直接替代，采用时须 ADR 分析泄漏、取消、调用栈、根对象和关闭语义」**。

候选方案：

1. **goroutine + channel**（gopher-lua 风格）：每个协程一个 goroutine，
   yield/resume 通过 channel 同步。实现直观，但：goroutine 泄漏风险
   （死锁的协程无法被 Lua 层关闭）、取消语义与 Lua 无关、调用栈不可见、
   GC root 分散、与「显式帧/栈」VM 设计冲突、调试困难。
2. **显式 VM 状态机**：VM 的 run loop 可挂起——挂起时把全部执行状态
   （PC、寄存器栈、帧链、错误状态）保存在堆对象中，run loop 返回；
   resume 时从保存状态重启 loop。Go 调用栈只存在于当前活动协程。
3. 汇编 setjmp/longjmp 风格：Go 不可行（无对应原语，unsafe 禁区）。

## Decision

采用**方案 2：显式 VM 状态机**：

- 每个 `thread`（Lua coroutine 对象）持有独立 VM 上下文：
  独立寄存器栈、帧链、PC、open upvalue 链、to-be-closed 栈。
- 一个 State 同一时刻只有一个「活动协程上下文」在 Go 调用栈上运行；
  `resume` = 保存当前上下文指针 → 切换到目标协程上下文 → 重启 run loop；
  `yield` = 保存目标（调用方）上下文 → 切换回调用方 → run loop 返回。
- 状态机：`suspended`（可 resume）、`running`（正在执行）、
  `normal`（未启动）、`dead`（执行结束或错误终止）。
  `coroutine.running()` 返回当前活动 thread；`coroutine.close`
  对 suspended 协程执行 to-be-closed 展开（`__close`），dead/running
  语义按官方。
- **Native（Go）函数边界**：Go 函数在 VM run loop 内被调用；
  Go 函数内部若再调用 Lua（`L.Call`/回调），必须在**当前活动协程
  上下文**中重入 run loop（嵌套深度受栈预算限制）。Go 函数不得
  跨协程保存 Lua 栈引用后在另一协程使用（API 层校验并报错）。
  此语义为 TD-002 重点验证项。
- **跨 yield 的 protected call**：pcall/xpcall 在协程内 yield 时，
  保护状态随上下文保存/恢复；yield 穿透保护调用到 resume 点
  （官方行为：yield 只能穿透受保护调用边界——`pcall` 内可 yield，
  非保护边界报错 "attempt to yield across metamethod/C-call boundary"
  类语义，以官方消息为准）。
- **元方法 yield**：`__index` 等元方法内 yield 按官方规则允许/禁止，
  逐元方法记录（compatibility 矩阵）。
- **isyieldable/wrap**：`coroutine.isyieldable()` 报告当前是否处于
  可 yield 位置（resume 内、非 C 边界）；`coroutine.wrap` 返回函数式
  包装，错误处理语义按官方（wrap 内 error 传播为 resume 调用错误）。
- **关闭语义**：State Close 时未结束的协程标记 dead；挂起协程的
  对象由 GC（ADR-0004）处理，不泄漏 Go 资源。

## Alternatives

- goroutine 方案：拒绝为主模型。其泄漏/取消/根对象问题与 Lua 语义
  （协程是值对象、可被 close、错误可传播）不匹配。记录为已评估备选；
  若 Phase 6 实现遇不可解困难，须以新 ADR 重评并附泄漏/取消分析。
- 回调式（CPS）解释器：拒绝（与寄存器 VM 指令循环冲突，性能差）。

## Consequences

- 正面：协程是纯 Lua 层对象；关闭/错误/根语义集中可控；
  与寄存器 VM 帧结构自然契合；无 goroutine 泄漏。
- 负面：run loop 必须完全堆化状态（不能有依赖 Go 栈的隐式状态）；
  native 重入路径需要严格设计与测试（TD-002）。
- 风险：深层嵌套协程 + native 回调的组合爆炸 → Phase 6 专项测试矩阵
  （嵌套 resume、错误穿透、close 中再 error、yield 中 close 等）。

## Validation

- 状态机单元测试：normal/suspended/running/dead 全转换。
- 嵌套协程、多次切换、参数/多返回值传递。
- yield 穿透 pcall 边界；禁止 yield 位置报错消息差分。
- coroutine.close：to-be-closed 变量逆序关闭、关闭中再错误、
  dead/running 状态报错。
- 挂起协程持有对象在 GC cycle 中存活（与 ADR-0004 联合测试）。
- 差分测试：官方 coroutine.lua 测试 + 自写边界脚本。