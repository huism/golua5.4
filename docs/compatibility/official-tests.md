# 官方测试套件一致性记录（Lua 5.4.9）

> harness = `scripts/test-conformance.sh`；本文件是其分析面：运行约定、
> 最新结果、逐文件说明。差异登记唯一权威 = `docs/KNOWN_ISSUES.md`
> （KI 全文 + 探针证据），本文件不复制登记全文。
> 参考实现核验记录（URL/SHA256/构建参数）= `upstream.md`。
> 文档建立：2026-12-20（CONF-001）；最新结果运行：2026-12-19。

## 1. 运行约定

- **零篡改**：官方套件文件原样运行、从不写入；每次运行使用独立
  `mktemp` scratch 副本（套件共享 CWD 状态：`time.txt`、attrib.lua
  重写 `libs/*.lua`、main.lua 派生子进程并依赖 CWD 相对路径）。
- **三种运行口径**（官方 lua.org/tests 约定，2026-12-19 核验）：

  | 口径 | 调用 | 说明 |
  |---|---|---|
  | basic suite | `lua -e"_U=true" all.lua` | 官方 "user tests" 模式（门控机制见 §4） |
  | complete suite | 先构建 `libs/` C helpers（官方 makefile + 官方头文件），再 `lua all.lua` | 官方注 "You may need to adjust small details"；golua54 停在 KI-001 边界（原生 C 扩展加载，明确边界） |
  | per-file standalone | 每个测试文件独立运行（官方约定：所有文件均可独立运行） | 默认上下文、无 testC；逐文件主信号 |

- **C helpers**：gcc/make/官方头文件可用时构建一次；仅安装进
  complete suite 与 standalone main.lua 的 scratch（有 helpers 时
  golua54 到达声明的 KI-001 边界错误，而非误导性的 "module not
  found"）。不可用时 complete suite 记 INFRA-ERROR（rc=97），不计为
  一致性结果。
- **分类**：PASS / SKIP / FAIL / UNSUPPORTED / INFRA-ERROR。
  - rc=124（超时）或 rc≥128（信号）→ INFRA-ERROR。
  - rc=0：all.lua 系须见官方 trailer `final OK !!!` 才计 PASS（裸
    exit 0 = 静默中止 → FAIL）；api.lua 整体由 testC 门控 → SKIP；
    其余 → PASS。
  - rc≠0：日志含 KI-001 边界消息 → UNSUPPORTED（该文件登记了
    KI-001 → UNSUPPORTED(expected)）；否则查 KNOWN 表 →
    FAIL(expected)（已登记 KI）/ FAIL（意外）。
  - **意外 FAIL 或任何 INFRA-ERROR → 退出码非零**（CI 回归门）；
    已知预期必须在 harness KNOWN 表显式声明并附 KI 引用。
- **testC（T）内部测试**：需要官方解释器以
  `-DLUA_USER_H='"ltests.h"'` 重编译；正常模式下 all.lua 置 T=nil，
  套件自身守卫跳过相应小节（api.lua 整文件；code/coroutine/errors/
  gengc/nextvar 部分小节）——超出范围，不计入 PASS。
- **环境覆盖**：`GOLUA54_REF_LUA` / `GOLUA54_REF_TESTS` /
  `GOLUA54_REF_SRC` / `GOLUA54_BIN` / `GOLUA54_CONF_CASE_TIMEOUT`
  （默认 600s）/ `GOLUA54_CONF_SUITE_TIMEOUT`（默认 900s）。参考
  缺失时打印 SKIP 原因并 exit 0（CI 不把参考缺位当失败）。

## 2. 最新结果（2026-12-19 运行；C helpers built: yes）

> 分平台最新形态（含 2026-12-21 Windows 原生登记形态与 WSL 全保真
> 核验）见 §8.2。

