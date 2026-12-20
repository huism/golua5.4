# 07 — Lua Standalone（独立运行形态：lua 与 luac）

> 对应官方 Lua 5.4 手册第七部分 "7 – Lua Standalone"。golua54 的
> 独立形态为两个 CLI：`lua`（cmd/lua/main.go，官方 lua.c 的
> verbatim port）与 `luac`（cmd/luac/main.go，官方 luac.c 的
> verbatim port）。
> 依据（提取 2026-12-20）：cmd/lua/main.go（754 行）、
> cmd/luac/main.go（339 行）——usage 块逐字对照官方
> lua.c/luac.c；CLI-001..003 任务记录；testdata/scripts/programs/
> 语料与 tests/differential/programs_diff_test.go 电池。

## 7.1 lua — 脚本执行与交互解释

- **定位**：官方 lua.c 的逐字移植。pmain 流程镜像官方：
  collectargs → usage/version → LUA_NOENV → openlibs → arg 表 →
  GC restart+generation → LUA_INIT → 脚本/REPL（main.go 头部
  移植说明；`createargtable` 镜像 lua.c:180-190）。
- **选项集**（usage 块逐字官方，main.go:327-339）：
  - `-e stat`——执行字符串 'stat'
  - `-i`——执行 'script' 后进入交互模式
  - `-l mod` / `-l g=mod`——require 库 'mod' 入全局 'mod'/'g'
  - `-v`——显示版本信息
  - `-E`——忽略环境变量
  - `-W`——开启警告
  - `--`——停止选项处理
  - `-`——停止选项处理并执行 stdin
- **golua54 特有扩展**：`--sandbox`（SEC-003 能力裁剪——
  main.go:226 `hasSandbox = 32`，注释明示 "not official"；:252-253
  与 `--` 同臂解析）。口径：[SECURITY.md](../../SECURITY.md)、
  [limits.md](../api/limits.md)、
  [security.md](../compatibility/security.md)。
- **版本横幅（注册差异）**：官方打印 LUA_COPYRIGHT（lua.c:168-170）；
  golua54 打印自身身份行（`golua54VersionBanner`，-v 与交互模式
  横幅——上游版权非我方可打印；KNOWN_ISSUES CLI-001）。
- **环境变量**：LUA_NOENV（-E；main.go:160 registry 置位）与
  LUA_INIT（main.go:178 错误路径）处理镜像官方。
- **shebang**：首行 `#!` 跳过口径镜像 loader（main.go:560 注释）。
- **退出码与 stdio**：脚本错误/异常的 stdout/stderr/exit 口径与
  官方字节一致——CLI-003 差分验证（含 stdin 执行 `lua -`）。
- **REPL**：交互模式（官方口径；`-i` 与无脚本形态）。

## 7.2 luac — 字节码编译器

- **定位**：官方 luac.c 的逐字移植；Lua 源码 → Lua 5.4 字节码
  （[ADR-0007](../adr/ADR-0007-bytecode-format.md) 格式；产物与
  官方 luac 互操作经 CLI-003 字节级验证）。
- **选项集**（usage 镜像官方 luac.c:54-72，main.go:195-213）：
  - `-l`——list（反汇编 listing；`-l -l` 完整 listing——经
    bytecode.Dump，BC-002 对 luaU_dump 的移植，strip-aware）
  - `-o name`——输出文件（缺省 OUTPUT = PROGNAME ".out"，
    luac.c:32 口径——main.go:65-67）
  - `-p`——parse only（仅解析，无产出，rc 0）
  - `-s`——strip 调试信息
  - `-v`——版本信息
  - `--`——停止选项处理；`-`——stdin
- **多文件**：combine 为单一产物（CLI-003 验证：产物 + listing
  与官方一致）。
- **反汇编器纪律**：常量注释逐字输出——含 `%` 的常量不按格式串
  渲染（CMP-010 修复；回归 TestPercentConstantComments golden
  钉住 `"%d\|%x\|%%"` 形态）。

## 7.3 验证记录（CLI-003，2026-12-20）

- **语料**：testdata/scripts/programs/ p01–p12 十二个真实程序
  （fizzbuzz/闭包/metatable OO/字符串/表/协程/错误/goto/
  const·close/数值语义/JSON 往返/生命游戏）。确定性跨实现安全
  约定（测试文件头部登记）：无 pairs 序依赖、无 os 时间/环境、
  无 math.random、无超越函数与浮点 `^`（libm 分歧）、无 `#`
  空洞、sort 全序、ASCII、无 chunkname 依赖输出。
- **差分电池**：tests/differential/programs_diff_test.go 六组
  命令效果：执行（文件 + stdin）stdout/stderr/exit 字节一致 /
  listing（`-l` 与 `-l -l`，地址归一）/ 产物（`-o` 字节一致 +
  `-s` strip 一致 + re-dump 同一 + 产物执行往返 == 源执行）/
  `-p` 仅解析 / 多文件 combine——80/80 子测试 PASS（对官方
  5.4.9 参考构建）。
- **衍生修复**：CMP-009（行归属 = 被消费 token 词法完成行）与
  CMP-010（常量注释格式串渲染）——18 探针指令级 pc:line:opcode
  MATCH + 错误输出字节一致（第 03 章 §3.1）。

## 7.4 相关入口

- Go 嵌入示例：examples/（九族，API-005）→ 第 04/05 章。
- 构建与本地命令：[development/workflow.md](../development/workflow.md)、
  [ci-local.md](../development/ci-local.md)。