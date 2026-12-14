# ROADMAP — golua54

阶段划分遵循主提示词 §29；阶段依赖允许调整，调整时必须更新本文件与相关 ADR。
验收标准以「实际执行证据」为准（测试输出、差分记录、CI），不接受口头完成。

## 阶段总览

| Phase | 工作内容 | 验收标准 | 状态 |
|---|---|---|---|
| 0 | 环境、Git、Go module、目录、许可证、上游核验、测试设施、CI、CLAUDE.md、路线、架构 ADR | 构建通过、基础测试、文档齐全、初始提交 | **DONE**（2026-12-12，073fd45） |
| 1 | Lexer（全部 token、数字、字符串、长字符串、注释、错误、位置） | 单元测试、边界测试、差分测试、Fuzz | **DONE**（2026-12-12，3100f1c/6e27f5d/0f443f6；LEX-001..011） |
| 2 | Parser / AST / 语义分析 | 合法解析、非法拒绝、作用域/goto/const/close 限制正确 | **DONE**（2026-12-12；PAR-001 AST 11bc57c、PAR-002/003/005 语法 56d49ba/57177aa、PAR-004/006 语义 e7289fb/7244ad2、PAR-007 fuzz/差分 175dfd5、PAR-008 覆盖率签核；parser 96.7%、semantic 94.2%、差分 28/28） |
| 3 | Value / Table / Runtime 基础 | 类型与数值语义差分、Table 差分 | **DONE**（2026-12-13，Value 层：VAL-001..007，internal/value 96.4%、差分 212 例全 PASS，48ecee9/a802003；Table 层：TBL-001..008，internal/table 100.0%、差分 156 行全 PASS、fuzz 1,497,105 execs 0 崩溃，697b1c6；Runtime 基础：RTB-001..006，internal/runtime 98.5%、差分 33/33 行全 PASS、属性 48 种子 × 120 操作，8a935e2/0d73cb9） |
| 4 | Compiler / 基础 VM（范围调整 2026-12-13：Closure/Upvalue/Vararg/多返回/尾调用自 Phase 5 划入，见 docs/TASKS.md «Phase 4» 节） | 逐指令测试、基础程序端到端（含 closure/vararg/尾调用程序） | **DONE**（2026-12-14，VM-006 验收签核c3bdea2；CMP-001 bytecode 核心 1a96c2f、CMP-002 反汇编器+opcodes.md 8b79faa、CMP-003 Compiler 核心 570f86d、CMP-004 表达式 codegen 2f88ea1、CMP-005 语句 codegen a9e90f4、CMP-006 函数/closure codegen + upvalue 解析c3b3f00DONE，internal/compiler 91.6%、函数 golden 14 节点全过 + 差分 26/26（23 单行函数形式逐字节 + 3 多行形状级）与官方 luac -l -l 一致、语句 golden 48 节点全过 + 差分 43/43、表达式 golden 127 节点全过、空 chunk 差分与官方逐字节相等；actvar 截断既有缺陷修复（回归测试固定，官方 listing 核验）；VM-001 寄存器 VM 骨架（internal/vm）DONE（c66736e）——PrecallLua 镜像 luaD_precall LUA_VLCL 分支（ldo.c:623-636）+ Execute 镜像 luaV_execute 骨架（lvm.c:1159-1183）+ OP_RETURN 帧恢复（lvm.c:1724-1744）+ 边界政策（ErrIllegalInstruction），30 测试节点全过，internal/vm 96.4%、internal/runtime 98.6%、全局 95.6%（overview.md §2 依赖调整 internal/vm→bytecode，无环）；VM-002 算术/比较/跳转/表基础 opcode 执行（internal/vm）DONE（5e94d9d）——exec.go dispatch + 算术/比较/表/concat 家族 + tmmeta/objname 元方法与 varinfo，值运算经 internal/value 原语，MMBIN* 配对字跳过/落入语义（lvm.c:1518-1546）、finishget/finishset 链（lvm.c:289-375）、__call 链封顶 maxTagLoop=2000（KI-019）、字符串元表 Phase 8 边界（KI-020）、concat 溢出守卫不可达（KI-021）、varinfo instack 值定位（KI-022）；RETURN0/RETURN1 经差分发现并随本任务完成（luaK_ret lcode.c:208-216 B=nret+1；官方内联快路径 ≡ moveResults/Poscall 逐分支等价）；internal/vm 395 RUN 节点全过 + 差分 TestVMExecDifferential 150 表达式对官方 print 逐行全 PASS（63 跳过文档化）；internal/vm 91.0%、全局 94.7%（达标，分母随新增实现增大仍高于目标线）；VM-003 调用 opcode 执行 + runtime 接线（internal/vm）DONE（cdc9208）——exec_call/exec_for/exec_closure/exec_vararg/exec_setlist/wire 6 新实现文件 + runtime upvalue.go 新与 call.go Precall Lua 分支接线（ErrUnimplemented 边界移除，wire.go 双 seam write-once 注册）+ table SetList；OP_CALL/OP_TAILCALL（precall → Lua 递归 Execute / native inline precallC；B=0 top 计数/C=0 MultRet；TAILCALL 帧复用不增帧 + vararg delta + k=1 先关 upvalue）；FORPREP/FORLOOP 整数+浮点双分支 + TFORPREP/TFORCALL/TFORLOOP（lvm.c:1818-1852 布局逐句）；CLOSURE/GETUPVAL/SETUPVAL/CLOSE（instack/inherit 双分支）；VARARG/VARARGPREP（ltm.c:238-271 双循环逐句）；SETLIST（B=0 top 计数/k=1 EXTRAARG 拼接）；RETURN/TAILCALL k=1 open-upvalue close 实现（tbc = Phase 5 KI-025）；KI-015 复核（2M 层尾调用单帧实测 0.06s；非尾递归 ~10K 层 "stack overflow" 边界完全回卷）；internal/vm 新 5 测试文件 76 RUN 节点（包 471 全过）+ 差分 TestVMCallDifferential 8 程序编译主 chunk 首次端到端对官方 print golden 全 PASS（CMP-005/CMP-006 执行差分补做，注记关闭）；exec_vararg nil 补齐钳制缺陷经测试捕获按 ltm.c:265-268 裁定修复；opcodes.md TFORCALL/TFORLOOP 转写更正 2 处（lparser.c:1561/lvm.c:1847-1849）；internal/vm 90.7%、runtime 98.4%、table 99.6%（达标）；KI-023..025 登记；VM-004 错误展开与装饰 DONE2b4e0e8——装饰链经官方源码+p50/p52 探针核实已完整于真实帧（SavedPc 逐指令 stamped + 编译器 LineInfo/SourceName + raiseRunError isLua 规则 ldebug.c:848-860），唯一缺口 = runtime.callError 缺 funcnamefromcall/varinfo 后缀（探针 p52b-e/q 证明官方附加）→ 第三 seam callExtraNamer（call.go 包变量 + SetCallExtraNamer + callerr.go namer：C 帧裸 p39/p52k、OP_CALL/OP_TAILCALL → getObjName ldebug.c:575-611、OP_TFORCALL → for iterator ldebug.c:628-630、无名 → varinfo fallback ldebug.c:776；CIST_HOOKED/FIN = Phase 5/7/8、元方法 opcode 分支 = Phase 5 tmExec）；exec_error_test.go 编译源 harness 24 RUN 节点（装饰行号 golden 12 例 + callee/尾帧复用 + 栈溢出装饰 + 边界回卷 + 对象身份 + CloseUpvalues + errfunc 真实帧 + Where 真实帧）+ 差分 vm_error_diff_test.go 19 程序 vs 官方 5.4.9 stdout/首行 stderr+exit 全 PASS（xpcall harness 缺陷经差分捕获按 luaB_xpcall 副本调用布局 lbaselib.c:487-501 裁定修复——handler 恒在调用区下方）；internal/vm 90.9%、runtime 97.6%、全局 94.4%（达标）；KI-026 登记（溢出深度：golua54 3 槽帧窗口 ~333K 层 vs 官方 2 槽 ~500K 层，消息/exit 一致）；VM-005 端到端程序语料 DONE9a1f514——共享 tests/harness 包（harness.go Run 编译+执行助手 parser→lexer→compiler.CompileMain→_ENV upvalue 断言→PrecallLua+Execute 经 L.Pcall + NewEnv 注册 natives print/type/error/pcall/xpcall 到 _ENV + IsLuaError/LuaError 判别 + corpus.go 18 程序与官方 golden 单一事实源——natives 镜像官方 builtin：print tostring 渲染+引用类型拒绝/type luaB_type→value.TypeName/error luaB_error:114-124 level+luaL_where 装饰/pcall·xpcall luaB:462-501+finishpcall 副本调用布局）；tests/integration/e2e_test.go TestE2EPrograms 18 子测试（自包含固定官方 golden，无需参考实现）+ tests/differential/vm_prog_diff_test.go TestVMProgramDifferential 18 子测试（实时对照：exit 0→stdout 逐字节、未捕获→首行 stderr 剥前缀+exit 类）全 PASS——golua54 与官方 5.4.9 逐字节一致（float %.14g→0.3/NaN 符号 -nan/错误装饰 local 't'/exit code）；语料覆盖任务线八域+type（算术 int 回绕/位运算/float 混合/2^3^2 右结合/inf/NaN、控制流 truthiness/while/repeat+until 局部/数字 for 负步长浮点步长/通用 for 闭包迭代器、表 构造器/#/嵌套/nil 删除/SETLIST 120 字段多 flush、字符串 拼接/#/比较/转义 \t\n\"\'\\\65\x41\u{48}/长字符串 [[..]][==[..]]==]、closure upvalue 共享计数器、vararg {...} 打包/转发/多返回/括号单值、尾调用 sum(100000) 单帧 KI-015 复核/互递归前向声明、错误 pcall+error level·对象·level0/xpcall handler 替换·直通/未捕获/部分输出、type 全类型名）——逐指令 VM-001..004 单测汇总为执行级 golden 覆盖全部主要 opcode 家族；流程 探针（/tmp/vm005 18 脚本官方实测）→测试（e2e 固定 golden）→实现（harness）→差分（实时）；vm_error_diff_test.go 重构复用共享 natives（单一事实源防漂移，TestVMErrorDifferential 19 程序仍全过）；覆盖率 internal/vm 90.9%/compiler 91.6%/bytecode 100%/value 96.4%/table 99.6%/lexer 98.6%/parser 96.7% 全达标、生产代码全局 94.4%（raw 92.7%——tests/harness 测试支持包无自身单测 per-package profile 显 0% 为测量口径伪象，-coverpkg 消费方归因实测 77.6% 未覆盖为防御性错误路径）；门禁 build/vet/gofmt 清洁、go test ./... 全绿、-race ./tests/... 绿、CGO_ENABLED=0 CLI 通过；语料约束登记（无字符串算术 KI-020/无 goto·<close> Phase 5/无 pairs·next Phase 8/print 拒引用类型）；无新增 KI；VM-006 Phase 4 验收签核c3bdea2——覆盖率实测 compiler 91.6%/vm 90.9%/bytecode 100.0%/value 96.4%/table 99.6%/lexer 98.6%/parser 96.7% 全 §7 目标达标（全局 raw 92.7%/生产代码 94.4%），go test ./... 全绿 + race 清洁 + 差分 191 节点 0 FAIL + build/vet/gofmt/CGO_ENABLED=0 CLI 全绿，opcodes.md 更新至 Phase 4 完成态并登记 Phase 5 边界（tmExec/TBC/goto·label codegen），CMP-001..006 + VM-001..006 全部 DONE） |
| 5 | 完整核心语言（剩余） | 元方法（含 __call/MMBIN 执行）、goto/label codegen、<close> 关闭变量、error 对象细化（level 完整语义/traceback）、协程错误传播 | **进行中**（2026-12-14，CMP-007 goto/label codegen 完成（89c0f72）——单元 golden 5 + 机制 backstop 4、差分 20 例（8 单行逐字节 + 12 多行形状级，含 5 函数 proto）全数一次通过、e2e 语料 p19-p30、parser_diff sem_goto_nested、KI-008 第三边界实测登记、compiler 92.0%/全局 raw 92.8%；VM-007（P0 元方法执行 tmExec 完整）完成（6a4d511）——函数元方法真实调用全接线：callbinTM 算术族/__len/__eq/callOrderTM+LE→LT 回退/__concat fall-through/__index·__newindex 函数分支与链随/tryfuncTM __call 链（OP_CALL/OP_TAILCALL/TFORCALL）、finishget·finishset MAXTAGLOOP=2000、死端错误 funcnamefromcode 镜像（callerr.go namer 全臂）、20 边界 pin 迁移 + 4 机制测试 + 17 例 namer 直测、harness setmetatable fixture、e2e 语料 p31-p38 与差分 38/38 对官方 5.4.9 全 PASS、KI-019/020/023 更新（KI-023 已解决）、internal/vm 90.1%/runtime 90.2%/全局 raw 91.9%/生产 94.0% 达标；CMP-008（<close> codegen）完成（2d3b2c9）——localStat toclose 簿记 + checktoclose OP_TBC 发射（lparser.c:1719-1767，reglevel(toclose) = 变量自身寄存器）、重复 `<close>` backstop、机制侧核验（leaveBlock 块退出 CLOSE / retstat 尾调用抑制 lparser.c:1826 / luaK_finish 全函数 RETURN k=1 lcode.c:1847-1885 / forlist tbc 槽 CMP-005 已在）、goto×`<close>` 交互核实（block_follow last-label nactvar 重置 → 前向跳越声明合法，c11/c16 实测；违例形 p07 官方消息 semantic 已钉）、for 控制变量拒绝属性（p01/p02 golua54 parser 逐字一致）、generic for 第 4 值 tbc 机制（r04/r05）、单元 golden 16 节点（含 protoInstructionLines 主 proto 段隔离助手）+ 差分 18 例（8 单行逐字节 close1-8 + 8 多行形状级 mlclose1-8 + 2 函数逐字节 fn-close1/2）一次通过、boundaries[] 清零——compiler 侧 Phase 5 边界 exhausted、compiler 91.9%（1402/1525）/全局 raw 91.9%（5285/5750）/生产 93.9%（5285/5626）达标、KI-025 codegen 部分解决（运行时 = VM-008，含原文 for-属性非法语法示例更正）；剩余 VM-008（<close> 执行）→ VM-009（error 对象细化）；协程错误传播属 Phase 6） |
| 6 | Coroutine | yield/resume/close、嵌套、错误、Root | TODO |
| 7 | GC | Root、弱表、Ephemeron、Finalizer、增量/分代、复活 | TODO |
| 8 | 标准库 | 函数级兼容矩阵、测试、平台限制记录 | TODO |
| 9 | Bytecode 互操作 | 官方双向执行、反汇编、非法输入验证 | TODO |
| 10 | Go API / CLI / REPL | 示例、嵌入、CLI、资源预算测试 | TODO |
| 11 | 兼容性完善 | 官方套件、差分、Fuzz、跨平台、全部差异记录 | TODO |
| 12 | 性能、安全、发布 | Profiling、审计、文档/API、构建、RC、最终验收 | TODO |

