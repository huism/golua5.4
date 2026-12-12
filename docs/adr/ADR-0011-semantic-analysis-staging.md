# ADR-0011: 语义分析分期——Parser 驱动 internal/semantic，换取 token 位置保真

- **Status**: Accepted
- **Date**: 2026-12-12

## Context

官方 lparser.c 把解析与语义检查交织在一起：作用域（enterblock/leaveblock）、
名字解析（searchvar → VLOCAL/VUPVAL/VGLOBAL）、只读检查（check_readonly）、
label/goto（checkrepeated/createlabel/newgotoentry/undefgoto）、关闭变量
（checktoclose）、局部变量上限（new_localvar → MAXVARS=200）都在解析过程中
执行，**错误行号取检查时刻的当前 token 行号**（luaK_semerror/luaX_syntaxerror
→ ls->linenumber）。

golua54 架构（docs/architecture/overview.md）把 Pipeline 分为
Parser（纯 AST）→ Semantic（internal/semantic，仅依赖 ast）→ Compiler。
若 Semantic 作为解析后的独立 AST 遍历 pass，则无法恢复"检查时刻当前 token"
的行号。2026-12-12 对官方 5.4.9 luac 的实测（docs/PROGRESS.md 验证记录）：

| 检查 | 官方错误行号 = | AST 可恢复？ |
|---|---|---|
| restassign check_readonly | 目标后随 `,`/`=` 的行（`x =\n  2` 报 `=` 行） | 否（AST 无 `=` 位置） |
| funcstat check_readonly | 函数体 `end` 之后 token 的行（单行 `function f() end` 也报尾换行后 EOF 行） | 否（FuncStmt.Pos 是 `function` 行，常规情形即差一行） |
| checkrepeated | 第二个 label 闭合 `::` 之后 token 的行 | 否 |
| undefgoto（"break outside loop"/"no visible label"） | 块/函数结束时 follow token 的行 | 否 |
| new_localvar MAXVARS | 第 201 个局部名之后 token 的行 | 否 |

funcstat 情形即使单行函数也系统性差一行（EOF 行号伪影），不是罕见边界。
纯 AST post-pass 用语句/构造 Pos 近似会在常见情形偏离官方行号，违反
"错误消息格式与官方对齐为高优先目标"（ADR-0008）与差分要求。

## Decision

语义分析实现于 **internal/semantic**，但由 **parser 在官方同一检查点驱动**：

- parser 在官方的检查点调用 analyzer（enterblock/leaveblock 对应的块进入/
  退出、局部声明、赋值目标只读检查、label 定义、goto 登记、`...` 门控、
  MAXVARS 检查），并传入**当前 token 位置**；analyzer 用该位置渲染错误，
  行号/Near 与官方精确一致。
- internal/semantic **仅依赖 internal/ast**（API 接收 AST 节点 + 显式位置，
  不 import token/lexer/parser）；新增依赖边 **parser ─► semantic**（无环：
  semantic 不 import parser）。
- parser 仍产生纯 AST；analyzer 持有作用域/label/goto/解析状态，并产出
  **解析表**（NameExpr → 局部槽位/upvalue/全局）供 compiler 使用。
- 错误消息、行号、Near 与官方 5.4.9 逐条对齐（PAR-007 差分验证
  Msg/Near/Line）；语义错误沿用官方 luaK_semerror（无 near）/
  luaX_syntaxerror（带 near）两族渲染规则（parser.Error 已实现）。

## Alternatives

1. **纯 AST post-pass + 近似位置**（语句/构造 Pos）：拒绝——多行语法与
   funcstat/EOF 情形系统性偏离官方行号（实测）。
2. **纯 AST post-pass + AST 记录"构造后随 token 位置"**：拒绝——需 5+ 类
   位置字段（每目标 after-pos、funcstat end-follow、label after、block
   follow、local after-name），把 parser 工件渗入 AST，且 post-pass 与
   parser 仍须保持调用序同步，复杂度不降反升。
3. **Parser 驱动（采用）**：保真精确、analyzer 结构镜像官方便于逐条核对、
   AST 保持干净；代价是 parser 新增 semantic 依赖与调用点。

## Consequences

- 正面：错误行号/Near 与官方精确一致；analyzer 与官方 lparser.c 检查点
  一一对应，核对与差分测试直接；AST 无 parser 工件字段。
- 负面：parser 在每个语句/表达式点调用 analyzer，调用点须与官方逐一核对；
  parser 包 diff 较大。
- 风险：parser 调用点与官方检查点的同步遗漏——以源码逐条核对 +
  PAR-007 差分（非法输入拒绝与官方一致）守护；解析表生命周期
  （单次解析、单次使用、不跨 chunk 复用）需在实现中明确。

## Validation

- 单元：analyzer API（作用域/遮蔽/生命周期、readonly、label 重复、
  goto 可见性、break outside loop、MAXVARS、repeat 条件作用域）。
- 集成：parse → semantic 错误 Msg/Near/Line 与官方探针语料精确匹配
  （/tmp/sem-probe 语料，2026-12-12 实测）。
- 差分（PAR-007）：vs 官方 5.4.9 luac 的 Msg/Near/Line 逐条对比。