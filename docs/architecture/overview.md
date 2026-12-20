# 架构概览（Architecture Overview）

> 中文为主，保留英文术语。设计依据与备选方案见 `docs/adr/`。
> 本文随实现演进更新；重大调整须新增/修订 ADR。

## 1. 数据流

```text
Source (string/reader/file, text or binary chunk)
  → Lexer            internal/lexer      token 流（含行列位置）
  → Parser           internal/parser     AST（internal/ast 节点）
  → Semantic         internal/semantic   作用域/左值/常量与关闭变量限制
                                         （由 Parser 在官方检查点驱动，
                                          见 ADR-0011）
  → Compiler         internal/compiler   Lua 5.4 兼容 Prototype（internal/bytecode）
  → VM               internal/vm         寄存器 VM，显式 CallFrame
  → Runtime          internal/runtime    值/表/函数/协程/错误/traceback
  → Standard Library internal/stdlib/*   手册函数级兼容
  → Go Host API      lua/                高层 + 低层 Stack API（ADR-0006）
```

二进制路径：`load(data, "b")` / `string.dump` 经 internal/bytecode 的
Reader/Writer/Validator/Disassembler（ADR-0007）。

## 2. 包依赖规则（防循环依赖）

```text
cmd/* ──► lua（公开 API）
lua   ──► internal/{vm,runtime,stdlib,compiler,bytecode,...}
internal/stdlib ──► internal/{vm,runtime,value,table,...}
internal/vm     ──► internal/{value,table,bytecode,runtime(底层原语)}
internal/runtime──► internal/{value,table,gc}
internal/value  ──► （仅标准库；不得依赖上层）
internal/token  ──► （无依赖）
internal/lexer  ──► internal/token
internal/parser ──► internal/{token,ast,semantic}
internal/ast    ──► （无依赖）
internal/semantic ─► internal/ast
internal/compiler ─► internal/{ast,bytecode}
internal/bytecode ─► internal/token（仅指令枚举/助记符共享）
internal/loader  ──► internal/{lexer,parser,compiler,bytecode,runtime,value}
internal/gc     ──► （leaf：零内部依赖——GC 簿记/对象头均在本包）
```

规则：

- 底层包（token/ast/value/gc）不得 import 上层。
- `value`、`table`、`gc` 之间允许受控横向依赖，
  方向固定：`table → value`，`runtime → value/table/gc`。
- `vm` 是运行时核心，允许依赖 runtime 原语；stdlib 通过 `lua` 包
  或 runtime 注册函数接入，不得反向依赖 stdlib。
- 依赖调整记录（2026-12-13，VM-001）：`internal/vm` 增加对
  `internal/bytecode` 的依赖——执行需要完整 `*bytecode.Proto`
  （Code/K/P/MaxStacksize/NumParams），而 `runtime` 保持只依赖
  `{value,table,gc}`（经 `ProtoInfo` 接口面向 VM，避免
  runtime→bytecode 反向依赖）；`bytecode` 仅依赖 `token`，无环。
- 依赖记录修正（2026-12-20，PRJ-011）：`internal/memory` 占位清理
  （SEC 阶段 lmem 簿记已落 `internal/gc` Ledger，独立分配器包未落地）；
  协程/调试无独立包——逻辑分别位于 `vm`/`runtime`/`stdlib`；依赖图按
  生产代码实际导入核验（排除测试文件）同步，补 `loader` 行。
- CI 中 `go vet` + 定向测试守护依赖方向（新增 lint 任务登记于 TASKS）。

## 3. 核心对象模型

- **State**（`lua.State`）：一个独立 Lua 环境：全局环境、registry、
  协程链表、GC 状态、预算配置。多 State 可并行；单 State 单 goroutine
  所有权（ADR-0006）。
- **Value**（ADR-0002）：tagged struct，7 类基础类型，number 分
  int64/float64；堆对象经 `*Object`。
- **Table**（ADR-0003）：array part + hash part；键归一；弱表标记。
- **Closure/Prototype/Upvalue**：闭包 = Prototype + upvalue 链；
  open/closed upvalue 区分（栈引用 vs 值引用）。
- **Thread**：协程 = 独立 VM 上下文（ADR-0005）。
- **CallFrame**：基址 + 寄存器区 + PC + 闭包指针 + 返回目标。

## 4. 错误与边界

- Lua error 值一等公民；panic 仅作安全网（ADR-0008）。
- 平台差异集中于 internal/platform（ADR-0009）。
- 资源预算与沙箱边界（ADR-0010）；C 扩展加载为明确错误边界。

## 5. 测试分层

```text
tests/regression/    回归语料（bug 修复必附）
tests/integration/   端到端：Source→VM 真实程序
tests/conformance/   官方测试套件驱动（保留上游原始测试）
tests/differential/  vs 官方 5.4.9：stdout/stderr/exit/错误类别
tests/fuzz/          fuzz 语料与目标入口
tests/benchmark/     benchmark 套件
testdata/*           各阶段 golden/语料（lexer/parser/compiler/bytecode/
                     scripts/upstream 官方样本）
```

覆盖率目标与命令见 CLAUDE.md §7。