| case | 结果 | 位置/说明 |
|---|---|---|
| all.lua basic | FAIL(expected) | gc.lua:487（KI-049） |
| all.lua complete | UNSUPPORTED(expected) | main.lua:67（KI-001 边界） |
| api.lua | SKIP | testC 守卫（整体 gated on T） |
| attrib.lua | PASS | loadlib NO-DL 口径（§5.4） |
| big.lua | PASS | 官方 coroutine 驱动（§5.2），~9.8s |
| bitwise.lua | PASS | |
| calls.lua | PASS | |
| closure.lua | PASS | |
| code.lua | PASS | note: skipping opcode tests（T 守卫） |
| constructs.lua | PASS | |
| coroutine.lua | PASS | note: skipping coroutine API tests（T 守卫） |
| cstack.lua | PASS | |
| db.lua | PASS | |
| errors.lua | PASS | note: skipping tests for messages in C；darwin/arm64 深递归臂经 KI-056 栈上限修复后 PASS（修复前该宿主 Go fatal rc=2） |
| events.lua | FAIL(expected) | events.lua:464（KI-042） |
| files.lua | PASS（linux）/ FAIL(expected)（macOS） | macOS 宿主绑定 KI-055（:83-84 stdin seek 上下文依赖 + :762 sh 尾调用自杀信号形；官方参考构建同形，双侧对拍核实——非 golua54 分歧） |
| gc.lua | FAIL(expected) | gc.lua:201（KI-048） |
| gengc.lua | PASS | note: skipping some generational tests |
| goto.lua | PASS | KI-008 已修复（§5.8） |
| literals.lua | FAIL(expected) | literals.lua:226（KI-050） |
| locals.lua | PASS | |
| main.lua | UNSUPPORTED(expected) | main.lua:67（KI-001 边界） |
| math.lua | PASS | |
| nextvar.lua | PASS | note: skipping tests for table sizes |
| pm.lua | PASS | |
| sort.lua | PASS | |
| strings.lua | FAIL(expected) | strings.lua:189（KI-050） |
| tpack.lua | PASS | |
| utf8.lua | PASS | |
| vararg.lua | PASS | |
| verybig.lua | PASS | standalone 口径（§5.9） |
| heavy.lua | SKIP | 资源耗尽：宿主 OOM 风险；OOM 模型偏差（KI-051，§5.1） |

计数：**PASS 23 / SKIP 2 / known-expected 7 / 意外 FAIL 0 /
INFRA-ERROR 0 → EXIT 0**。

复核（2026-12-20）：本批修复全部提交后（6b5247f..ab7717a）重建
bin/lua + bin/luac 并重跑 harness——逐文件结果与计数同下表逐项
一致（EXIT 0）。

macOS 复测（2026-12-20，darwin/arm64，PRJ-021）：scripts/test-conformance.sh
可移植化修复后实跑——**EXIT 0**（PASS 22 / SKIP 2 / known-expected 8 /
意外 FAIL 0 / INFRA-ERROR 0）。相对 linux 基线的两处移动：files.lua
PASS → FAIL(expected)（宿主绑定，KI-055——官方 macosx 参考构建与
golua54 双侧对拍同形，非分歧）；errors.lua 深递归臂修复前该宿主为
Go fatal rc=2（意外 FAIL），KI-056 栈上限修复后 PASS rc=0 与 linux
一致。其余计数与上表逐项一致；官方 C helper 经 `-undefined
dynamic_lookup` CFLAGS 覆盖构建（makefile 源未改，§5 口径）。

## 3. 文件核算（官方 33 个 .lua，全部有归属）

- `all.lua` — 套件驱动（两次 suite 运行）。
- 29 个 standalone CASE（§2 表）。
- `heavy.lua` — 文档化 SKIP，不执行（§5.1）。
- `tracegc.lua` / `bwcoercion.lua` — 辅助模块，非独立测试：
  all.lua:158 `require"tracegc".start()`、cstack.lua:5
  `require"tracegc"`、bitwise.lua:6 `require "bwcoercion"`；默认
  package.path 含 `./?.lua`，在 scratch 副本 CWD 内解析。
