# PROGRESS — golua54

动态进度文件。每个阶段结束、上下文不足、重大阻塞前必须按 §31 格式更新。

## 当前状态（会话快照）

```text
Current Phase: Phase 4 进行中 — CMP-001（bytecode 核心）、CMP-002（反汇编器 +
               opcode 清单文档）、CMP-003（Compiler 核心）DONE；
               下一个 CMP-004（表达式 codegen）
Current Task: CMP-004 表达式 codegen（internal/compiler）：算术/位运算/逻辑
               运算 opcode 选择（ADD/SUB/…+ K/I 立即数变体）、and/or 短路
               （JMP/TESTSET）、比较、CONCAT、一元 -/not/~/#、表构造
               （NEWTABLE+SETLIST）、CALL/SELF、字面量、括号表达式——
               流程照旧：官方源码核对（lparser.c expr 系列/lcode.c）+
               探针 → 测试 → 实现 → 反汇编 golden → 差分
Last Completed Task: CMP-003（internal/compiler 6 文件：compiler.go/
               funcstate.go/code.go/lineinfo.go/constpool.go/finish.go）：
               FuncState 寄存器分配（nactvar 局部槽 + freereg 表达式临时 +
               maxstacksize/MAXREGS=255 上限 + regLevel 跳过 RDKCTC）、
               常量池 addk 去重（共享扫描表语义：跨函数陈旧索引 tag+value
               复核；整值浮点替代键 2^-52 分离；nil 哨兵键）、跳转回填
               （patch list 经 JMP sJ 串接 + lasttarget + patchtestreg
               TESTSET 降级/升级）、行号信息（相对 delta / LIMLINEDIFF /
               MAXIWTHABS=128 锚 + removelastlineinfo）、Proto 树（main
               chunk VARARGPREP+_ENV+luaK_finish 提升）、CompileMain 边界
               （语句列表非空 → 显式错误）；覆盖率 92.4%（≥90% 目标）；
               差分：空/注释/空行三脚本与官方 luac -l -l 归一化输出
               逐字节相等；此前 CMP-002（8b79faa）、CMP-001（1a96c2f）
Last Commit: 570f86d feat(compiler): implement compiler core — FuncState,
               constant pool, jump patching, line info, proto tree (CMP-003，
               含 internal/compiler 6 文件 + compiler_test.go 24 项 +
               compiler_diff_test.go 差分)
Working Tree Status: clean（CMP-003 已提交 570f86d）
Files Changed: internal/compiler/{compiler,funcstate,code,lineinfo,constpool,
               finish}.go、internal/compiler/compiler_test.go、
               tests/differential/compiler_diff_test.go、docs/TASKS.md、
               docs/PROGRESS.md、docs/ROADMAP.md、CHANGELOG.md
Tests Executed: go build ./...；CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac；
               go vet ./...；gofmt -l .（clean）；go test -count=1 ./...（全绿，
               2026-12-13）；go test -race ./internal/compiler/
               ./tests/differential/（全绿）；go test -cover
               internal/compiler 92.4%（实测）；TestCompilerMainChunk-
               MatchesOfficial 3 语料（empty/comments/blank，官方 luac -l -l
               归一化 %p 后逐字节相等）；官方探针 /tmp/cmp003-probe/
               （empty/dedup/stale/comments/blank/jmp 骨架与池序核验）
Actual Test Results: 全部通过（2026-12-13 实测）：go test -count=1 ./... 全绿；
               compiler 单测 24 项（含子测试）全过；差分 3 语料逐字节相等；
               实现期修正：patchTestReg 曾内联 getJumpControl 谓词（重复
               逻辑、getJumpControl 0% 覆盖）→ 改为返回控制指令位置的官方
               等价形式并复用；rangeint 风格提示按仓库惯例清理；golden
               全部先由官方源码/探针人工推导再实测复核，无一次靠跑测试
               反推期望值
Known Issues: 见 docs/KNOWN_ISSUES.md（KI-001..017、TD-001..002）
Blocking Issues: 无
Next Action: CMP-004 表达式 codegen（internal/compiler）：exp 系列
               （lparser.c expr/*/subexpr 的官方寄存器策略：luaK_prefix/
               infix/postfix、exp2reg/exp2anyval/exp2nextreg/exp2RK、
               constfolding 边界）、and/or 短路链（jumplist + patchlistaux）、
               比较运算 + K/I 变体选择、CONCAT 合并、表构造数组/哈希划分
               （newtable/setlist/setrow）、调用编码（nresults 0/1/MULTRET、
               SELF）；验收：反汇编 golden（指令选择经 CMP-002 观测）+
               差分。随后 CMP-005（语句 codegen，含 break 标签机制）→
               CMP-006（闭包/上值解析）→ VM-001..006。
```

