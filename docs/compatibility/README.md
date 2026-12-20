# 兼容矩阵索引与审计记录

> 长期规则见 CLAUDE.md；本文件是 docs/compatibility/ 的索引与
> DOC-001 审计记录（2026-12-19）。差异登记唯一权威 =
> docs/KNOWN_ISSUES.md（KI 全文 + 探针证据）；各矩阵为特性状态与
> 登记指向面，不复制登记全文。

## 矩阵索引（12 文件）

| 文件 | 域 | 覆盖形态 |
|---|---|---|
| language.md | 语言特性全集（词法/语法/编译器/VM/table/元方法/协程/GC/字节码/CLI/嵌入）+ 登记偏差索引 | 语言/VM/编译器域 + 标准库 10 模块阶段日志（行 25） |
| base.md | base 库 23 名 | 独立矩阵 |
| io.md | io 库 | 独立矩阵 |
| os.md | os 库 | 独立矩阵 |
| package.md | package 库（require/loadlib 边界/pump 几何） | 独立矩阵 |
| debug.md | debug 库 | 独立矩阵 |
| gc-memory.md | GC/内存统计口径（TD-005 + KI-017） | 独立矩阵（口径面） |
| platform.md | 平台差异（数据模型/矩阵外目标/CI 策略/已知平台边界指向） | 独立矩阵（含 CLI 宿主形态族指向） |
| security.md | 安全/资源限制（SEC-001..003 预算与能力面 + 边界声明） | 独立矩阵 |
| embedding.md | 嵌入 API（官方 C API 对照面 + 未公开表面登记） | 独立矩阵 |
| upstream.md | 参考实现核验记录（URL/SHA256/构建参数） | 核验记录（非差异矩阵） |
| official-tests.md | 官方测试套件一致性记录（运行约定/最新结果/逐文件分析/已知预期登记索引） | 一致性记录（非差异矩阵；CONF-001，2026-12-20） |

## 覆盖面图（标准库 10 模块）

- 五库有独立矩阵：base / io / os / package / debug。
- string / table / math / coroutine / utf8 无独立矩阵——由
  language.md 行 25 «标准库 10 模块» 阶段日志 + 逐库电池
  （golden/差分/裸态单元/覆盖门）承载；语言域偏差（table 语义、
  pattern 引擎、数值语义等）归 language.md «登记偏差索引»。
- coroutine 的 C API 对照面 → embedding.md «Userdata / Registry /
  协程 / Hook»。
- math 浮点保真族（KI-010/KI-029）→ language.md 索引 + 登记。

## DOC-001 审计记录（2026-12-19）

**方法**：KI 登记（KNOWN_ISSUES.md 45 条）↔ 兼容矩阵逐项对照 +
引用真实性核验（KI 编号/commit 哈希/被引文件/ADR 编号存在性）+
SECURITY.md 声称逐项核对（对照实现面）+ 覆盖面检查（11 矩阵 +
10 库模块归属）+ CLI 差异矩阵必要性评估。

### 核验结果（无悬挂引用）

- KI 编号 45 条全部存在（KI-001..KI-045 无缺号）。
- 矩阵/登记/SECURITY.md 所引 7 位 hex 字符串 73 个：70 个经
  `git cat-file -e` 核实为真实 commit；余 3 个为纯数值
  （MaxStack=1000000 槽数、utf8 字节长 1310720/2097152）——
  零悬挂哈希引用。
- 被引文件全部存在：cmd/luac/main.go、cmd/lua/main.go、
  internal/vm/exec_varinfo_test.go、internal/runtime/pcall.go、
  cmd/lua/sandbox.go、examples/sandbox/main.go。
- ADR-0010（docs/adr/ADR-0010-security-resource-limits.md）存在；
  SECURITY.md 引用面（compatibility/security.md、examples/sandbox、
  tests/fuzz、.github/workflows/fuzz.yml、make fuzz）全部实体存在。

### SECURITY.md 声称核对（与实现逐项一致）

- Scope 资源限制十项 ↔ lua/limits.go Limits 十字段逐项：
  InstructionBudget / MaxStackSlots / MaxCCalls / MaxCoroutines /
  MemoryBudget / MaxStringLen / MaxTableNodes / MaxChunkSize /
  MaxParseDepth / PatternBudget；「execution time (via
  context.Context)」= WithContext 取消 + 指令计数对（limits.go
  InstructionBudget 注释同口径）。