- `libs/`（C helper 源码）/ `ltests/`（testC 内部库目录）：超出范围
  （KI-001 边界 / 需特殊重编译）。

## 4. suite 模式门控机制（官方 all.lua:21-42）

`-e"_U=true"`（basic 口径）→ all.lua:30-34 置
`_soft=_port=_nomsg=true`（官方注 "tests for sissies ;) Avoid
problems"），:41-42 置 `T=nil`。口径差异由此而来：

- **main.lua**：main.lua:6 `if _port then return end` → basic suite
  整文件跳过；complete / per-file standalone 口径（_port=false/nil）
  完整执行。
- **big.lua**：all.lua:175 `if not _G._soft` → basic suite 跳过；
  standalone case 按官方 coroutine 驱动执行（§5.2）。
- **gc.lua**：:200 `if not _port` 守卫跳过 dosteps pacing 断言
  （:201，KI-048 位点）→ basic suite 首个失败在 :487（KI-049）；
  standalone 口径 _port=nil → 在 :201 失败（KI-048）。
- 因此两次 suite 运行在 golua54 上均为**早停口径**（basic 停于
  gc.lua:487 = KI-049；complete 停于 main.lua:67 = KI-001），
  **per-file standalone（29 文件）是逐文件主信号**；suite 运行的
  价值 = 验证 all.lua 驱动链与早停点同登记一致。

## 5. 逐文件分析

### 5.1 heavy.lua — SKIP（资源耗尽，宿主 OOM 风险，不执行）

- 官方文件 :164-170 的重型子测试全部被注释（teststring /
  controlstruct / manylines / hugeid / toomanyinst / toomanyconst /
  toomanystr），仅 toomanyidx()（:147 定义，:171 调用）实际运行：
  pcall 内 `for i = 1, math.huge do a[i] = i end` 无界填表，每
  0x100000 项向 stderr 写 `(N M)` 进度，预期捕获内存错误后打印
  "expected error"（:173 `print "OK"`）。
- 实测（2026-12-19 探针）：无界运行使宿主 OOM-killer 对**两个实现**
  SIGKILL（rc=137）——Linux overcommit 下官方 malloc 在被内核杀死
  前不会返回 NULL，LUA_ERRMEM 路径不可达；Go 的分配失败模型是
  process-fatal（KI-051），同样不可达。`ulimit -v` 对 Go 无效
  （runtime 预留大段虚拟地址空间）。
- 结论：该文件在本宿主上对两实现均无法完成 → 文档化 SKIP（避免宿主
  风险），OOM 模型偏差登记 KI-051。

### 5.2 big.lua — 官方驱动口径（非裸跑）

- big.lua:56 有顶层 `coroutine.yield'b'` → 裸 `lua big.lua` 在
  **两实现**均报 "attempt to yield from outside a coroutine"（非
  偏差，口径如此）。
- 官方 all.lua:176-180 驱动：`local f =
  coroutine.wrap(assert(loadfile('big.lua'))); assert(f() == 'b');
  assert(f() == 'a')` — harness 忠实镜像该驱动（而非裸跑约定）。
  golua54：rc=0（~9.8s，构建大字符串表）。

### 5.3 main.lua — KI-001 边界 + 环境依赖断言

- complete / per-file standalone 口径：:229-231
  `RUN("env LUA_CPATH='./libs/?.so' lua -l lib2-v2 -e ...")` 派生
  子进程（有 helpers 时找到 lib2-v2.so）→ golua54 loadlib 到达
  KI-001 边界错误 → 子进程非零退出 → `assert(os.execute(s))` 在
  :67 失败。
- :383-388 REPL echo 断言（`lua -i` + 自定义 `_PROMPT` 计数器）依赖
  参考构建是否带 readline；golua54 CLI 镜像官方非 readline fallback
  口径——该断言对两构建均环境依赖（golua54 已停于 :67，未到达此处）。