## 环境事实（2026-12-12 实测）

- Go 1.25.6 linux/amd64；Git 2.43.0（身份 huism 已配置）；
  gcc 13.3.0 / GNU Make 4.3；WSL2 x86_64，16 核；无系统 lua/luac。
- 官方参考实现 Lua 5.4.9 已构建于 `~/code/lua-ref/`（仓库外），
  `lua -v` 输出 `Lua 5.4.9  Copyright (C) 1994-2026 Lua.org, PUC-Rio`。
- 上游 SHA256 与构建参数：docs/compatibility/upstream.md。
- 模块路径：`golua54`（本地模块，未配置远程；远程推送须授权）。
- go.mod 最低 Go：1.25。

## 最近完成

- Phase 4 Compiler 核心（CMP-003，本次提交）：internal/compiler——
  FuncState（官方 lparser.h 字段等价：pc/nk/np 由 Proto 切片长度派生防
  分歧；寄存器分配 nactvar 局部槽 + freereg 表达式临时 + maxstacksize
  预算/MAXREGS=255；regLevel 跳过 RDKCTC 常折叠局部；MAXVARS=200/
  MAXUPVAL=255 官方消息形式）、常量池（addk 共享扫描表语义：跨函数
  陈旧索引经 tag+value 复核拒绝复用；整值浮点替代键 r+r·2^-52 与整数键
  分离；nil 哨兵键；NaN 显式 "table index is NaN"）、跳转回填（patch
  list 经 JMP sJ 串接、lasttarget 基本块标记、getJumpControl/
  patchTestReg TESTSET↔TEST 降级升级、patchListAux 值/默认双目标、
  fixJump sJ 双边界 ±16777215/16777216）、行号信息（saveLineInfo 相对
  delta / LIMLINEDIFF=0x80 / MAXIWTHABS=128 强制 ABSLINEINFO 锚 +
  removeLastLineInfo 相对回退/绝对弹锚，Proto.LineAt 交叉核对）、
  luaK_finish 后处理（RETURN0/1→RETURN 提升、vararg C=numparams+1、
  needclose k=1、JMP 链 finalTarget + 100 跳上限）、Proto 树（mainfunc：
  VARARGPREP + _ENV upvalue + closeFunc；addProto/openFunc/closeFunc；
  locvar startpc/endpc；leaveBlock CLOSE upvalue 块；LOADNIL 合并 +
  lasttarget 守卫）。边界显式报错（CMP-004/005 语句、CMP-005 break 标签、
  Phase 5 goto/label），错误纪律：首错粘滞 + 哨兵返回。验证：
  compiler_test.go 24 项全过、覆盖率 92.4%；差分 TestCompilerMainChunk-
  MatchesOfficial（empty/comments/blank）官方 luac -l -l 归一化后逐字节
  相等；官方探针核验骨架/池序/跨函数陈旧复用/JMP 注释公式。
