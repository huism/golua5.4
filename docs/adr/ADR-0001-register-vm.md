# ADR-0001: 采用寄存器 VM 而非 Tree-Walking 或栈式 VM

- **Status**: Accepted（Phase 0 确立；实现于 Phase 4–5 期间验证修订）
- **Date**: 2026-12-12

## Context

主提示词 §5 规定核心架构为 `Compiler -> Lua 5.4 Bytecode -> Register VM -> Runtime`，
并明确「采用寄存器 VM，不采用简单 AST Tree-Walking 作为最终运行时」。
Lua 5.4 官方实现本身即寄存器 VM（lopcodes.h/lvm.h），其字节码格式、
调试语义（局部变量作用域）、性能特征都围绕寄存器栈组织。

候选方案：

1. **Tree-walking**：直接解释 AST。实现快，但无法产出/消费 Lua 5.4 字节码，
   调试语义（line info、局部变量生命周期）与官方差异大，性能差，
   且与「字节码互操作」目标冲突。
2. **栈式 VM**（如 Lua 5.0 风格）：操作数显式压栈/弹栈。与 5.4 字节码
   不兼容，迁移成本高。
3. **寄存器 VM**：与官方一致。

## Decision

采用**寄存器 VM**：

- 编译产物为 Lua 5.4 兼容的 Prototype（指令 + 常量 + 原型树）。
- VM 以显式 `CallFrame`（基址 + 寄存器数组 + PC）执行指令；
  寄存器栈为 Go 切片上的连续区块，帧间以基址偏移隔离。
- 指令分派使用 Go `switch`（编译期跳转表由编译器优化），
  不使用 reflect 或代码生成（保持纯 Go 可维护性；若后续 profiling
  证明需要，再以性能 ADR 修订）。
- Opcode 全集从固定官方源码 `src/lopcodes.h`、`src/lvm.c` 建立清单，
  每条指令有：定义、参数编码、编解码、执行、边界检查、测试、兼容记录
  （登记于 docs/specifications/）。
- 允许适合 Go 的内部结构（如帧对象化、指令内嵌参数），
  但不得破坏 Lua 可观察语义（栈行为、多返回、尾调用、错误展开）。

## Alternatives

- Tree-walking：拒绝（见 Context）。保留为「快速原型」选项被明确否决，
  避免双实现漂移。
- 栈式 VM：拒绝（与 5.4 字节码/调试语义不兼容）。
- Goroutine-per-frame：拒绝（Go 栈不可移植控制，帧生命周期与 GC root
  管理复杂化）。

## Consequences

- 正面：与官方字节码/调试语义天然对齐；Phase 9 双向互操作可行；
  寄存器操作数减少栈操作指令，执行路径短。
- 负面：Compiler 复杂度上升（寄存器分配、upvalue 解析、跳转回填）；
  需要严格的帧/栈不变量测试。
- 风险：Go switch 分派性能未知 → Phase 12 benchmark 验证，不预先承诺。

## Validation

- 逐 opcode 单元测试（编码/解码/执行/边界）。
- 端到端集成测试：真实 Lua 程序（官方测试套件 + 自写用例）。
- 差分测试：同一脚本在官方 5.4.9 与 golua54 输出一致。
- Benchmark：函数调用、尾调用、算术、table 读写吞吐记录。