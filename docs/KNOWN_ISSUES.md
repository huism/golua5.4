# KNOWN_ISSUES — golua54

登记：缺陷、不兼容、平台限制、性能问题、临时实现、技术债。
格式：编号（KI-xxx）、类别、描述、影响、状态、关联任务。

## 设计边界（非缺陷，但必须记录）

| 编号 | 类别 | 描述 | 状态 |
|---|---|---|---|
| KI-001 | 边界 | 不支持 Lua C ABI / 原生 C 动态扩展加载（`package.loadlib` 将返回明确错误）。这是规范明确边界，不伪造成功。 | 设计决定（ADR-0010） |
| KI-002 | 边界 | 「禁用部分标准库」不构成完整沙箱；严格隔离需独立进程 + OS 级保护。Lua 管理内存 ≠ Go 进程硬内存限制。 | 设计决定（ADR-0010） |
| KI-003 | 限制 | 早期阶段：CLI 入口为明确报错的占位；语言功能按阶段实现（Phase 1 词法分析已完成，见 docs/TASKS.md LEX-001..011）。 | 进行中（Phase 2+） |
| KI-004 | 偏差（实践不可达） | 官方 llex.c save() 在词法缓冲达到 MAX_SIZE/2 时报 "lexical element too long"（token 0，无 near；64 位下 MAX_SIZE = LUA_MAXINTEGER = 2^63-1，故阈值 2^62-1 字节，llimits.h:44、llex.c:62）。golua54 未实现该上限：Go 切片分配限制先行生效，实际不可达。资源限制层（ADR-0010 / SEC 任务）将提供可配置的 chunk 大小上限。 | 已登记（Phase 1，2026-12-12） |
| KI-005 | 保真度说明（非缺陷） | 官方 lua_strx2number（lobject.c）解析十六进制浮点指数时 `exp1` 为 int32，溢出属 C 标准未定义行为。golua54 采用饱和策略：指数累加以 1<<62 封顶（satExp），缩放用 ldexpSat/floorLog2，与参考实现（gcc -O2 + glibc）实测行为一致，并由 number_test.go 固定（如 `0x1p2147483648` → +inf、`0x1p-2147483648` → 0）。internal/lexer 与 internal/value 的 Str2Num 共用同一策略（value 侧另以 2^20 封顶保证 math.Ldexp 的 int 转换在 32 位平台可移植；探针 p25 核实 ±inf/±0 与符号保持）。这是对 UB 的文档化选择，不是对参考行为的偏差。 | 已登记（Phase 1，2026-12-12；Phase 3 扩展至 internal/value） |
| KI-006 | 偏差（仅嵌入 API 极端边界） | Parser 递归深度基线：官方 enterlevel 共享解释器 C 调用计数（luaE_incCstack），CLI（lua.c/luac.c）将编译包在 lua_pcall(pmain) 中 → 基线 1；直接调用 load API 的嵌入方官方基线为 0。golua54 的 parser.Parse 固定基线 1（与 CLI 一致；公开 load API 尚未实现）。影响：直接嵌入方在 199/200 层极端嵌套边界上比官方晚一层报错。若未来 load API 采用基线 0，需同步调整。 | 已登记（Phase 2，2026-12-12） |
| KI-007 | 偏差（实践不可达） | 官方 lparser.c:856/943 errorlimit "too many items in a constructor (limit is %d) in %s"：记录字段上限 MAX_INT、总项数上限 INT_MAX/2（luaX_syntaxerror，带 near 与行号）。golua54 未实现该上限：Go 切片增长限制先行生效，需 GB 级源码才可能触发，实践不可达。资源限制层（ADR-0010 / SEC 任务）将提供可配置的 chunk 大小上限。 | 已登记（Phase 2，2026-12-12） |
| KI-008 | 偏差（AST 观测等价，仅连续 label 边界） | 官方 labelstat（lparser.c:1462-1463）贪心跳过后续 `;`/`::` 空语句（递归 statement，每层 enterlevel），随后 checkrepeated/createlabel。golua54 省略该跳过：这些语句在两种实现中都按源序进入 Stats（AST 观测等价）。两处边界差异：(1) 199+ 条连续 label 语句时官方递归深度增加、更早触发 "C stack overflow"；(2) **连续重复 label 的行号**——官方贪心跳过使内层（后一条）label 先 createlabel，外层 checkrepeated 找到它，报 "already defined on line <内层行>"（实测 `::x::\n::x::` → "on line 2"）；golua54 按源序先建外层 label，报 "on line <外层行>"（→ "on line 1"）。被语句隔开的重复 label（常见情形）两者一致（semantic_integration_test.go 固定）。label 重复/可见性检查属 PAR-006。 | 已登记（Phase 2，2026-12-12；PAR-006 接线后补充行号差异） |
| KI-009 | 偏差（仅 MAXVARS 极端边界） | 官方 fornum/forlist（lparser.c:1574-1577、1601-1606）在 `=`/`in` 前声明 3/4 个隐藏 `"(for state)"` 局部 + 可见控制变量，均计入 MAXVARS（new_localvar checklimit 按 dyd->actvar 计数）。golua54 语义分析仅建模可见控制变量（隐藏状态寄存器属 codegen 内部），故 for 循环对 MAXVARS 少计 3（fornum）/4（forlist）。影响：仅当 for 循环恰位于 200 局部上限边界（如 197 用户局部 + fornum，官方 201 报错而 golua54 198 不报）时漏报；常见情形无影响。可见控制变量的作用域/遮蔽/break 解析均正确。 | 已登记（Phase 2，2026-12-12，PAR-006） |
| KI-010 | 偏差（浮点保真度风险） | `internal/value.Pow` 使用 Go math.Pow，与 glibc pow 在罕见输入上可能相差 1 ulp（两者实现不同）。NaN 符号位已按参考实现实测对齐（probes p16-p24，2026-12-12）：y==2 走 x*x 硬件路径；NaN 指数 → -nan；有限负底数 × 非整指数（C99 domain error）→ -nan；NaN 底数除奇整数指数（+nan）外 → -nan；无限底数 Go 与 glibc 实测一致，无需特判。残余风险：未实测组合（如 NaN 底数 × 巨大整数指数）仍可能符号不一致。门禁：testdata/scripts/value_diff/exprs.txt 差分测试，任何 mismatch 必须先调查再固定。 | 已登记（Phase 3，2026-12-12，VAL） |
| KI-011 | 偏差（locale，实践不可达） | 官方数值解析/格式化经 C strtod/printf 受 locale 小数点影响（lua_getlocaledecpoint）；golua54 恒用 '.' 与 C isspace 集合（number.go 头注）。官方 CLI（lua.c/luac.c）不调用 setlocale，默认 C locale 下两者一致；仅当嵌入方自行 setlocale 非 C locale 时才可能出现差异。Go strconv 本身 locale 无关。 | 已登记（Phase 3，2026-12-12，VAL） |
| KI-012 | 偏差（死键清理时机，布局/历史相关） | 官方 hash 部分的死节点（键保留、值 nil，luaH_finishset 节点保留）在 hash 满触发 rehash 时清除；golua54 在数组扩容（growFor）时清除。清除本身不可观测（手册未规定 next(t, 已删除键) 的行为，两实现均可能报错或返回保留的旧节点）；可观测差异仅在「删除键后以该已删除键调用 next」这类手册契约之外的用法上，且取决于双方的布局/操作历史。语料 t3（单键表死键保留 + 恢复）两实现一致；t22（p34：删 5..8 后插入 9）一致。 | 已登记（Phase 3，2026-12-13，TBL） |
| KI-013 | 偏差（# 边界选择，仅收缩历史后可见） | `#t` 对带洞表返回某个「有效边界」（手册 §3.4.6：n 为 0 或 t[n] 非 nil 且 t[n+1] 为 nil；边界不唯一）。官方 luaH_getn 用 t->alimit 提示缓存选择返回哪个边界（三种情形 + limitequalsasize/realasize/ispow2 特例，ltable.c:633-712）；golua54 已完整复刻该提示状态机（alimit/alimitReal 字段 + Len 三分支 + binsearch/hashSearch，与语料 t4/t25-t28 及探针 p28/p29/p33/p34 逐例核实）。**残余差异**：golua54 数组部分从不收缩（官方 luaH_resize 收缩是纯分配优化），故在官方经历「大量删除 → hash 满 rehash 收缩数组」的历史后，两侧可能返回不同的边界——两者都是手册意义下的有效边界。语料 t4 行 117 实证了提示选择边界的行为（首次 LEN 经 binsearch 缓存 alimit=5，删除洞后第二次 LEN 经情形 (2) 返回 5 而非 3）。 | 已登记（Phase 3，2026-12-13，TBL） |
| KI-014 | 偏差（实践不可达） | 官方 "table overflow"（setnodevector 在 MAXHBITS 处的检查，ltable.c:120-127）在 golua54 不可达：hash 部分用 Go map 承载，随运行时内存增长直至 runtime 拒绝（fatal，无法 recover）。数组部分另有 maxArrayCap = 2^24 的保守上限（约 512 MB 槽位，需 ~2^24 个稠密整数键才触及，与官方内存驱动上限 MAXASIZE 量级相当）。资源限制层（ADR-0010 / SEC 任务）将提供可配置的表大小上限，届时对齐官方溢出语义。 | 已登记（Phase 3，2026-12-13，TBL） |
| KI-015 | 探针事实（官方行为，影响测试设计） | 官方 `return f()` 编译为 OP_TCALL（尾调用，ldo.c luaD_call → 复用当前帧）：朴素递归深度无界、栈恒定不溢出（探针 p40f：2,000,000 层尾调用正常返回）；栈溢出探针必须用**非尾递归**（如 `return 1 + f()`），溢出消息 "stack overflow" 由最内层 Lua 帧行号装饰（p40f："p40f.lua:4: stack overflow"）。golua54 runtime 差分测试的 STACKOVF 用例按此构造。Phase 4 VM 实现 OP_TCALL 时须复核此事实（尾调用不增加帧深度、不触发 C 预算）。 | 已登记（Phase 3，2026-12-13，RTB-004/006） |
| KI-016 | 偏差（仅 CLI 极端边界，基线偏移观测） | 官方 CLI 的 nCcalls 基线存在未完全解释的偏移：探针 p41b 中脚本计数递归在 n=197 触发 "C stack overflow"（按静态分析预测 198–200；CLI 基线记账——主 pcall + do 函数 + 解析器共享 luaE_incCstack，与 KI-006 同族——未逐项核实）。golua54 runtime 从 0 起计、恰在第 200 次 Call 触发（单元阈值测试 199/200/201/219/220 固定，lstate.c:170 checkCstack 逐例核实：201..219 为溢出处理窗口、≥220 → "error in error handling"）。缓解：差分测试 CDEPTH 采用远离边界的阈值（150 成功 / 300 溢出），不依赖精确触发点。嵌入方直接经 load API（基线 0）时官方亦为 200 触发。 | 已登记（Phase 3，2026-12-13，RTB-005/006） |
| KI-017 | 偏差（内存策略，非行为） | 官方 luaD_pcall 在错误返回后调用 luaD_shrinkstack（ldo.c:990）收缩栈；golua54 的保护边界**从不收缩**栈（pcall.go 文档注明）。可观测差异仅为溢出/深嵌套错误后的内存占用（栈容量停留在峰值），不影响任何行为语义（top/帧/nCcalls 恢复完全一致，属性测试与差分逐行核实）。Phase 12（SEC）设定资源上限时一并评估是否复刻收缩策略。 | 已登记（Phase 3，2026-12-13，RTB-006） |
| KI-018 | 偏差（AST 观测等价，指令形状不同） | 官方 test_then_block（lparser.c:1650）的特判 break 路径以 **THEN 后第一个 token 是否为 TK_BREAK** 为条件；显式 `;`（空语句）使块转入常规路径（goiftrue，jump-when-false，TEST k=0）。golua54 的 parser 丢弃空语句（internal/parser），`;` 在 AST 层不可见——`then break` 与 `then ; break` 的 Then.Stats[0] 均为 BreakStmt，两种写法都进入特判路径（goiffalse，jump-when-true，TEST k=1）。影响：`if x then ; break` 的指令形状不同（官方 7 条：TEST 0 0 + 3×JMP 含 finalTarget 链压缩；golua54 6 条：TEST 0 1 + 2×JMP），控制流语义逐指令核实一致（x 真→break 退出，x 假→回跳 body top）。官方差分语料因此排除 `; break` 脚本；形状由 internal/compiler 的 TestSemibreakSpecialPath 固定。 | 已登记（Phase 4，2026-12-13，CMP-005） |
| KI-019 | 偏差（循环/不终止元方法链） | 官方 __call 链跟随经 luaD_precall 的 `goto retry` 循环（ldo.c:615-641）+ tryfuncTM（ldo.c:438-450：每跳取一层 __call 替换函数槽、top++ 压一槽）——**无封顶**：循环 __call（如 metatable{__add=t, __call=t}，`t+1`）持续吃内存直至挂起/OOM，无专门错误（探针核实：timeout SIGTERM，exit 143）。golua54 tmExec 对 __call 链行走以 maxTagLoop=2000 封顶（官方 MAXTAGLOOP 值 lvm.c:49，与 __index/__newindex 链封顶一致），报 "'__call' chain too long; possible loop"（消息形式借用官方封顶消息，lvm.c:321/374）。影响：仅循环/自指元方法链——官方挂起，golua54 报错终止；合法有限链两侧一致（TestExecTmNonFunction 8 例对照官方探针核实 golden：__add=5 → "attempt to call a number value (metamethod 'add')"、__name 改名、__call 函数 = Phase 5 边界等）。 | 已登记（Phase 4，2026-12-14，VM-002） |
| KI-020 | 边界（Phase 8 stdlib，错误消息可观测偏差） | 官方字符串库为字符串安装元表（lstrlib.c:257-299：stringmetamethods __index 占位 + tonum/trymt/arith 族 C 元方法）——数字字符串在算术中强制转换（`"1"+1` == 2、`"1"+"2.5"` == 3.5，探针核实），非数字字符串算术错误走 "attempt to \<op\> a '\<t1\>' with a '\<t2\>'" 消息形式（trymt，lstrlib.c:281-282；探针：`("s")+("t")` → "attempt to add a 'string' with a 'string'"、`("s")+1` → "...'string' with a 'number'"、`1+("s")` → "...'number' with a 'string'"——操作数类型顺序保留）。golua54 Phase 4 无字符串元表：字符串算术快路径失败 → 落入 MMBIN* → opinterror "attempt to perform arithmetic on a string value"（+varinfo 后缀）。varinfo 机制两侧一致（exec_varinfo_test.go "constant name" 例文档化双消息形式）。Phase 8 字符串库安装元表后对齐。 | 已登记（Phase 4，2026-12-14，VM-002） |
| KI-021 | 偏差（实践不可达） | 官方 luaV_concat 收集长度时检查 `l >= MAX_SIZE - sizeof(TString) - tl`（lvm.c:671-675）报 "string length overflow"（luaG_runerror）；64 位下 MAX_SIZE = LUA_MAXINTEGER = 2^63-1（llimits.h，同 KI-004 族）。golua54 字符串为 Go 切片承载，该守卫不可达（Go 分配限制先行生效，需 ~2^63 字节才可能触及）。资源限制层（ADR-0010 / SEC 任务）将提供可配置字符串长度上限，届时对齐官方溢出语义。 | 已登记（Phase 4，2026-12-14，VM-002） |
| KI-022 | 偏差（varinfo 寄存器定位，仅边界情形） | 官方 varinfo（ldebug.c:732-745）三级定位被责操作数：getupvalname（upvalue 单元指针匹配，ldebug.c:706-717）→ instack（ldebug.c:690-698：**栈槽地址比较** `o == s2v(base+pos)`，精确命中被责槽）→ getobjname。golua54 VM 错误函数接收值而非槽地址，instack 以值定位替代：引用类型用对象指针身份、立即数用值相等。可观测偏差（exec_varinfo_test.go 头注文档化）：(1) 两槽持同一对象/相等立即数时，较早槽可能遮蔽真实写入寄存器（官方地址比较不遮蔽）；(2) NaN 立即数在 golua54 永不匹配（Go NaN≠NaN；官方地址比较恒命中）。常见路径（具名局部/字符串常量/字段/整数索引/全局 _ENV/方法/upvalue）与官方探针逐项一致（varinfo 端到端 12 例 + TestExecTmNonFunction 8 例，golden 先人工推导后探针核实）。 | 已登记（Phase 4，2026-12-14，VM-002） |

## 缺陷

（暂无。发现即登记：KI-xxx、最小复现、官方行为对比、关联 TASKS ID。）

## 平台差异记录

（暂无。随标准库/OS 模块开发记录，如 `os.execute`、文件锁、路径分隔符等。）

## 性能问题

（暂无。NOT MEASURED——尚无 benchmark。）

## 临时实现 / 技术债

| 编号 | 描述 | 关联 |
|---|---|---|
| TD-001 | Value 表示采用显式 tagged struct（32 字节级），非 NaN-boxing；性能优化留待 ADR 修订（需评估 unsafe 或 math.Float64bits 方案）。 | ADR-0002 |
| TD-002 | 协程采用显式 VM 状态机；native 函数重入 Lua 的调用栈语义需在 Phase 6 前细化验证。 | ADR-0005 |