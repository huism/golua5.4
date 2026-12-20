# v1.0 最终验收审计记录（FIN-003）

- **日期**：2026-12-20
- **任务**：FIN-003——§7 覆盖率门逐项复核 + compatibility 矩阵完整性 +
  KI/TD 归属零悬挂复核 + SECURITY.md 声称逐项核对（DOC-001 方法复用）
  + ROADMAP 里程碑状态核对。
- **方法**：DOC-001 方法复用（compatibility/README «DOC-001 审计记录»：
  登记 ↔ 矩阵对照 + 引用真实性 + 声称核对 + 覆盖面检查）；覆盖率测量
  按 TD-004 纪律（`-count=1` + `scripts/cover-union.py` union 去重 +
  self/cross 位置数核对）。全部命令实际执行，无推算值。

## A. §7 覆盖率门逐项复核

测量（2026-12-20，go1.25.6，AMD Ryzen 7 9800X3D / WSL2）：

- **union 口径（门判定口径——TD-004/COR-008 先例）**：
  `go test -count=1 -coverpkg=./internal/... ./... -coverprofile=...`
  → `cover-union.py` 解析。**UNION total = 13,219/14,225 = 92.9%**。
  全测试套 28 包 ok / 0 FAIL。
- **TD-004 完整性核对**：vm.go 唯一位置数 cross 23 = self 23 ✓
  （无缓存污染）；union 跑全程 `-count=1` ✓。
- **self 口径（参考）**：`go test -coverprofile ./...`（token/value 为
  缓存命中——源码相同，位置有效）。

### 门达标表（union 口径判定；self 参考列）

| §7 门 | 目标 | 包 | union | self | 判定 |
|---|---|---|---|---|---|
| 全局 | ≥85% | internal 全体 | **92.9%**（13219/14225） | 82.4%（全仓，见口径注） | ✅ 达标 |
| Lexer/Parser | ≥95% | internal/lexer | **98.4%** | 98.4% | ✅ |
| | | internal/parser | **97.2%** | 97.0% | ✅ |
| | | （参考：token 100.0% / ast 100.0%） | | | |
| Compiler/VM | ≥90% | internal/compiler | **94.1%** | 92.5% | ✅ |
| | | internal/vm | **89.5%**（1467/1640） | 88.2% | ❌ **差 9 语句** → VM-011 登记 |
| | | （参考：bytecode 98.3%） | | | |
| Value/Table/GC | ≥90% | internal/value | **97.3%** | 96.1% | ✅ |
| | | internal/table | **98.8%** | 85.3% | ✅（union 口径） |
| | | internal/gc | **100.0%** | 92.0% | ✅ |
| | | （参考：runtime 93.8% / pattern 96.5% / semantic 95.3% / loader 88.0%） | | | |
| stdlib | ≥85% | base | **92.5%** | 90.3% | ✅ |
| | | coroutine | **92.5%** | 78.9% | ✅（COR-008 union 先例） |
| | | debug | **87.1%** | 85.6% | ✅ |
| | | io | **87.5%** | 84.2% | ✅（union 口径） |
| | | math | **93.4%** | 93.1% | ✅ |
| | | os | **89.9%** | 86.5% | ✅ |
| | | package | **85.9%** | 0.0%（无自有测试——integration/differential 经 union 归属） | ✅ |
| | | string | **92.1%** | 91.8% | ✅ |
| | | table | **87.6%** | 87.6% | ✅ |
| | | utf8 | **95.9%** | 95.9% | ✅ |

