# PROGRESS — golua54

动态进度文件。每个阶段结束、上下文不足、重大阻塞前必须按 §31 格式更新。

## 当前状态（会话快照）

```text
Current Phase: Phase 4 进行中 — CMP-001（bytecode 核心）、CMP-002（反汇编器 +
               opcode 清单文档）、CMP-003（Compiler 核心）、CMP-004（表达式
               codegen）DONE；下一个 CMP-005（语句 codegen）
Current Task: CMP-005 语句 codegen（internal/compiler）：赋值（含多赋值
               旋转 + check_conflict/adjust_assign）、局部声明（localstat
               CTC 折叠经 exp2Const——CMP-004 已单测该消费面）、
               if/while/repeat + break 标签机制、数字 for（FORPREP/FORLOOP）、
               通用 for（TFORPREP/TFORCALL/TFORLOOP）、do-end、return、
               local function；goto/label → Phase 5 显式错误
Last Completed Task: CMP-004（internal/compiler 6 文件：expdesc.go/expr.go/
               exprval.go/exprlogic.go/exprarith.go + expr_test.go）：
               表达式 codegen 全套——compileExpr 分发镜像官方 simpleexp/
               primaryexp/suffixedexp 决策结构、算术/位运算/移位的
               immediate/K/no-K 选择（ADDI/ADDK/ADD + 交换 flip、SHLI/SHRI
               立即数侧不对称、MMBINI/MMBINK/MMBIN 事件）、比较全变体
               （isSCnumber 立即数路径、EQK 三 singleton、k 位极性）、
               and/or 短路（goiftrue/goiffalse + TESTSET/TEST 补丁链 +
               LFALSESKIP/LOADTRUE 物化）、CONCAT 列表合并、名字解析
               （singlevaraux/searchvar → 局部；全局 _ENV GETTABUP）、
               后缀链（GETFIELD/GETI/GETTABLE/GETTABUP、CALL 0/1/multret、
               SELF）、表构造（NEWTABLE+settablesize 回填、SETLIST
               LFIELDS_PER_FLUSH=50 flush + EXTRAARG 拆分）、常量面
               （tonumeral/validop/rawarith 含 NaN 与 -0.0 拒绝规则；
               exp2Const/const2Val/const2Exp 单测）；覆盖率 92.0%（≥90%
               目标，setList/setTableSize 100%）；边界显式报错：
               function body/upvalue → CMP-006；
               此前 CMP-003（570f86d）、CMP-002（8b79faa）、CMP-001（1a96c2f）
Last Commit: （本提交，待哈希登记）feat(compiler): expression codegen —
               arithmetic/bitwise/logic/comparison/concat/calls/constructors
               with official opcode selection (CMP-004)
Working Tree Status: CMP-004 已提交（本提交），工作树 clean
Files Changed: internal/compiler/{expdesc,expr,exprval,exprlogic,exprarith,
               expr_test}.go、docs/TASKS.md、docs/PROGRESS.md、
               docs/ROADMAP.md、CHANGELOG.md
Tests Executed: go build ./...；CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac；
               go vet ./...；gofmt -l .（clean）；go test -count=1 ./...（全绿，
               2026-12-13）；go test -race ./internal/compiler/（全绿）；
               go test -coverprofile internal/compiler 92.0%（实测）；
               expr 系列 127 测试节点全过；官方探针 /tmp/cmp004-probe/
               （p2.lua 44 表达式行 120 指令语料）+ /tmp/cmp004-probe350/
               （p350.lua 350 字段构造，SETLIST EXTRAARG 拆分核对）
Actual Test Results: 全部通过（2026-12-13 实测）：go test -count=1 ./... 全绿；
               expr_test.go 127 测试节点（9 顶层）全过；golden 纪律：全部
               先由官方源码/探针人工推导再实测复核；5 处不符均裁定为
               golden 推导错误而非实现缺陷（PrintConstant 整值浮点 ".0"
               规则 luac.c:311-313、MMBINI sB 编码转写、OP_VARARG 双字段
               lopcodes.h:305、JMP p_t 目标 + LOADK pc 位移 lcode.c:285-300、
               SETLIST nelems 语义 = 已存计数 cc.na 而非 na+tostore
               lparser.c:882-909——第 5 处经实测捕获后按官方调用点更正）
               ——实现未迁就测试；stringsseq/rangeint 风格提示（expr_test.go
               测试代码）按仓库惯例保持 strings.Split 与 1 基域循环
Known Issues: 见 docs/KNOWN_ISSUES.md（KI-001..017、TD-001..002）
Blocking Issues: 无
Next Action: CMP-005 语句 codegen（internal/compiler）：assignment
               （多赋值旋转、check_conflict/adjust_assign、CTC 折叠经
               exp2Const）、localstat、if/while/repeat + break 标签机制、
               数字 for/通用 for、do-end、return、local function；goto/label
               → Phase 5 显式错误；验收：语句级 golden + 执行差分（VM 接线
               后）。随后 CMP-006（函数/闭包 codegen + upvalue 解析）→
               VM-001..006。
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

- Phase 4 表达式 codegen（CMP-004，本次提交）：internal/compiler——
  compileExpr 分发镜像官方 simpleexp/primaryexp/suffixedexp 决策结构
  （AST 节点逐个对应，后缀链递归重现官方 suffix loop）；算术/位运算/
  移位按官方 immediate/K/no-K 选择规则（codecommutative 交换 flip、
  codebitwise VKINT 常量侧、finishbinexpneg SHRI 负立即数、SHLI 立即数
  在左侧的不对称）；比较全变体（codeorder isSCnumber 立即数路径 +
  isfloat 位、codeeq EQK/EQI、k 位极性经 docondjump 语义核实：
  cond==k → donextjump 跳 JMP 目标、cond!=k → pc++ 越过 JMP）；
  and/or 短路（goiftrue/goiffalse + TESTSET/TEST + LFALSESKIP/LOADTRUE
  物化 + patchlistaux 值/默认双目标 + patchtestreg reg==B 降级）；
  CONCAT 列表合并；名字解析（singlevaraux 前向扫描 + markupval/newupvalue
  → CMP-006 边界显式报错）；全局经 _ENV GETTABUP；表构造（constructor/
  consControl/closelistfield 50-flush/lastlistfield multret/settablesize
  回填 + EXTRAARG 拆分）；调用编码（funcArgs nparams、multret 开放调用、
  luaKSelf 双寄存器预约）；常量折叠（constfolding tonumeral 双侧 +
  validop 拒绝零除数/非整型位运算 + rawarith 全算子 + 浮点结果 NaN/0.0
  拒绝规则 "to avoid problems with -0.0"）；const 消费面单测
  （exp2Const/const2Val/const2Exp——CMP-005 localstat CTC 折叠将消费）。
  验证：expr_test.go 127 测试节点全过、覆盖率 92.0%（setList/
  setTableSize 100%）；golden 纪律——全部先由官方源码人工推导（逐函数
  引注）+ 官方探针（p2.lua 120 指令语料 + p350.lua 350 字段构造）再
  实测复核，5 处不符均裁定为 golden 推导错误（详见验证记录）。
- Phase 4 Compiler 核心（CMP-003，570f86d）：internal/compiler——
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

Phase 4（表达式 codegen，CMP-004，2026-12-13）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出；
  `CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac`：通过。
- `go test -count=1 ./...`：全部 ok（含 internal/compiler 新增
  expr_test.go）。`go test -race ./internal/compiler/`：全绿。
- 覆盖率：internal/compiler **92.0%**（go test -coverprofile 实测；
  Compiler/VM 目标 ≥90% 达标；setList/setTableSize 100%。CMP-003 时
  92.4%——CMP-004 新增 ~2400 行实现使分母增大，仍高于目标线）。
- expr_test.go **127 测试节点**（9 顶层：TestExprCodegenGolden
  ~60 例、TestExprCodegenGlobalName、TestExprCodegenVararg、
  TestExprCodegenBoundaries、TestCompileVarargGate、
  TestExprCodegenCoverageCases ~37 例、TestExprCodegenSetlistFlush、
  TestExprCodegenSetlistExtraarg、TestExp2ConstSurface 16 例）全过。
- 官方探针（2026-12-13）：/tmp/cmp004-probe/ p2.lua 44 个表达式行
  包装为 `local _q = <expr>`，官方 `luac -l -l` 输出 120 指令；
  全表达式形态（算术/位运算/移位/比较/逻辑/拼接/索引/调用/方法调用/
  表构造/折叠）指令选择逐项核对一致。/tmp/cmp004-probe350/
  p350.lua 350 字段构造器：NEWTABLE 0 0 94 ; 350、六次普通 flush
  （nelems 0..250）、末次 SETLIST 0 50 44 ; 300 + EXTRAARG 1——
  与实现逐指令核对一致。
- golden 裁定记录（5 处，全部为 golden 推导错误，实现经官方源码
  复核正确，未迁就测试）：
  1. `0.0 + 0.0` 常量注释：官方 PrintConstant（luac.c:311-313）对
     全数字 sprintf 结果追加 ".0"——整值浮点渲染 "0.0" 而非 "0"；
     我方 NumberToString 与官方一致，golden 初稿转写错误。
  2. `x + 1 * 2` MMBINI sB：int2sc(2) 解码为 2，golden 初稿误抄
     `x + 1` 案例的 sB=1。
  3. VARARG 操作数格式：官方 OP_VARARG 为 "A C" 双字段
     （lopcodes.h:305；disasm_test.go 既有 golden 佐证），golden
     初稿误写三字段。
  4. `x < 1.5` JMP 目标：LOADK 使 JMP 位于 pc2，patchlistaux 对
     非 TESTSET 控制走 dtarget=p_t（LOADTRUE@pc4），sJ = 4-(2+1) = 1
     → "to 5"；golden 初稿误抄整数案例的 "to 4"（其 JMP 在 pc1）。
     经官方 codeorder/condjump/exp2reg/patchlistaux/fixjump 全链路
     重推导 + docondjump/donextjump 语义（lvm.c:1096-1107：
     cond==k → donextjump 跳 JMP 目标；cond!=k → pc++ 越过 JMP）
     复核确认实现正确。
  5. SETLIST nelems 语义：初版 300 字段 golden 误设末次
     nelems=na+tostore=300（EXTRAARG 拆分）；实测 308 指令捕获后
     按官方调用点核对——closelistfield/lastlistfield（lparser.c:
     882-909）传入 cc.na = **已存**计数，flush 序列 nelems
     0/50/.../250 均 ≤255 走普通形式；EXTRAARG 拆分需 setList
     调用时 na>255，即 ≥350 字段（末次 lastlistfield 传 na=300）。
     350 字段 golden 重推导经官方 luac 探针 p350 逐指令核对一致。
- 覆盖扩展用例的 JMP 目标/寄存器轨迹均经官方 luaK_posfix（AND/OR
  concat 链）、luaK_concat（尾接 fixjump 串接）、patchtestreg
  （reg==B 降级 TEST）、freereg（reg >= nreg 守卫——局部寄存器
  不释放）逐一重推导核对（`(x==1) and s`、`(not x) and s`、
  `x and s and t`、`f() and s`、`nil and s`、`nil or s`、
  `t[(x==1)]` 七例全链路手工推导与实测一致）。
- 设计内不可覆盖分支（登记，非缺陷）：intArith MOD/IDIV 错误返回
  （validop 已拒绝零除数）、fixJump "control structure too long"
  （sJ 双边界在 CMP-003 已测 ±16777215/16777216）、codeBinNoK flip
  分支（交换已在前完成）、compileExpr default（switch 穷尽）、
  singleVarAux VConst/upvalue 分支与 storeVar 非索引分支
  （CMP-005/006 语句层消费）、markupVal/newUpvalue（CMP-006）。
  （setList EXTRAARG 拆分分支已由 350 字段测试覆盖——初版误列为
  不可覆盖，经官方调用点核对后更正，见裁定记录第 5 条。）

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