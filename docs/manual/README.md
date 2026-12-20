# golua54 手册 — 参照官方 Lua 5.4 文档结构整理

> **定位**：本目录是 golua54 的实现手册，参照官方 Lua 5.4 手册的九部分
> 结构（lua.org/manual/5.4/，TOC 于 2026-12-20 经两次逐字核验）组织。
> 语言基准为 **Lua 5.4.9**（核验记录：[compatibility/upstream.md](../compatibility/upstream.md)）。
> 语言语义以官方手册为权威——本手册不复制官方全文，而是记录 golua54 的
> **实际实现面、Go 嵌入视角与注册差异**，每节指向对应官章节。
> 中文优先、保留英文术语（CLAUDE.md §8）；英文译本在 en/ 目录，按文件名
> 一一对应（DOC-005）。
>
> **纪律**（沿 compatibility/README.md 口径）：差异登记唯一权威 =
> [KNOWN_ISSUES.md](../KNOWN_ISSUES.md)；本手册只指向、不复制登记全文。
> 所有「实现面」表述以代码或测试为据；未经核验的标记 UNVERIFIED，
> 不编造结果。

## 章节索引（官方九部分 ↔ 本手册）

| 官方手册部分 | 本手册 | English | 主要依据 / 指向文档 |
|---|---|---|---|
| 1 – Introduction | [01-introduction.md](01-introduction.md) | [en/](en/01-introduction.md) | 根 README（Goals/边界）、[ROADMAP](../ROADMAP.md)、[upstream.md](../compatibility/upstream.md) |
| 2 – Basic Concepts | [02-basic-concepts.md](02-basic-concepts.md) | [en/](en/02-basic-concepts.md) | ADR-0002/0003/0004/0005/0008/0012、[api/values.md](../api/values.md)、[gc-memory.md](../compatibility/gc-memory.md) |
| 3 – The Language | [03-the-language.md](03-the-language.md) | [en/](en/03-the-language.md) | [language.md](../compatibility/language.md)、[opcodes.md](../specifications/opcodes.md)、internal/{lexer,parser,compiler,vm} |
| 4 – The Application Program Interface | [04-api.md](04-api.md) | [en/](en/04-api.md) | `lua/doc.go`、[api/](../api/README.md) 五文档、ADR-0006/0010、[embedding.md](../compatibility/embedding.md) |
| 5 – The Auxiliary Library | [05-auxiliary-library.md](05-auxiliary-library.md) | [en/](en/05-auxiliary-library.md) | `lua/{library,ref,value,userdata}.go`、ADR-0006 |
| 6 – The Standard Libraries | [06-standard-libraries.md](06-standard-libraries.md) | [en/](en/06-standard-libraries.md) | internal/stdlib/ 十库、compatibility 五库矩阵 + language.md stdlib 行 |
| 7 – Lua Standalone | [07-lua-standalone.md](07-lua-standalone.md) | [en/](en/07-lua-standalone.md) | cmd/lua、cmd/luac、CLI-001..003 记录、examples/ |
| 8 – Incompatibilities with the Previous Version | [08-incompatibilities.md](08-incompatibilities.md) | [en/](en/08-incompatibilities.md) | [KNOWN_ISSUES.md](../KNOWN_ISSUES.md)（52 条）、[compatibility/README.md](../compatibility/README.md) 归属表 |
| 9 – The Complete Syntax of Lua | [09-complete-syntax.md](09-complete-syntax.md) | [en/](en/09-complete-syntax.md) | internal/parser/{parser,stat,expr}.go、grammar_test.go |

## 阅读顺序

- **使用者 /  newcomers**：01 → 03（语言）→ 07（运行 lua/luac）。
- **嵌入开发者**：04 → 05 → 06 → 02（运行时语义背景）。
- **兼容性审计者**：08 → compatibility/ 十二矩阵 → KNOWN_ISSUES。
- **编译器 / VM 开发者**：03 → [opcodes.md](../specifications/opcodes.md) →
  [architecture/overview.md](../architecture/overview.md) → adr/ 十二篇。
- **英文读者**：按相同顺序读 en/ 下对应章节（文件名一一对应）。

## 口径约定

- 状态术语沿用兼容矩阵图例（见 language.md «更新规则»）；本手册不设
  新状态符号。
- 章节编号与官方 TOC 小节一一对应（如本手册 03 §3.4.8 ↔ 官方
  "3.4.8 – Operator Precedence"）；golua54 有边界或差异之处在小节内
  以「实现面 / 注册差异」明示并指向归宿。
- 函数表与导出面从代码逐项提取（各库 open*Regs 表、`lua` 包导出符号）；
  每章头部标注提取日期与代码锚点。
- 代码标识符与 API 名保持英文原文；叙述中文（英文译本：en/，DOC-005）。

## 与官方站点文档的关系

官方站点（lua.org/docs.html）导航分为：Reference manual / Technical
documentation / Papers / Books。本手册只对应 **Reference manual（5.4）**
部分；books、papers、FAQ、wiki 等不是项目文档，不复制。官方手册版权
属 Lua.org, PUC-Rio；本手册为原创工作——结构参照官方 TOC，文字为中文
改写，语法章为 Lua 5.4 语言的实现向重述（非官方文本复制）。