**口径注（全局 82.4% self vs 92.9% union）**：全仓 self 数字被无单元测试
的宿主表面拉低——cmd/lua + cmd/luac（main 包，合计 ~1585 行；行为经
cli_diff/luac_diff/cli_sigint/popen_cli 差分 + smoke 电池 exec 式验证，
Go coverage 无法归属子进程执行）、examples 五族（API-004 CI go run 验证，
本审计复跑 examples/sandbox EXIT=0）、tests/harness。§7 门判定按既定
纪律（TD-004/COR-008）以 internal union 口径为准；实现面补充：lua 公开
API self 91.8%（自有电池 lua/*_test.go）。

### VM 缺口定性（VM-011 登记依据）

vm 包 union 89.5%（差 9 语句到 90%；self 88.2% 同未达标——缺口与口径
无关）。未覆盖 173 语句 / 19 文件，浓度点：

- argname.go **51.3%**（20/39，19 语句未覆盖——最大单文件集中点；
  VM-010 命名通道相关错误装饰路径）
- exec_arith.go 84.5%（29 语句）、exec_call.go 84.3%（14）、
  exec_for.go 90.0%（16）、objname.go 89.1%（14）、exec_table.go
  94.3%（13）、tmmeta.go 89.6%（12）、exec_vararg.go 84.6%（8）、
  resumeop.go 85.2%（8）……

历史对照：Phase 4 记录 vm 90.9% self（达标）→ 功能增长（SEC 门/hooks/
协程接线/vararg 等）扩大分母致跌破——CMP-003→004「分母增大」先例同族，
但本次低于目标线，按 §7「未达标登记任务」纪律登记 **VM-011**。

**VM-011 闭合注记（2026-12-20）**：门达标——定向电池后复测（TD-004
纪律：-count=1 + cover-union + 位置数 1176=1176）internal/vm union
1481/1640 = **90.30% ≥ 90%**（self 89.6% 同报；基线 89.45%）。浓度点
处置：argname.go 51.3%→84.6%（+13 如预测；6 结构死分支逐项登记于
argname_test.go 注释块——prevIdx 界/AsFunction-Closure nil/Proto 断言/
pc 界/MMBIN 事件域/default 无名，COR-008 先例）；exec_arith.go 可达
残余清零（SHLI fallthrough `1 << t` 形覆盖，84.5%→85.0%；余 28 =
27 破坏/手工字节码守卫（regIdx 族 ×11 + MMBIN 族 ×16）+ 1 文档不可达
（354））。全量定性（159 语句/19 文件）：死/防御 ~133（含不可达尾
return 4：exec_compare:157 / exec_load:130 / exec_table:513 /
exec_arith:354）；可达未覆盖 ~26——exec_for numeric-for 形 10（官方
forlimit（lvm.c:178-205）/forprep（lvm.c:208-260）/floatforloop
（lvm.c:268-281）逐行对照 + 字符串限差分探针两侧一致 "4/survived
nil"——官方 luaV_tointeger l_strton（lvm.c:154-159）== golua54
toInteger）、exec_call hook×tailcall 簇 4（推理确认：hook armed ×
尾调用 trap 重武装，未逐一探针）、objname TFORCALL 扫描臂 1（探针
两侧 "(field 'integer index')" 一致——通用 for + 非局部 blame 形）+
LOADKX 命名臂 2（MaxArgBx=(1<<17)-1=131071 阈值——技术可达不现实，
需常量表 >131071）、tmmeta isfloat 臂 1（探针两侧 "b: 2.0 float"
一致——官方 op_orderI GETARG_C（lvm.c:1053）== golua54 i.C()
（exec_compare.go:214）；luac 反汇编 A sB k 布局 C 字段不显示）、
散点 ~8（error-hook/userdata-__len/clamp 分支族）。门达标 → 按比例
闭合：可达未覆盖项登记为后续候选，不强求全覆盖；死分支全部登记
结构理由。

### 观察项（非命名门，不登记）

- platform union 26.3%（5/19——tty_unix.go 0/12 无测试归属；宿主工具
  代码，构建标签分文件）；loader 88.0%；semantic 95.3%；pattern 96.5%。
- self 口径下 coroutine 78.9% / io 84.2% / package 0.0% 为跨包测试
  未归属的测量伪象（union 口径全部达标）——TD-004 已登记该类伪象纪律。

## B. compatibility 矩阵完整性（README 索引全覆盖）

- **文件 ↔ 索引**：磁盘 12 内容文件（base/debug/embedding/gc-memory/
  io/language/official-tests/os/package/platform/security/upstream）
  ↔ README «矩阵索引（12 文件）» 12 行逐一对应，**全覆盖零悬挂**
  （diff 核验；README 内两条额外 .md 引用 = ADR-0010 路径（正常）+
  «不建独立 cli.md» 有意决定记录（:96，非悬挂））。
- **KI 归属总表**：README «45-KI 归属总表» + «增补归属（KI-046..052）»
  合计 52 个 KI 编号 ↔ KNOWN_ISSUES.md 登记 52 条，**双向 comm 核验
  零悬挂零多余**。
- DOC-001 记录中 «45 条» 为 2026-12-19 时点历史记录（ dated），非现行
  声称——不判陈旧。

## C. KI/TD 归属零悬挂复核

- **KI**：全文档（docs/** + SECURITY.md + README）引用 52 个唯一编号
  = KNOWN_ISSUES 登记 52 条，`comm -23` 悬挂 **0**；52 行归属列
  （末格）逐一非空核验 **0 空**。
- **TD**：引用 TD-001..TD-010 全部在 KNOWN_ISSUES 登记，悬挂 **0**。
  （提取时第 11 个 «TD-011» 为 `STD-011` 任务 ID 的子串误配——正则
  伪象，非真实引用；已核实排除。）
- 归属结构：TD-004（覆盖率测量纪律）、TD-005（GC 口径偏差 12 项）、
  COR-008 先例（stdlib 缺口处置）均在案。

## D. SECURITY.md 声称逐项核对（对照实现面）

| 声称 | 实现背书 | 判定 |
|---|---|---|
| 资源限制十项（instructions/time/stack/coroutines/memory/string/table/parse/pattern/chunk） | lua/limits.go 十字段一一对应；execution time = `WithContext`（options.go:23，API-003/ADR-0010——取消 → 中止求值） | ✅ |
| DisabledLibs ∈ {io, os, debug, package}；核心库不可整体裁剪 | capabilities.go:36-39（ADR trimmable set 注记） | ✅ |
| DisabledFuncs 限定名 `"<lib>.<function>"`（如 `_G.dofile`） | capabilities.go:46-51（enforcement set + 解析序） | ✅ |
| 三消息形（`capability disabled: <lib>` / `<lib>.<function>` / `file access outside capability roots`；路径不回显） | capabilities.go:11/14/18/50/74/84 + runtime/capability.go:74（pathMsg 集中） | ✅ |
| 进程启动默认 OFF / AllowProcessSpawn 选回 / DisableEnvRead 裁 os.getenv | capabilities.go:74/84（零值策略——SEC-003 电池） | ✅ |
| FileRoots 覆盖 io.open/lines/input/output、os.remove/rename、dofile、loadfile、require 文件臂；相对路径对 cwd；不可解析 fail closed；豁免 io.tmpfile/os.tmpname + loadfile/dofile stdin 臂 | runtime/capability.go + 各 stdlib 接线（SEC-003 三层电池全绿——PROGRESS 2026-12-19 记录） | ✅ |
| CLI `--sandbox` curated posture；usage 块保持官方逐字；其余 `--xxx` 官方拒绝形 | cmd/lua/main.go:144/151/226/252-253（hasSandbox/applySandbox）+ cli_diff/cli_sandbox 差分电池（对照官方二进制） | ✅ |
| examples/sandbox 可运行走查 | 本审计复跑 `go run ./examples/sandbox` **EXIT=0**（边界声明文本输出） | ✅ |
| C 扩展加载 = 明确边界：永远清晰报错、绝不伪造成功 | package.go:6-10（«never fakes success»，KI-001/ADR-0010）+ checkload 失败臂 :358-364（loadlib.c:531-532 镜像） | ✅ |
| Fuzz 十目标逐项（Lexer/Parser/Numeric/ChunkLoad/Compiler/Pattern/Pack/UTF8/Table/Budget） | tests/fuzz 十函数实际存在（FuzzUTF8 含数字后缀——首次提取正则截断已核实修正） | ✅ |
| 种子语料常规测试-job 运行 + 每周定时扫描 + `make fuzz` | Go fuzz 语义（seed corpus 常规跑）+ fuzz.yml cron `23 6 * * 1`（每周一）+ Makefile:56 | ✅ |
| 边界声明（非沙箱/Lua 内存 ≠ Go 进程硬限/Go natives 在表面外） | ADR-0010/ADR-0012 口径一致（memAlloc 单调 Lua-managed 口径） | ✅ |

**结论：声称与实现逐项一致，无夸大表述**（DOC-001 2026-12-19 核对后
无实现面回退；本次为声称级复核 + 关键接线 grep 级再验证）。

外观观察（不修复——审计批次保持 diff 纯净）：SECURITY.md 末行无
trailing newline（句子完整；:103）。

## E. ROADMAP 里程碑状态核对

- Phase 0-11 行 = **DONE**（含签核日期/hash）——与 PROGRESS 签核记录
  （Phase 5/6/7 = 2026-12-15；Phase 8/9/10/11 = 2026-12-20 用户授权
  复核补录）一致 ✅。
- **Phase 12 行原 = TODO（陈旧）**——批次实际状态：FIN-001/002 DONE、
  FIN-003 本审计、FIN-004..007 待执行 → **已更新为 IN_PROGRESS**
  （含 tag/push/发布暂缓注记——用户授权第 3 项）。
- 版本里程碑 v0.1..v1.0 = 计划映射（无状态列）；v1.0 行«未验收不得
  宣称»纪律声明在案 ✅。无 Phase 13/14 行（表止于 12，与范围一致）。

## F. 发现与登记汇总

1. **VM-011 登记（§7 纪律）**：internal/vm 覆盖缺口——union 89.5% /
   self 88.2% vs ≥90% 门；缺口分布与目标见 §A；任务行落 TASKS
   «Phase 12» 节（VM-010 行后）。
2. platform/loader self 低值 = 测量归属面（观察，不登记）。
3. SECURITY.md trailing newline（外观，不修复）。
4. cmd/examples 无 Go coverage 归属 = e2e 电池验证面（口径注已记录；
   CLI-001/002、API-004、FZ-001 电池在案）。

## G. 审计结论

**FIN-003 审计通过（附一项登记缺口）**：兼容性矩阵完整性 ✅ / KI·TD
零悬挂 ✅ / SECURITY.md 声称逐项一致 ✅ / ROADMAP 状态已核对并修正
✅ / §7 门：全局 + Lexer/Parser + Compiler + Value/Table/GC + stdlib
全部达标，**唯 internal/vm 89.5% < 90% → VM-011 登记**（FIN-007 全门绿
前置项）。零代码变化（审计 = 文档交付物 + ROADMAP 状态行更新）。