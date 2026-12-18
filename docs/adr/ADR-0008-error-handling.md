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

## Implementation Note（Phase 3，internal/runtime，2026-12-13）

Decision 到实现的映射（setjmp/longjmp → Go 显式传播），代码为准：
`internal/runtime` 包文档含官方结构对照（lstate.c/ldo.c/ldebug.c 行号）。

- **错误载体**：`Error{Value value.Value}`（error.go）。`*Error` =
  Lua error 值（任意类型直通，identity 保持）；其余 Go error = Go 级
  失败（含 `ErrUnimplemented`），**永不**成为 Lua error 值。
- **传播通道**：`NativeFunc` 返回 `(nres int, err error)`；Call/Pcall/
  Raise/applyErrfunc 一律返回 `error` 接口。正常错误路径无 panic。
- **保护边界**：`Pcall`（pcall.go）镜像 luaD_pcall（ldo.c:976-995）：
  保存 top/帧链/ci/nCcalls，错误时全量恢复。protectedRun 的 recover
  将任何 Go panic 转为 `*Error{"internal error: <panic>"}`（安全网
  情形 (a)/(b)；该消息为 golua54 自有，官方无对应物）。
  **\*Error 透传约定（2026-12-18，KI-031 闭合 f822dfb）**：携带
  `*Error`（Lua 错误值在途）的 panic 原样穿透、对象不变——镜像官方
  `luaZ_fill` 内 `lua_call` 的 longjmp 至 protected parser
  （lbaselib.c:376 → ldo.c:1009-1052：reader 内 raise 以错误对象
  形式 unwind，而非被包装为 internal error）；字符串/其它 panic 仍
  转换（安全网语义不变）。errfunc 不由
  Pcall 管理（调用方经 SetErrfunc 显式设置——Phase 8 xpcall 形态）。
- **nCcalls 泄漏忠实性**：官方 longjmp 跳过 ccall 递减；golua54 错误
  路径同样不递减（可观测：TestCcallLeakObservedByBoundary），保护边界
  恢复。Go 级（非 *Error）失败递减。
- **栈溢出**：growStack/checkStack 复刻 ldo.c:268-300——超
  LUAI_MAXSTACK → "stack overflow" + 扩容至 ERRORSTACKSIZE（错误消息
  仍可构造），余量内可推入，再增长 → "error in error handling"。
  C 深度预算：checkCstack（lstate.c:170）==200 → "C stack overflow"、
  201..219 溢出处理窗口（不报错）、≥220 → "error in error handling"。
- **errfunc**：applyErrfunc 镜像 luaG_errormsg（ldebug.c:836）：推入
  处理器 + 错误对象 → Call(funcIdx, 1)；处理器错误直接传播（已经过
  errfunc 处理）；成功 → 处理器结果**替换**错误。恒错处理器递归受
  C 预算约束最终 "error in error handling"（p43 C 核实）。
- **装饰**：raiseRunError 仅在出错帧为 Lua 帧时加 "src:line: "（isLua
  规则 ldebug.c:848）；Where/chunkID 忠实移植（addInfo 的裸 "?" 形式
  不经 chunkid 处理——ldebug.c:827-828）。
- **未实现边界（显式报错，非伪装）**：Lua closure 执行
  （`ErrUnimplemented{"Lua closure execution"}`，Phase 4 VM 接线）、
  `__call` 元方法（tryfuncTM，Phase 5）、traceback 帧快照、
  context 取消注入。
- **已记录偏差**：保护边界从不收缩栈（luaD_shrinkstack ldo.c:990，
  KI-017）；CLI nCcalls 基线偏移观测（KI-016）；TCO 探针事实
  （KI-015，Phase 4 OP_TCALL 复核）。

Validation 状态（2026-12-13 实测）：单元测试 internal/runtime 98.5%
（含预算行走、errfunc 递归、panic 安全网、C 溢出阈值）；属性测试
48 种子 × 120 操作（影子模型 + 不变量 + 确定性）；差分 TestRuntime
Differential 33/33 行与官方 5.4.9 逐字节一致（含 p38/p43 golden 形态、
XPCALL 处理器替换、WHERE 决策表、STACKOVF 非尾递归装饰）。协程错误
传播与 traceback 格式属 Phase 5/6，届时补充验证。