- 能力裁剪 ↔ lua/capabilities.go：DisabledLibs / DisabledFuncs /
  AllowProcessSpawn / DisableEnvRead / FileRoots 字段齐备；三消息
  词表（"capability disabled: <lib>"、"capability disabled:
  <lib>.<function>"、"file access outside capability roots"）与
  豁免面（io.tmpfile/os.tmpname、loadfile/dofile stdin 臂）一致。
- CLI `--sandbox` ↔ cmd/lua/main.go hasSandbox 臂 +
  cmd/lua/sandbox.go 存在；usage 块官方逐字（KI-044 域）。
- Fuzzing 节 ↔ FZ-001 十靶逐项映射（312cdcb，声称与实况一致）。
- 边界声明（沙箱/内存/C 边界）↔ KI-001/KI-002 登记一致；KI-002
  归属本次补入 security.md «边界声明»。

### 归属补齐（本次落地，13 项）

- language.md 新增 «登记偏差索引»：KI-007/009/010/012/013/018/
  019/022/024/026（10 项，语言/VM/编译器域，一句话归属 + 登记指向）。
- security.md «边界声明»：KI-002（沙箱/内存边界）。
- embedding.md «边界声明»：KI-006（解析深度基线，嵌入族；同族
  KI-016 指向 platform.md）。
- gc-memory.md：KI-017（保护边界从不收缩栈——内存策略非行为）。
- platform.md «已知平台边界（登记指向）»：KI-045（CLI luac 宿主
  形态）+ KI-016（C 栈基线偏移）+ CLI 无独立矩阵评估结论。

### 仅登记分类（无需矩阵归属，理由记录）

- KI-003（限制，历史注记——早期阶段注记；CLI 占位已由 CLI-001/002
  替换，指向 KI-044/KI-045）。
- KI-015（探针事实——官方行为事实影响测试设计，非偏差）。
- KI-023 / KI-025（已解决历史——Phase 5 闭合，无需矩阵叙事面）。

### CLI 差异矩阵必要性评估

结论：**不建独立 cli.md**。理由：

