# 01 — Introduction（简介）

> 对应官方 Lua 5.4 手册第一部分 "1 – Introduction"。
> 依据（提取 2026-12-20）：根 README.md / README.zh-CN.md（Goals /
> non-goals / License 各节）、[upstream.md](../compatibility/upstream.md)
> （基准核验记录）、[ROADMAP.md](../ROADMAP.md)。

## 1.1 Lua 是什么（官方定位）

Lua 是一款富有表现力、高效、轻量、可嵌入的脚本语言。它支持过程式
编程、面向对象编程、函数式编程、数据驱动编程与数据描述。Lua 将简单的
过程式语法与基于关联数组和可扩展语义的强大数据描述构件结合在一起。
Lua 动态类型，通过解释寄存器式虚拟机（register-based virtual machine）
字节码运行，并带有自动内存管理（垃圾回收），适合配置、脚本与快速原型。

（以上为官方手册 §1 要义的中文改写；Lua 语言语义以官方手册为权威。
Lua 由 PUC-Rio（巴西里约热内卢天主大学）于 1993 年起创造，历史细节
见官方手册与 lua.org。）

## 1.2 golua54：纯 Go 的 Lua 5.4 实现

golua54 用**纯 Go**（`CGO_ENABLED=0`）实现一个**可运行、可维护、可
扩展、可嵌入**的 Lua 5.4——不是教学解释器，不是语言子集：

- **基准**：Lua **5.4.9**——已核实存在于 lua.org 官方 FTP；核验记录
  （URL / SHA256 / 构建参数）见
  [upstream.md](../compatibility/upstream.md)。参考优先级：官方手册 >
  固定版本官方源码 > 官方测试套件 > 官方缺陷记录。
- **完整管线**：Source → Lexer → Tokens → Parser → AST → Semantic
  Analysis → Compiler → Lua 5.4 Bytecode → Register VM → Runtime →
  Standard Libraries / Go Host API。
- **覆盖面**：寄存器 VM（非 tree-walking）、显式 tagged `Value`（无
  unsafe）、array+hash 混合 `Table`、closure/upvalue、协程（显式 VM
  状态挂起/恢复）、增量 + 分代双模式 GC、标准库 10 模块全集、字节码
  互操作（dump/undump/反汇编）、Go 嵌入 SDK、`lua`/`luac` CLI 与 REPL、
  调试接口、资源限制与能力裁剪。
- **平台**：Linux/macOS/Windows × amd64/arm64 六目标；不使用 `unsafe`
  （除非经评估批准并记录 ADR）；不依赖 Go runtime 私有接口。
- **架构概要**：见
  [architecture/overview.md](../architecture/overview.md) 与
  [adr/](../adr/)（ADR-0001..0012 十项决策全覆盖）。

## 1.3 明确边界（non-goals）

以下边界是设计的一部分，不得夸大表述（根 README "Explicit non-goals /
boundaries"；[KNOWN_ISSUES.md](../KNOWN_ISSUES.md) «设计边界» 节）：

- **不追求 Lua C ABI 二进制兼容。** 原生 C 动态扩展加载
  （`package.loadlib` / C 共享对象）是硬边界：返回明确、有文档的
  错误，绝不伪造成功（实现锚点 `internal/stdlib/package/package.go`；
  对照面 [package.md](../compatibility/package.md)）。
- **Go 原生嵌入不需要 C ABI**：提供高层 Go API 加低层栈 API
  （本手册第 04 章；[docs/api/](../api/README.md)；
  [ADR-0006](../adr/ADR-0006-embedding-api.md)）。
- **「禁用几个库」不等于完整沙箱**：可选的资源限制与能力裁剪模式
  （SEC-001/002/003，含 CLI `--sandbox`）单独成文
  （[SECURITY.md](../../SECURITY.md)、
  [ADR-0010](../adr/ADR-0010-security-resource-limits.md)、
  [security.md](../compatibility/security.md)）。
- **兼容目标 ≠ 兼容宣称**：全部差异逐项登记——
  [KNOWN_ISSUES.md](../KNOWN_ISSUES.md)（52 条）+
  [compatibility/](../compatibility/README.md)（12 矩阵）；汇总见本
  手册第 08 章。

## 1.4 文档地图

| 域 | 入口 |
|---|---|
| 本手册（官方结构实现手册） | [README.md](README.md)（索引） |
| 架构概要与数据流 | [architecture/overview.md](../architecture/overview.md) |
| 架构决策记录（12 篇 ADR） | [adr/](../adr/) |
| 兼容矩阵（12）与审计记录 | [compatibility/README.md](../compatibility/README.md) |
| Go 嵌入 API 指南（5 篇）+ GoDoc | [api/README.md](../api/README.md)、`lua/doc.go` |
| 操作码规范 | [specifications/opcodes.md](../specifications/opcodes.md) |
| 开发流程 / 本地 CI / 性能 | [development/workflow.md](../development/workflow.md) 等 |
| 动态进度 / 任务 / 已知问题 | PROGRESS.md、TASKS.md、KNOWN_ISSUES.md |

## 1.5 许可证

本项目以 **MIT** 许可发布（见 [LICENSE](../../LICENSE)）；上游 Lua
参考资料 © 1994-2026 Lua.org, PUC-Rio，依 Lua license——见
[THIRD_PARTY_NOTICES.md](../../THIRD_PARTY_NOTICES.md)。官方手册文本
版权归 Lua.org；本手册为原创中文改写，参照官方目录结构但不复制官方
文本。