- Phase 4 bytecode（CMP-001..002，1a96c2f + 2679fdb）：internal/bytecode——
  Lua 5.4.9 opcode 全集 83 条（枚举序/名/五种格式与官方 lopcodes.h/
  luaP_opmodes 程序化提取核对，纠正 LOADKX=iABx 误判）、32 位指令字
  编解码（字段布局/偏置存储/掩码，官方 raw-word golden）、Proto 结构 +
  LineAt（luaG_getfuncline/getbaseline 等价，二分 anchor 与官方
  estimate+walk 结果一致，500 指令密度全走交叉核对）、
  runtime.ProtoInfo 接线；反汇编器 Disassemble/DisassembleString
  （luac -l -l 格式：PrintCode 83 case 逐条对照、行号/常量/字符串转义/
  调试段；6 项登记偏差——%p→确定身份等，ADR-0007）；
  docs/specifications/opcodes.md 83 条全集清单（定义/参数编码/编解码/
  执行语义/边界/k 位五角色/RKC/EXTRAARG 规则/兼容记录，ADR-0001 要求）；
  差分 TestDisasmD1Parity 官方输出逐字节相等 + TestDisasmFormatParity
  6 语料格式契约（12 算术事件名实测）。清单核对发现 VM-003 缺口
  （GETUPVAL/SETUPVAL/CLOSE 未登记）已补登 TASKS。
  internal/bytecode 覆盖率 100.0%（两次实测）。
- Phase 3 Table 层（TBL-001..008，a802003 + 697b1c6）：internal/table——
  array+hash 混合表（ADR-0003，布局 Go 化不可观测、行为为契约）。键归一
  （float→int F2Ieq、-0.0≡0、nil/NaN 键错误、nil 值删除、newkey/finishset
  分离）；computesizes  faithful 扩容（nums 逐幂次区间计数，p33 核实）；
  hash 插入序 live+dead 节点（finishset 节点保留）；Next 严格 after +
  位置续扫 + 死键续扫 + C 帧裸错误；Len 完整复刻 luaH_getn alimit 提示
  状态机（三情形 + limitequalsasize/realasize/ispow2 特例，t4 行 117 实证
  提示选择边界）；metatable/Wrap/flags 预留。差分语料 24 节 156 打印行对
  官方 5.4.9 全 PASS（探针 golden p26-p37）；差分发现并修复 2 个保真缺陷
  （alimit 提示、重设键 sizing 双重计数）；fuzz 45s 1,497,105 execs 0 崩溃；
  覆盖率 100.0%。偏差登记 KI-012..014。
- Phase 3 Value 层（VAL-001..007，48ecee9）：internal/value——显式 tagged
  Value（ADR-0002，无 unsafe/NaN-boxing）、Object（字符串哈希缓存、Payload）、
  算术原语（op_arith 回绕、luaV_idiv/mod 特例、glibc -nan 渲染、pow NaN
  符号归一）、位运算（逻辑右移 unsigned intop）、比较（luaV_equalobj、
  LTnum/LEnum 精确规则、luaG_ordererror 双形式）、数值转换（luaO_str2num、
  tostringbuff %.14g、luaV_flttointeger、KI-005 指数饱和与 lexer 同策略）。
  差分语料 212 行（197 表达式 + 15 错误例）对官方 5.4.9 全 PASS；覆盖率
  96.4%。差分发现并修复：ordererror 同类消息形式、glibc pow NaN 符号位。
- Phase 2 Parser 语法（PAR-002/003/005，PAR-004 语法侧）：
  internal/parser 递归下降 Parser，镜像官方 lparser.c 结构——全部语句
  （if/while/repeat/for/local/function/label/goto/break/return/表达式语句）、
  表达式（官方优先级表、`^`/`..` 右结合、后缀链、构造器、函数表达式、
  vararg 门控）、官方错误纪律（sticky 首错、check_match 双形式、
  semerror 无 near 家族）；三处递归深度站点保持官方结构，
  "C stack overflow" 阈值与官方实测一致（KI-006 记录基线偏差）。
  internal/ast 补 Pos 约定文档（算子节点记算子 token，其余记引入 token）。
  提交：56d49ba（核心）、57177aa（语法 + 测试）。
- Phase 1 全部任务（LEX-001..011）：internal/token（token 全集，100% 覆盖）、
  internal/lexer（Lua 5.4.9 词法分析器：位置跟踪、名称/关键字、数字
  （十进制/十六进制/浮点/十六进制浮点 + 指数饱和策略 KI-005）、字符串全转义、
  长字符串/长注释、注释、12 条官方词法错误与 txtToken near 渲染）、
  FuzzLexer + 15 种子语料（20s 2.43M execs 无崩溃）、差分框架
  （26 用例 vs 官方 5.4.9 luac，Msg/Near/Line 精确匹配，含 luaO_chunkid
  截断处理）。提交：3100f1c、6e27f5d、0f443f6。
