# ADR-0010: 安全与资源限制——可选受限模式，明确沙箱边界

- **Status**: Accepted
- **Date**: 2026-12-12

## Context

主提示词 §20：可选受限模式支持指令、执行时间、Context、栈、帧、
协程数、Lua 管理内存、字符串长度、Table 容量、解析深度、Pattern
复杂度、Chunk 大小限制；可限制 io/os/debug/package、模块、文件系统、
进程和环境变量；**区分默认兼容模式与受限模式**；Lua 管理内存不等于
Go 进程硬限制；严格隔离需要独立进程和 OS 级保护；
**不得宣传禁用几个库就是完整沙箱**。§3：原生 C 动态扩展加载是
明确边界，不能伪造成功。

## Decision

- **双模式**：
  - **默认兼容模式**：行为与官方 Lua 对齐，不施加额外限制
    （除内部安全上限：栈深度、递归深度等防崩溃预算，消息与官方对齐）。
  - **受限模式**（`lua.NewState(lua.WithLimits(...))` / CLI `--sandbox`
    类选项，命名 Phase 10 定）：启用下列预算与能力裁剪。
- **预算项**（每项可独立配置，超限产生明确 Lua error）：
  | 预算 | 机制 |
  |---|---|
  | 指令数 | VM 分派计数 + 钩子（可配置中断回调） |
  | 执行时间 | `context.Context` deadline + 指令计数协作取消 |
  | 栈/帧深度 | VM 栈上限、帧链深度（防 Go 递归溢出） |
  | 协程数 | State 级活动协程计数 |
  | Lua 管理内存 | 分配计数（ADR-0004 统计口径），超限 error |
  | 字符串长度 | 单字符串/累计上限 |
  | Table 容量 | 单表节点上限、扩容上限 |
  | 解析深度 | Lexer/Parser 嵌套深度（长字符串、表达式、块） |
  | Pattern 复杂度 | 匹配步数/回溯预算（string.match/gsub/find） |
  | Chunk 大小 | 源码/字节码长度上限 |
- **能力裁剪**（受限模式）：`io`/`os`/`debug`/`package` 可整体禁用或
  按函数粒度禁用；文件系统路径白名单/根 jail；进程启动（os.execute/
  io.popen）默认禁用；环境变量读取可禁用。每项裁剪在
  compatibility/security.md 登记。
- **明确边界声明**（写入 README/SECURITY/文档）：
  - 禁用部分库 ≠ 完整沙箱；
  - Lua 管理内存 ≠ Go 进程硬内存限制（Go 运行时自身开销不受控）；
  - 严格隔离 = 独立进程 + OS 级保护（seccomp/namespace/容器/资源组），
    golua54 提供进程内预算，不提供 OS 隔离原语；
  - **C 扩展加载**：`package.loadlib`/C 共享对象一律返回明确错误
    （"C extension loading is not supported in pure-Go golua54" 类消息，
    记录于 compatibility/package.md），绝不伪造成功、绝不模拟。
- **不可信输入安全**（与预算分离的固有要求）：Lexer/Parser/字节码
  解码/Pattern/UTF-8 对任意输入不得 panic/越界/无界分配/死循环
  （fuzz 验证，ADR-0007/0008）；「安全验证不等于允许任意不可信代码
  安全运行」——预算才是运行隔离手段。
- **Go 函数边界**：native 函数不受 Lua 预算约束的部分显式记录
  （Go 侧自身资源由 host 管理）；`context` 取消贯穿 native 调用契约。

## Alternatives

- 默认全限制：拒绝（破坏兼容性目标）。
- 无限制模式：拒绝（§20 要求可选受限模式）。
- 进程级沙箱内置：拒绝（超出范围；文档指引 host 自行进程隔离）。
- WASM 编译目标：不在当前范围（记录为未来可能扩展，需新 ADR）。

## Consequences

- 正面：受限模式可测试、可文档化；边界诚实。
- 负面：预算机制侵入 VM/Parser/stdlib 各热点（计数器/检查点），
  需要性能回归验证（默认模式开销须接近零：预算关闭时无分支或
  可忽略分支）。
- 风险：预算语义与官方错误消息差异 → 逐条记录于兼容矩阵。

## Validation

- 每预算项单元测试：触发/不触发/边界值/错误消息。
- 受限模式集成测试：恶意脚本（无限循环、深递归、大分配、
  深嵌套 pattern、巨字符串）在预算内终止并报错。
- fuzz + 预算：不产生未恢复 panic、无界分配。
- 文档审查：README/SECURITY/docs 无「完整沙箱」类夸大表述。
- 性能回归：默认模式 benchmark 对比预算开启模式（Phase 12 记录）。