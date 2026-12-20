# 用户指南（User Guide）

> golua54 面向用户的文档，参照 Go 项目文档风格整理：任务导向、示例先行、
> 简洁实用。中英双版按文件名一一对应（中文优先，CLAUDE.md §8）。
> 本指南回答「怎么做」；逐字参考见下文«范围与深入阅读»。

## 话题

| 话题 | 中文 | English | 可运行示例 |
|---|---|---|---|
| 入门 | [zh-CN/getting-started.md](zh-CN/getting-started.md) | [en/getting-started.md](en/getting-started.md) | — |
| 嵌入解释器 | [zh-CN/embedding.md](zh-CN/embedding.md) | [en/embedding.md](en/embedding.md) | examples/embedding |
| Go ↔ Lua 交互 | [zh-CN/interop.md](zh-CN/interop.md) | [en/interop.md](en/interop.md) | examples/native_function、examples/userdata |
| 协程 | [zh-CN/coroutines.md](zh-CN/coroutines.md) | [en/coroutines.md](en/coroutines.md) | examples/coroutine |
| 资源限制与安全 | [zh-CN/safety.md](zh-CN/safety.md) | [en/safety.md](en/safety.md) | examples/sandbox、limits、context |
| 工具与调试 | [zh-CN/tools-debugging.md](zh-CN/tools-debugging.md) | [en/tools-debugging.md](en/tools-debugging.md) | examples/hook、loading |

## 范围与深入阅读

本指南只覆盖任务导向的使用入口；更深入的参考另有去处：

- **实现手册**（参照官方 Lua 5.4 文档结构整理，九章；中文 + 英文译本
  en/）：[../manual/](../manual/README.md)
- **Go 嵌入 API 详解**（五文档；中文 + 英文译本 en/）：
  [../api/](../api/README.md)
- **兼容矩阵与已知问题**：[../compatibility/](../compatibility/README.md)、
  [../KNOWN_ISSUES.md](../KNOWN_ISSUES.md)
- **GoDoc**：`lua/doc.go` 包总览与 `lua/` 各文件注释
- **可运行示例**（九族，CI go run 自验证）：
  [../../examples/](../../examples/README.md)

## 示例纪律

本指南所有代码片段均有已验证来源：README Quick start 实测片段（独立
运行核验）、九族示例（115 探针、0 偏差）、Limits/Capabilities 字段口径
取自 `lua/limits.go` 与 `lua/capabilities.go` 字段注释、公开 API 签名
对 `lua/` 包逐项 grep 核验。不虚构 API、不写未实现表面。

## English

The English tree mirrors the Chinese one file by file — start with
[en/getting-started.md](en/getting-started.md). The reference manual and
the API guides also carry English trees under `docs/manual/en/` and
`docs/api/en/` (indexed from their Chinese READMEs).