- Phase 0 全部任务（PRJ-001..008）：工程骨架、上游核验（Lua 5.4.9，
  SHA256 记录于 docs/compatibility/upstream.md）、官方参考实现构建、
  CLAUDE.md/ROADMAP/TASKS/PROGRESS/KNOWN_ISSUES、10 项 ADR、
  README 双语、CI/benchmark/release workflow、Makefile、scripts、
  cmd/lua 与 cmd/luac 占位入口。

## 验证记录（均为实际执行；各节标注日期）

Phase 4（compiler 核心，CMP-003，2026-12-13）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出；
  `CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac`：通过。
- `go test -count=1 ./...`：全部 ok（含新增 internal/compiler 与
  tests/differential 编译器差分）。`go test -race ./internal/compiler/
  ./tests/differential/`：全绿。
- 覆盖率：internal/compiler **92.4%**（go test -coverprofile 实测；
  Compiler/VM 目标 ≥90% 达标）。
- TestCompilerMainChunkMatchesOfficial（tests/differential/
  compiler_diff_test.go）：empty.lua/comments.lua/blank.lua 三语料，
  官方 `luac -l -l`（tempdir 内运行，luac.out 副作用隔离）归一化 %p
  （头部 " at <addr>" 移除 + 地址 → `<name:0,0>` 身份）后与
  `bytecode.DisassembleString` **逐字节相等**。
- TestCompilerStatementBoundary：`x = 1` 官方可编译、golua54 显式
  "statement code generation not implemented (CMP-004/CMP-005)"——
  边界登记而非伪造对齐。
- 官方探针（/tmp/cmp003-probe/，2026-12-13）：empty/comments/blank
  三脚本官方骨架 = VARARGPREP + 提升 RETURN + _ENV（[1] 行号恒定）；
  dedup.lua 池行为（0.0→LOADF 无池、-0.0→LOADF+UNM 源码级一元减、
  1→LOADI、1.0→LOADF、0/0 不折叠→除零 MMBIN 路径、"s" 去重）；
  stale.lua 跨函数池（main [s u print] / nested [u]——共享扫描表
  陈旧复用语义实证）；jmp.lua JMP 注释公式（sj+pc+2，luac.c:557-560
  与实测一致）。
- golden 推导纪律：期望值先人工对照官方源码（lcode.c/lparser.c/
  luac.c 逐行引用见实现注释）推导，再实测复核；本轮无期望值返工。
  实现期修正 1 处：patchTestReg 内联了 getJumpControl 谓词（重复
  逻辑且致 getJumpControl 0% 覆盖）→ 重构为 getJumpControl 返回
  控制指令位置（官方 Instruction* 的 Go 等价）并复用。
- 任务行 "jmpgap" 为 Lua 5.1 旧名登记笔误；5.4 等价机制 =
  patchlistaux + lasttarget（compiler.go 包文档已说明，按 5.4 实现）。

Phase 4（bytecode，CMP-001..002，2026-12-13）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出；
  `CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac`：通过。
- `go test -count=1 ./...`：全部 ok（ast/bytecode/lexer/parser/runtime/
  semantic/table/token/value/differential/fuzz）。
- `go test -race ./internal/bytecode/ ./tests/differential/`：全绿。
- 覆盖率：internal/bytecode **100.0%**（go test -coverprofile 实测；
  Compiler/VM/bytecode 目标 ≥90% 达标）。
- TestDisasmD1Parity（tests/differential/disasm_diff_test.go）：官方
  `luac -l -l d1.lua` 输出归一化 %p（头部 " at <addr>" 移除、两 proto
  地址 → `<d1.lua:0,0>`/`<d1.lua:2,4>` 身份）后与
  `bytecode.DisassembleString` **完全相等**（逐字节）。