1. CLI 偏差为宿主形态（横幅/选项处理/exit 码/TTY 探针/输入通道），
   非特性级兼容面——登记全文（KI-044/KI-045 各五项）+
   cmd/*/main.go 头注同源 + 差分/金板电池 BANNER 归一已构成完整
   证据链，独立矩阵将复制登记而无特性状态信息增量。
2. platform.md «已知平台边界（登记指向）» 即宿主形态登记的指向面：
   KI-044(3)（既有）+ KI-045/KI-016（本次补入）全部归位。
3. 宿主形态核实用途（横幅/exit 码/选项拒绝）由差分电池承载
   （tests/differential cli_* 族），非矩阵职责。

归属确认：KI-044 → platform.md（既有）+ main.go 头注；KI-045 →
platform.md（本次新增）+ main.go 头注；KI-016 → platform.md
（本次新增）+ language.md 索引指针。

### 45-KI 归属总表

| KI | 类型 | 矩阵归属 |
|---|---|---|
| KI-001 | 边界 | base/debug/embedding/io/language/os/package/security（8 矩阵，既有） |
| KI-002 | 边界 | security.md 边界声明（本次新增） |
| KI-003 | 限制（历史） | 仅登记 |
| KI-004 | 偏差 | language.md（既有） |
| KI-005 | 保真说明 | language.md（既有） |
| KI-006 | 偏差 | embedding.md 边界声明（本次新增） |
| KI-007 | 偏差 | language.md 索引（本次新增） |
| KI-008 | 偏差 | language.md（既有） |
| KI-009 | 偏差 | language.md 索引（本次新增） |
| KI-010 | 偏差 | language.md 索引（本次新增；KI-029 同族既有） |
| KI-011 | 偏差 | language/io/os（既有） |
| KI-012 | 偏差 | language.md 索引（本次新增） |
| KI-013 | 偏差 | language.md 索引（本次新增） |
| KI-014 | 偏差（闭合） | security.md 历史引用（既有） |
| KI-015 | 探针事实 | 仅登记（非偏差） |
| KI-016 | 偏差 | platform.md 已知平台边界（本次新增） |
| KI-017 | 偏差 | gc-memory.md（本次新增） |
| KI-018 | 偏差 | language.md 索引（本次新增） |
| KI-019 | 偏差 | language.md 索引（本次新增） |
| KI-020 | 已解决 | language.md 历史引用（既有） |
| KI-021 | 偏差 | security.md（既有） |
| KI-022 | 偏差 | language.md 索引（本次新增） |
| KI-023 | 已解决 | 仅登记（历史） |
| KI-024 | 偏差 | language.md 索引（本次新增） |
| KI-025 | 已解决 | 仅登记（历史） |
| KI-026 | 偏差 | language.md 索引（本次新增；package.md 交叉引用既有） |
| KI-027 | 偏差（闭合） | language.md 历史引用（既有） |
| KI-028 | 偏差（部分闭合） | base/debug/io/language/os/package（6 矩阵）——VM-010 处置 2026-12-20：(1)(2)(4) 闭合；残余 (3)（双注册过程非确定性，golua54 取确定选择）与 (6)（无名寄存器 Lua 帧拓扑）；新登记 KI-052（参数检查求值序） |
| KI-029 | 偏差（闭合） | language.md 引用（既有；KI-010 同族） |
| KI-030 | 偏差（闭合） | language.md + debug.md（既有） |
| KI-031 | 偏差（闭合） | language.md + package.md（既有） |
| KI-032 | 偏差（闭合） | language.md + package.md（既有） |
| KI-033 | 偏差 | io/language/os（既有） |
| KI-034 | 偏差 | io/language/os（既有） |
| KI-035 | 偏差 | io/language/os（既有） |
| KI-036 | 偏差 | os/language（既有） |
| KI-037 | 偏差 | os/language（既有） |
| KI-038 | 偏差 | os/language（既有） |
| KI-039 | 偏差 | os/language（既有） |
| KI-040 | 偏差 | debug/language（既有） |
| KI-041 | 偏差 | debug/language（既有） |
| KI-042 | 偏差 | debug/language（既有） |
| KI-043 | 偏差 | language.md（既有） |
| KI-044 | 偏差 | platform.md（既有 KI-044(3)）+ main.go 头注；CLI 族 bullet 本次新增 |
| KI-045 | 偏差 | platform.md 已知平台边界（本次新增）+ main.go 头注 |

### 增补归属（KI-046..052，KI-046..051 登记 2026-12-19；KI-052 登记 2026-12-20）

| KI | 类型 | 矩阵归属 |
|---|---|---|
| KI-046 | 偏差 | gc-memory.md（«字符串创建计费»节既有引用——stdlib 余站接线 = GC-010） |
| KI-047 | 偏差 | gc-memory.md（TD-005 表项 3 既有引用——interning 共享节省缺席 → count 偏高） |
| KI-048 | 偏差 | gc-memory.md（TD-005 表项 7 调查增补既有引用）+ official-tests.md §5.6（gc.lua:201 dosteps pacing 薄窗） |
| KI-049 | 偏差 | gc-memory.md（TD-005 表项 7 调查增补既有引用）+ official-tests.md §5.6（gc.lua:487 残差容差） |
| KI-050 | 偏差 | language.md 登记偏差索引（2026-12-20 新增行——interning 属语言/值表示域）+ official-tests.md §5.7（%p 可观测面） |
| KI-051 | 偏差（边界模型） | 仅登记——official-tests.md §5.1（heavy.lua SKIP 分析承载）；内存边界族指向 security.md KI-002（ADR-0004/ADR-0010 同族）。security.md 不新增行：KI-051 为分配失败错误模型偏差，非能力裁剪边界 |
| KI-052 | 偏差 | 仅登记——KNOWN_ISSUES（VM-010 探针 2026-12-20：单表达式多检查点参数求值序，gcc x86-64 右到左 vs Go 左到右）+ package.md KI-028(5) 行交叉引用 |

### 更新规则

- 新 KI 登记时：在本总表加行（类型 + 矩阵归属或仅登记分类理由）。
- 新矩阵文件时：在索引表加行 + 覆盖面图更新。
- 归属变化（矩阵结构调整）时：总表与指向面同步更新，不留悬挂指向。