## 里程碑与 SemVer（项目版本独立于 Lua 版本）

- **v0.1** — 基础工程 + Lexer + Parser（Phase 0–2）
- **v0.2** — Compiler + 基础 VM（Phase 3–4）
- **v0.3** — 核心语言完整（Phase 5）
- **v0.4** — Closure / Metatable / Coroutine（Phase 5–6）
- **v0.5** — GC（Phase 7）
- **v0.6** — 标准库（Phase 8）
- **v0.7** — API / CLI（Phase 10）
- **v0.8** — 字节码互操作（Phase 9）
- **v0.9** — 稳定性与性能（Phase 11）
- **v1.0** — 最终验收（Phase 12；未验收不得宣称）

## 当前计划

见 `docs/PROGRESS.md` 的 «Next Action» 与 `docs/TASKS.md` 中状态为
TODO/IN_PROGRESS 的任务（按依赖与优先级排序）。

## 依赖说明

- Phase 1–2 不依赖官方参考实现即可开发（单元测试依据手册）；
  差分测试依赖 `scripts/setup-reference.sh` 构建的官方 5.4.9（已授权，
  见 docs/compatibility/upstream.md）。
- Phase 9（字节码互操作）依赖 Phase 4 的 Compiler/VM 与官方 luac。
- 发布（release）依赖 CI 全绿与授权推送；远程推送须用户授权。