- TestDisasmFormatParity：6 语料脚本（loops/funcs/oops/tables/varargs/
  globals，均先经官方 luac -p 核验 clean 编译）——行形状/pc 连续性/
  助记符集（83 名）/事件名集（25 TMS 名）/头部指令数一致性全检；
  实测触发 12 个算术元方法事件（__add/__sub/__mul/__mod/__pow/__div/
  __idiv/__band/__bor/__bxor/__shl/__shr）。
- golden 推导纪律：期望值人工对照 luac.c PrintCode 源码逐 case 推导，
  再以官方实际输出（cat -A 字节级）复核；不一致处逐一裁定（4 处测试侧
  修正：main chunk is_vararg=1（lparser.c:955）、MMBIN 事件序号、
  SETLIST 无 ISK 后缀（luac.c:630-634）、SS(1) 单数；1 处实现侧确认
  正确：printString %03d 十进制）。
- 官方表提取核对：opnames（lopnames.h）83 名、luaP_opmodes 格式表
  （lopcodes.c）、tmname（ltm.c:39-47）25 事件名——程序化提取后与
  Go 表 diff（CMP-001 曾借此纠正 LOADKX 格式误判）。
- lvm.c 语义核对：RKC（lvm.c:1079）、k 位五角色（docondjump 1107、
  NEWTABLE 1376-1381、MMBIN flip 1533/1543、TEST 1673、TAILCALL 1710、
  RETURN 1731、SETLIST 1863-1865）、Notes 全文（lopcodes.h:316-345）、
  FORLOOP/FORPREP 跳转算式与注释公式一致性。

Phase 3（Value，VAL-001..007，48ecee9）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：全部 ok（ast/lexer/parser/semantic/token/value/
  differential/fuzz）。
- `go test -race ./internal/value/ ./tests/differential/`：全绿。
- `TestValueDifferential`：212 行语料（197 表达式 + 15 错误例）全 PASS——
  官方 lua 5.4.9 print 输出与 golua54 value 原语 ToString 逐行比对；
  错误例消息与 *value.OpError 逐例比对（含 "attempt to compare two nil
  values"/"two boolean values" 同类形式、">"/">=" 操作数交换顺序 p19/p20）。
  差分发现并修复 2 个保真缺陷：(1) luaG_ordererror 同类消息形式
  （ldebug.c:812-819）；(2) glibc pow NaN 符号位（域错误/NaN 传播 → -nan，
  NaN 底 × 奇整指数 → +nan；probes p16-p24 核实，KI-010）。
- 覆盖率：internal/value 96.4%（Value/Table/GC 目标 ≥90% 达标；
  go tool cover -func 实测）。
- 官方探针（p1-p25）：整数回绕、floor div/mod 符号表、inf/NaN 渲染、
  2^53 比较边界、逻辑右移、%.14g 格式化、48 例 tonumber 转换 golden、
  hex 浮点指数饱和（KI-005 策略与 lexer 共享；p25 核实 ±inf/±0 符号保持）、
  pow NaN 符号、ordererror 形式。
- 源码核对（lvm.c/luaconf.h/lobject.c/lstrlib.c/ldebug.c）：op_arith 家族、
  luaV_idiv/mod、luaV_shiftl（intop unsigned 右移）、luaV_equalobj、
  LTnum/LEnum/LTintfloat 精度规则、tostringbuff、luaO_str2num/l_str2d/
  l_str2dloc（L_MAXLENNUM 仅约束 locale 重试路径）、lua_strx2number
  （MAXSIGDIG/e*=4）、luaG_ordererror/luaG_tointerror、string metatable
  （字符串算术强制属 stdlib 层，非 VM 原语）。

Phase 2（语义 + fuzz/差分，PAR-006..008）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：全部 ok（ast/lexer/parser/semantic/token/
  differential/fuzz）。
- `go test -fuzz=FuzzParser -fuzztime=15s ./tests/fuzz/`：PASS；
  elapsed ~15s、execs 1,239,542、new interesting 538、0 崩溃。
- `TestParserDifferential`（tests/differential）：28/28 PASS——
  官方 `luac -o /dev/null` 输出与 golua54 Parse 首个错误 Msg/Near/Line
  逐例一致（9 语义错误、MAXVARS near "'='"、13 语法错误探针、6 合法程序）。