### 5.4 attrib.lua — loadlib NO-DL 口径

- 官方 'if not st' 分支（:270-274）断言 NO-DL 口径（'absent'）：
  带 dlopen 的官方构建 standalone 且未装 helpers 时不产生该分支
  （回答 'open'——实测：官方裸跑在 :272 失败）。golua54 loadlib
  镜像官方 NO-DL fallback（loadlib.c:218-232），完成该分支 →
  整文件 PASS。

### 5.5 events.lua — KI-042

- :464 `debug.setmetatable(10, mt)`：golua54 未实现官方
  `G(L)->mt[ttype]` 的 per-type 默认元表槽位（number/bool/
  function/thread）→ 显式报错（非静默失败）。登记 KI-042。
  （suite 口径下 all.lua:186 `assert(dofile('events.lua') == 12)`
  依赖同一文件；basic suite 早停于 gc.lua，未到达此处。）

### 5.6 gc.lua — KI-048（standalone）/ KI-049（basic suite）

- standalone：:201 dosteps pacing 断言（KI-048 — golua54 结构化
  table charge ~367B/table vs 官方 C sizeof(Table)；step engine
  算术经 C-harness ground truth 验证为忠实镜像）。
- basic suite：:487 `assert(collectgarbage("count") <= m + 1)`
  （KI-049 — 结构化估算口径残差 ~0.03KB 越限；官方自身亦宿主上下文
  敏感：CLI 0.68 vs harness 1.93）。
- 两条登记的全文分析见 KNOWN_ISSUES.md 对应行。
- 全套件薄边际断言分类（gc/api/events/gengc/all 九处逐条归属——
  薄边际面仅 :201/:487）+ 口径分离研究结论（ADR-0012：维持统一保守
  口径，复评触发器登记）：docs/compatibility/gc-memory.md（GC-010
  调查，2026-12-20）。

### 5.7 literals.lua / strings.lua — KI-050（%p 地址身份）

- literals.lua:225-228 / strings.lua:189：`string.format("%p")`
  断言等值字符串的地址同一性。golua54 未实现 interning（TD-005(3)，
  ADR-0002 留待决定）：常量仅在单函数常量表内去重、运行期短字符串
  不全局 intern → %p 地址不同。内容相等（==）忠实（值比较按内容，
  value/compare.go）；唯一偏差面是 %p。登记 KI-050。GC-012 评估（2026-12-20）：interning 维持暂缓——记录见 gc-memory.md «GC-012 Interning 评估» 节。

### 5.8 goto.lua — KI-008 修复后 PASS

- goto.lua:72-95 覆盖三族边界：label 后随 `;`/嵌套 label no-op 且
  跳过 local 跳到块尾 label（:72-77 do 块、:79-86 while 块）、跨块
  前向跳（:79-86 `goto l4` 到块外）、连续嵌套 label（:88-95
  `::l1:: ; ::l2:: ;;`）。
- KI-008 已修复（2026-12-19）：labelStat 镜像官方贪心跳过
  （lparser.c:1462-1465 `while (t==';' || t==TK_DBCOLON)
  statement(ls)` 递归，每层 enterlevel 与 LUAI_MAXCCALLS=200 一致）；
  嵌套 label 节点经 pendingLabels 按源序排入 Stats；三处边界
  （深度 199/198、连续重复 label 行号、goto 作用域 last）全部消除
  并实测钉住。
- 回归测试（2026-12-20，internal/parser）：TestParseGoldens（AST
  源序）、TestDepthThresholds（labels x198 过 / x199 溢出）、
  TestSemanticErrors（连续重复 label 报内层行号 + attach 位点；
  do-block jumpscope attach 位点）、TestSemanticOK（goto.lua:72-95
  四形态）。

### 5.9 verybig.lua — PASS

- 官方 all.lua:195 `assert(dofile('verybig.lua', true) == 10)`；
  standalone 运行两实现 rc=0（"OK"），harness 用 standalone 口径。

