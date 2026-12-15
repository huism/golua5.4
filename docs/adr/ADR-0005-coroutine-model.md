# ADR-0005: 协程模型——显式 VM 状态挂起/恢复，而非 goroutine 替代

- **Status**: Accepted（TD-002 native 重入语义已验证——Phase 6 COR-007，
  2026-12-15：CallNoYield 当前协程上下文重入三契约钉死，
  TestTD002NativeReentersLuaInCoroutineContext；跨协程 Go 栈引用校验
  → Phase 10 API 登记）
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
- **关闭语义**：State Close（官方 lua_close，GC-007 已落地）重定向主
  线程后拆毁全组——挂起协程的对象随 deletelist(allgc, mainthread) 一并
  释放（协程经 creator 的 Group 共享同一 allgc 链），不泄漏 Go 资源；
  物理回收 = Go GC（ADR-0004）。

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
  **已验证（COR-001..006 单元测试 + corpus p91-status-matrix——
  全位置观测：initial suspended/self running/main normal/
  co2 suspended→dead/error dead ×2）。**
- 嵌套协程、多次切换、参数/多返回值传递。
  **已验证（corpus p77-nest-chain 深链 + nCcalls 继承、p78
  overflow 预算、p79-pingpong 多切换、p80-yield-forms 值形态、
  p87-vararg/p88-tailcall/p89-forgen 交互）。**
- yield 穿透 pcall 边界；禁止 yield 位置报错消息差分。
  **已验证（corpus p81-pcall-yield 多层穿透、p82-isyieldable-matrix、
  p90-close-yy、p92-tm-yield-matrix 逐元方法记录——8/8 TM + __call
  均允许 yield；边界消息仅 ldo.c:910/912 两种，5.4.9 无
  "metamethod/C-call boundary"；TD-002 native 重入非 yieldable
  区域钉死于 TestTD002NativeReentersLuaInCoroutineContext）。**
- coroutine.close：to-be-closed 变量逆序关闭、关闭中再错误、
  dead/running 状态报错。
  **已验证（COR-005 电池 c01-c16/p1-p8/p4b + corpus p86-close-status
  /p90-close-yy；n09 dead-marking 装饰分歧修复后全链绿——
  TestDeadMarkingRaiseSiteCopySurvivesXmove）。**
- 挂起协程持有对象在 GC cycle 中存活（与 ADR-0004 联合测试）。
  **已验证（GC-001，2026-12-15）**：TestGCReachableSuspendedCoroutineSurvives（可达挂起协程栈 + openupval 链跨 cycle 存活——traversethread 栈臂 + openupvals 链臂，lgc.c:633-661）+ TestGCOpenUpvalueResurrection（g03 golden 镜像：逃逸闭包在 owner 协程被 collect 后仍读 "secret-value"——sweep onDead = luaE_freethread closeupval 镜像 + upvalue 臂内容标记）；与 ADR-0004 的 root 联合测试闭环。
  **GC-007 联合回归闭合（fb94a1d，2026-12-15）**：COR-007 遗留「挂起
  协程持有对象 GC 存活（验证项 5）」的另一半——**State Close 拆毁**：
  TestCloseStateFreesSuspendedCoroutine（协程持值经主栈 root，Collect
  后存活【验证项 5 本体复证】→ CloseState 后协程与持值均释放——组共享
  拆毁：协程经 creator 的 Group 链入同一 allgc，deletelist(allgc,
  mainthread) 一并释放）+ TestCloseStateOnCoroutineRedirectsToMain
  （协程句柄上 CloseState 重定向主线程，lua_close lstate.c:424-428
  镜像）；ADR-0004 Validation「挂起协程」项与「State Close」项自此
  联合闭合。
- 差分测试：官方 coroutine.lua 测试 + 自写边界脚本。
  **部分完成（2026-12-15，COR-007）：自写边界脚本电池 = 16 探针
  （n01-n15/n10b）+ corpus p77-p92 官方 golden 差分全 PASS；官方
  coroutine.lua 套件——独立运行官方二进制 exit 0 "OK"（C-API 段守卫），
  对 golua54 运行 BLOCKED 于 Phase 8/10 依赖（require'debug/T 框架/
  string.*/table.*/math.*），all.lua 全框架基线另需官方 C 测试库
  （main.lua:67 lib2-v2 缺）——诚实 SKIP/UNSUPPORTED 分类登记于
  TASKS COR-007，全套件差分随 Phase 8/10 回归。**