- 覆盖率（PAR-008 签核）：internal/parser 96.7%、internal/ast 100%
  （Lexer/Parser ≥95% 达标）；internal/semantic 94.2%。
- 语法错误探针（14 例，luac -o /dev/null）：`local`→`<name> expected
  near <eof>`、`if then end`→`unexpected symbol near 'then'`、
  `x = `→`unexpected symbol near <eof>`、`function f(`→`<name> or '...'
  expected near <eof>`、`for i = 1 do end`→`',' expected near 'do'`、
  `while do end`→`unexpected symbol near 'do'`、`end`→`<eof> expected
  near 'end'`、`)`→`unexpected symbol near ')'`、`f() = 1`/`(a) = 2`→
  `syntax error near '='`、`elseif x then end`→`<eof> expected near
  'elseif'`、`until true`→`<eof> expected near 'until'`、
  `function f() break end`→`break outside loop at line 1`；
  `local x <const>`（无初始化）官方 clean。

Phase 2（Parser 语法）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：internal/ast、internal/lexer、internal/parser、
  internal/token、tests/differential、tests/fuzz 全部 ok。
- internal/parser：17 个顶层测试全绿——TestParseGoldens（golden Dump，
  含全语法构型）、TestParseErrors（~50 条官方错误消息逐例固定：
  Msg/Near/Line 精确匹配）、TestParseAccepts、TestDepthThresholds
  （18 例深度阈值：do/not/括号/多目标/concat/嵌套表/嵌套函数/纯函数）、
  TestLeftAssocUnlimited（5000 项 `+` 链、`;`×500、300 条顺序 local）、
  TestBlockPos、TestFuncBodyWhereLines、TestParseBoolLiterals。
- 官方参考探针（luac -o /dev/null，~/code/lua-ref/ 已构建）：
  深度阈值（do^199 错 / do^198 过、not^197 错 / not^196 过、
  198 逗号目标、198 项 concat 链、199 层嵌套函数、`function f()^199 end^199`）、
  错误消息语料（~50 例）、限制消息（"too many local variables (limit is 200)
  in main function near <eof>"、"break outside loop at line 1"、
  "no visible label 'nolabel' for <goto> at line 1"）。
- 源码核对（lparser.c/llex.c/lcode.c/lstate.c/llimits.h）：subexpr 优先级表、
  restassign 递归、statement enterlevel、check_match 复杂形式、
  luaK_semerror 清 token、funcargs check_match 位置、parlist/body/constructor、
  MAXVARS=200、errorlimit 消息格式、labelstat 贪心跳过、undefgoto。

Phase 1（Lexer）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：internal/lexer、internal/token、
  tests/differential、tests/fuzz 全部 ok（cmd/lua、cmd/luac 无测试文件）。
- `go test -fuzz=FuzzLexer -fuzztime=20s ./tests/fuzz/`：PASS；
  elapsed 21s、execs 2,428,708、new interesting 391（total 416）、0 崩溃。
- 覆盖率（`go test -coverprofile` + `go tool cover -func`）：
  internal/lexer 98.6%、internal/token 100%（Lexer/Parser 目标 ≥95% 达成；
  未覆盖仅为防御性 EOF 守卫分支）。
- 差分（tests/differential，参考实现存在）：26 用例全部 PASS；
  词法错误用例要求 Msg/Near/Line 与官方 luac 输出精确一致。

Phase 0：

- `go build ./...`：通过。
- `go vet ./...`：通过。
- `gofmt -l .`：无输出（clean）。
- `go test -count=1 ./...`：通过（无测试文件，Phase 0 预期）。
- `CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac`：通过；冒烟运行输出
  明确未实现错误，退出码 1。
- 官方参考构建：成功；`lua -v` / `luac -v` 输出
  `Lua 5.4.9  Copyright (C) 1994-2026 Lua.org, PUC-Rio`。

## 阻塞与决策记录

- 2026-12-12：自动权限分类器拦截在下载的 lua.org 源码树中执行 make/二进制；
  已向用户说明并获得明确授权（"授权构建并使用"），随后构建成功。
  后续会话如需再次执行官方参考二进制，依据本记录与用户已给出的授权进行。