### 5.10 api.lua — SKIP（testC 守卫）

- 整文件 gated on testC 模块（正常模式 all.lua 置 T=nil）；无特殊
  重编译时不测试任何内容 → SKIP，不计 PASS。

### 5.11 部分小节跳过注记（整文件 PASS）

- code.lua（"skipping opcode tests"）、coroutine.lua（"skipping
  coroutine API tests"）、errors.lua（"skipping tests for messages
  in C"）、gengc.lua（"skipping some generational tests"）、
  nextvar.lua（"skipping tests for table sizes"）：均为 T/内部能力
  守卫小节，由套件自身守卫跳过；文件整体 PASS，harness 报告附
  note。

## 6. 已知预期登记（harness KNOWN 表 ↔ KNOWN_ISSUES.md）

| scope | file | class | KI |
|---|---|---|---|
| per-file | gc.lua | FAIL | KI-048 |
| suite-basic | gc.lua | FAIL | KI-049 |
| suite-complete | main.lua | UNSUPPORTED | KI-001 |
| per-file | main.lua | UNSUPPORTED | KI-001 |
| per-file | events.lua | FAIL | KI-042 |
| per-file | literals.lua | FAIL | KI-050 |
| per-file | strings.lua | FAIL | KI-050 |

维护规则：新增已知预期必须引用 KNOWN_ISSUES.md 行（含探针证据）；
禁止为让 harness 通过而删除/放宽既有登记或篡改官方用例
（CLAUDE.md §6/§10）。

## 7. 复现

```bash
make build   # CGO_ENABLED=0 构建 + bin/lua[.exe] / bin/luac[.exe]（GOEXE 感知）
bash scripts/test-conformance.sh   # exit 0 = 无意外失败（Windows 原生形态见 §8）
```

## 8. Windows 宿主运行形态与套件依赖差异（KI-061 族，登记 2026-12-21）

> 用户面向速览（环境/使用/差异）= guide zh-CN/en tools-debugging
> «官方测试套件与差分测试» / "Official test suite & differential testing"；
> 本节 = 分析面（机制、探针证据链、登记纪律）。

### 8.1 环境

- **参考实现**：原生 Windows = MSVC 工具链构建——`scripts/build-reference-msvc.ps1`
  （setup-reference.sh 在 Windows 宿主调用；官方工具链 = 参考层级 #1；构建参数与
  核验 = upstream.md «Windows 参考构建»）；WSL/Linux = glibc 构建（make linux）。
  harness 以 `REF_SUFFIX` 解析参考二进制名（MINGW/MSYS/CYGWIN → `.exe`，
  test-conformance.sh）。
- **被测 CLI**：`make build` → `bin/lua.exe` / `bin/luac.exe`（GOEXE 感知命名，
  2026-12-21 修复——无扩展名形态为 main.lua:67 失败面根源）；conformance 的
  `GOLUA_BIN` 默认经 `GOLUA_SUFFIX` 解析（与 REF_SUFFIX 同宿主事实），
  `GOLUA54_BIN` 可覆盖。
- **C helpers**：官方 libs/makefile 需 gcc+make——原生 Windows 双缺 → suite-complete /
  per-file-main helper 单元答 rc=97 `INFRA-ERROR`（宿主限制登记：ci.yml conformance
  job = ubuntu-latest 显式安装 make+gcc → 该单元 CI 独有；WSL Linux 侧承载全保真
  核验——EXIT 0 实测 2026-12-21）。MSVC 移植 = CI-004 TODO（多源直调 cl.exe、
  未解析 lua_* 符号策略须 ADR 级裁决——/FORCE 伪制品违反禁止伪实现纪律、
  install_helpers `.dll` 路径）。
- **隔离与超时**：每 case 全新 scratch 副本（套件写 CWD）；`GOLUA54_CONF_CASE_TIMEOUT` /
  `SUITE_TIMEOUT`（默认 600/900s）。

### 8.2 使用（分平台命令与期望语义）

| 平台 | 命令 | 期望形态 |
|---|---|---|
| Windows 原生 | `make build && make test-conformance` | `EXIT 1`——健康判据 = `unexpected FAIL: 0`；形态 = PASS 21 / SKIP 2 / known-expected 8 / INFRA 1（helper）（2026-12-21 实测） |
| WSL / Linux | `go build -o /tmp/gl-linux ./cmd/lua && GOLUA54_BIN=/tmp/gl-linux ./scripts/test-conformance.sh` | `EXIT 0`——PASS 23 / SKIP 2 / known-expected 7 / unexpected 0 / INFRA 0（2026-12-21 实测） |
| CI ubuntu | ci.yml reference job（helpers 构建） | `EXIT 0`——边界单元 KI-001 接通 |

输出解读：`FAIL(expected)` = 已登记 known-expected（行内 KI 引用——官方构建同形
失败，非 golua54 分歧）；`INFRA-ERROR` = 环境/工具链缺口（计入非零退出保持可见性
——诚实纪律，不意味产品失败）；`unexpected FAIL` = 真实分歧（须当日分诊——本节
两例 2026-12-21 均分诊为套件宿主依赖）。

### 8.3 套件依赖差异族（两侧同形——非分歧）

官方套件断言/fixture 预设 POSIX shell 环境；官方 MSVC 参考构建在 Windows 上
**同形失败**（2026-12-21 双侧探针对拍核实；先例 = KI-055 macOS files.lua 族）：

| 面 | 位置 | 机制 | 状态 |
|---|---|---|---|
| require 扩展名 | attrib.lua:154 | ll_require 第二返回值 = loader data（解析后路径——loadlib.c:648 `return 2; /* return module result and loader data */`）→ Windows dirsep 解析 "libs\B.lua" vs 套件硬编码 POSIX 字面量 "libs/B.lua" | 登记 KI-061(1) |
| cmd 子进程派生 | main.lua:67 | cmd.exe 无法执行引号包裹的无扩展名 progname（"bin\lua" → "不是内部或外部命令" → os.execute 答 nil+"exit"） | **构建侧闭合**（GOEXE 命名 → bin/lua.exe；本地重放现命中 echo 管道面） |
| echo 管道捕获 | main.lua:41 | sh echo `\n` 转义与管道重定向语义（cmd echo 不解释 `\n` → 空捕获 → getoutput io.open 答 nil） | 登记 KI-061(3) |
| stdin 可寻址性 | files.lua:84 | harness 上下文 ambient stdin 可寻址（SEEKDBG 注入：双侧 seek("set",1000) 答 1000/nil/nil）→ 套件 not-seekable 前提不成立 | 登记 KI-055 Windows 补记（与 macOS ① 同机制族） |
| C helpers | suite-complete 单元 | gcc+make 双缺 → rc=97 INFRA | 宿主限制登记（CI-004 TODO） |

fixture 侧证（attrib 族）：生成 libs/*.lua 字节**双侧一致**（cmp 全同）——CRLF
文本模式伪象双侧同担；另 Lua 词法器吞 `[[` 后首换行（双侧同行为——探针：
`[[\nX]]` → #s=1）→ fixture 拼接 "require 'A'NAME" 为套件侧产物，与宿主分歧无关。

### 8.4 登记纪律

conformance KNOWN 表为文件级（`per-file|attrib.lua|FAIL|KI-061`、
`per-file|main.lua|FAIL|KI-061`、`per-file|files.lua|FAIL|KI-055`）——仅 Windows
宿主生效，Linux/macOS 零影响（WSL 全量核验无触发）。探针证据链与逐 commit 复测
记录 = PROGRESS.md «验证记录» PRJ-024 节（conformance 分诊补记 + 构建产物命名修复
节）；登记文本 = KNOWN_ISSUES.md KI-055/KI-061；平台边界总览 =
compatibility/platform.md «已知平台边界»。