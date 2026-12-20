# GC / 内存统计口径兼容记录（Lua 5.4.9 基准）

本文件文档化 golua54 与官方 5.4.9 在 **GC 内存统计口径** 上的差异
（GC-007 文档化责任落地，2026-12-15）。逐项登记与 KNOWN_ISSUES TD-005
交叉引用；架构决策见 ADR-0004；实现证据见 TASKS «Phase 7» GC-001..007。

## 官方口径（基准）

- `gettotalbytes(g) = g->totalbytes + g->GCdebt`（lstate.h:394）；
  `luaE_setdebt` 守恒重置（lstate.c:89-95，void + MAX_LMEM 下溢钳制）。
- `collectgarbage("count")` = `totalbytes >> 10`（KB 整数部分）+
  `countb & 0x3ff` 分数部分 / 1024（lbaselib.c GCCOUNT 臂，lapi.c
  LUA_GCCOUNT/GCCOUNTB）——报告 **Lua 管理的内存**，非 Go 进程 RSS。
- 对象字节估算：`sizelstring`/`sizetable`/`sizeLclosure`/`sizeudata` 等
  按真实 C 结构大小（含对齐/padding）；interned 字符串经 stringtable
  共享（同内容多引用只计一次）。
- State close 终态：`lua_assert(gettotalbytes(g) == sizeof(LG))`
  （close_state，lstate.c）——拆毁后账目恰归主块自身大小。

## golua54 口径

- `Ledger.Total() = TotalBytes + GCDebt`（gc 包，lmem.c/lstate.h 镜像）；
  `Add`/`Del`/`SetDebt` 逐字镜像（lmem.c:212/187/154 + lstate.c:89-95）。
- `collectgarbage("count")` 镜像官方 KB 拆分算术（k = Total>>10、
  分数 = Total&0x3ff → /1024.0）——**算术口径一致，绝对值因结构估算
  而不同**（见下）。可移植形状 golden：m03（分配增长 + collect 保持
  可达堆 + type=number）；绝对值对照 golden：cg06（官方 21.47KB vs
  golua54 自有值——登记偏差，非可移植期望）。
- 对象字节 = **结构估算**（`sizeOfObject` 每类型函数，参照官方
  sizelstring/sizetable 量级）——官方 C 结构大小在 Go 侧无对应物。
- State close 终态镜像：`freeAllObjects` 后 ledger 归 **NewState 基线**
  （除主线程 threadObj 簿记外全部去账）——官方
  `gettotalbytes == sizeof(LG)` 断言的等价物（gc007_close_test.go
  `gc007AssertCleanTeardown` ×11 测试钉死：ledger==基线 + 链上仅余
  主线程）。物理回收 = Go GC：close 后 host 丢弃 State 引用 →
  L↔Group 循环不可达 → Go 回收（pprof 测法登记 ADR-0004 Validation，
  嵌入方验收测法）。

## 口径偏差登记（TD-005 汇总）

| # | 偏差 | 官方机制 | golua54 口径 | 可观测性 |
|---|---|---|---|---|
| 1 | proto 字节不簿记 | proto 经 luaM 分配簿记 | bytecode⊥runtime 导入方向——proto 不链入 allgc；字面量经 lazy net/遍历链入，proto 自身物理回收由 Go GC 兜底 | count 偏低（proto 字节缺席）；语义无差异 |
| 2 | 未链对象不可见 | 全部 luaM 分配即链入+簿记 | host 纯构造器产物/从未被 Lua 见过的对象不链入 → Lua GC 不可见（语义恒正确：不可达 ⇒ 不可复活） | count 偏低；Go GC 兜底物理回收 |
| 3 | 字符串键按内容存储 | interned TString——节点键指针保身份，同内容共享一份 | 无 interning——keyStr 规范化按内容比较；**GC-009 更新（502abf0）**：hkeysObj 平行切片保留键值出生对象（append 写入/覆写保留首键 = node-key 语义），四条键读取路径经 iscleared 字符串臂标记（lgc.c:186-193）；IsLinked 门——未链裸常量保持项 2 口径不可见 | 键对象存活与官方一致（gc009 电池 + wk01 golden true×3）；interned 共享节省缺席 → count 偏高（KI-047）；GC-012 评估（2026-12-20）：interning 维持暂缓——见 «GC-012 Interning 评估» 节 |
| 4 | 栈增长不重簿记 | reallocstack 调整 GCdebt | Go 切片按需增长，无 GCdebt 调整 | 大栈场景 count 偏低 |
| 5 | 主线程豁免机制 | 恒 root（restartcollection traversepush + atomic markobject + freeallobjects deletelist 显式豁免）；luaC_fix（lgc.c:243-251）= 内部字符串专用（fixedgc 链） | 恒 root 镜像正确；fixedgc 链无对应物（无 interned 永久字符串——字符串是普通 allgc 对象） | 无行为差异；close 后 fixedgc deletelist/strt.nuse==0 断言无对应（等价不变量 = 链上仅余主线程） |
| 6 | registry/全局元表 root 缺席 | registry + g->mt[] 为 atomic root | registry 属 Phase 8；全局元表（host 持有 Go 对象）root 缺席 | Phase 8 接线后复评 |
| 7 | size = 结构估算 | sizelstring/sizetable 等真实 C 结构大小 | sizeOfObject 每类型估算 | count 绝对值不可移植比较（cg06 golden 登记）；**GC-003 增补**：count 脚本可观察化（gc06/m03 goldens）——形状可移植、绝对值登记；**GC-008/GC-009 调查增补（2026-12-19）**：薄边际断言首个套件级可观测面——gc.lua:201 dosteps pacing 窗（KI-048）/gc.lua:487 残差 1KB 容差（KI-049）；步进引擎算术经 C harness ground truth 验证忠实镜像；**GC-010 口径研究结论（2026-12-20，ADR-0012）**：维持统一保守口径（pacing 与预算共用本估算），双口径分离暂不实施，复评触发器四项登记（pacing 失败面扩大/预算校准需求/interning 落地/raise-site 矩阵重走） |
| 8 | 初始 debt | newstate GCdebt=0（lstate.c:406——链入后归零） | NewState 起 GCdebt=1544（threadObj 急切链簿记） | 仅 pacing 分歧（首 cycle 启动时机），无可观测输出差异 |
| 9 | exec_closure top raise | checkGC 前钩仅 debt>0 时抬 top（luaC_condGC 宏守卫，lvm.c:1140） | SetTopUnfilled(ra+1) 在 CheckGC 前无条件 | parked 时不步但 top 仍抬；后续指令均自会重设 top，无可观测差异（保守向） |

另有登记（非 TD-005，DOC-001 审计归属）：**KI-017**——官方 luaD_pcall
错误返回后调 luaD_shrinkstack（ldo.c:989）收缩栈。原登记称 golua54
保护边界**从不收缩**且「不影响任何行为语义」——**该判断被官方套件
推翻**：errors.lua:504-506（"repeated stack overflows"）以行为区分
——不收缩时第二次溢出落入 growStack 的 already-handling 臂
（ldo.c:271-277），报 "error in error handling" 而非 "stack
overflow"。**已修复（2026-12-19，06b58d9）**：stackInUse 镜像
stackinuse（ldo.c:302-314）+ shrinkStack 镜像 luaD_shrinkstack
（ldo.c:324-341——仅 cap 内且 >3× live 时收缩、降到 2×）；收缩点 =
luaD_pcall 错误臂（ldo.c:989）+ finishpcallk 错误臂（ldo.c:710——
yield 臂不收缩）+ GC atomic 阶段 traversethread（lgc.c:648，
emergency cycle 跳过）；growStack 的 CheckGC 前移到增长之前
（ldo.h:40-60）。errors.lua 全文件通过（rc=0）；shrink_test.go 钉
几何/规则表/边界恢复 e2e/GC 站点臂。全文见 KNOWN_ISSUES.md KI-017 行。

## close 后口径（GC-007 增补）

- `CloseState` 后 ledger 归 NewState 基线——官方
  `gettotalbytes == sizeof(LG)` 断言镜像；链上仅余主线程。
- 官方 `deletelist` 无 splice（freeobj 后留悬挂 allgc 头指针，因状态
  随即拆毁故无害）；golua54 `Group.DeleteList` splice + 去簿记 + 放
  载体引用——可观终态一致且链清洁（`g.AllGC == limit`）。TD-005 登记。
- partial-state 分支（completestate = ttisnil(&g->nilvalue)）无对应：
  golua54 newState 无中途失败态（Go 分配成功或 panic）。TD-005 登记。
- 主块 `frealloc`（sizeof(LG)）= Go GC 职责；`luai_userstateclose`
  用户宏无对应。
- 双重 `lua_close` 官方未定义；golua54 安全 no-op（二次 close 见空表
  立停，簿记不变）——保守向，TD-005 登记。

## 字符串创建计费与键存活（GC-008/GC-009/GC-010 增补，2026-12-19/20）

- **创建计费（GC-008，2853849；GC-010 接线完成，16bed46）**：官方
  luaS_newlstr 未命中臂 → createstrobj → luaC_newobj →
  `GCdebt += sizelstring(l)`（lmem.c:212；lstring.h:26）+ 急切链入
  allgc（lgc.c:258-268）。golua54 `State.NewString` 镜像：value.Str +
  Link（IsLinked 守卫去重 lazy net → 每字符串恰计费一次）。接线：
  GC-008 覆盖 string 库（basic/find/format/gsub/pack）+ OP_CONCAT +
  base/render；**GC-010（16bed46）完成余站**——io/table/utf8/debug/os/
  coroutine/math/base 余部/runtime（2026-12-19 审计枚举 io 28/table 8/
  utf8 7/debug 21/os 12/coroutine 6/math 4/runtime 13/lexer；接线 diff
  审计为权威站点清单——另发现 tolstring 槽替换、注册键、错误装饰路径
  等静态枚举外站点）。每个接线站点携 GC-010 注释标记。
- **未接线站点登记（零创建依据，GC-010）**：utf8.codes 迭代器——官方
  iter_codes 推送原始字符串（lua_pushvalue，lutf8lib.c:265——零创建零
  计费，library.go:516 内联依据）；string.gmatch 闭包——upvalue 捕获
  既有字符串（lstrlib.c:859-865，每调用零创建，gmatch.go:70 内联依据）；
  lexer token 文本——编译期常量经 proto K 由闭包创建交接 chokepoint
  注册（TD-005(1)/(2) 口径），无运行期计费站点。
- **验证电池（GC-010，dbf1095）**：tests/integration/gc010_billing_test.go
  ——逐站点精确 delta（type/math.type/utf8.char 单码点臂/utf8.len
  tolstring 槽/RaiseRunError/OpenBase 26×104+171=2875；8/8）；
  tests/differential/gc010_billing_diff_test.go——行为平价（嵌入确定性
  探针对官方 5.4.9 字节级一致，2026-12-20 实测）；套件上下文 =
  scripts/test-conformance.sh EXIT 0 + TestVarargGCRaise（计费-pacing
  回归钉，fd8de55——stale-top 危害双侧验证）。
- **键存活（GC-009，502abf0）**：官方节点键指针 = TString 对象（节点
  保留键身份），iscleared 字符串臂（lgc.c:186-193）在每条键读取路径
  标记。golua54 hkeysObj 平行切片保留出生对象（覆写保留首键 = node-key
  语义，luaH_finishset 只更新值）+ 四路径标记（强表 markkey 镜像 /
  traverseweakvalue markkey / traverseephemeron 字符串子臂 /
  clearbykeys clearedKey(Ref)）。未链常量（value.Str 直建）经 IsLinked
  门保持不可见（项 2 口径）——零簿记移动（gc009 测试钉）。
- **薄边际断言（调查结论，KI-048/KI-049；全套件分类见下节）**：
  gc.lua:201 dosteps 关系与 :487 残差容差为官方精确字节簿记产物——
  C harness（liblua.a 静态链 + G(L) 探针）ground truth：官方 d₁≈−2882
  ∈ (−4096,−2048]（setpause 负 debt 与表创建 +20.5KB 实际计费几乎
  相消）；golua54 结构计费 ≈367B/表 → d₁>0 → dosteps(2)=1。步进引擎
  算术（GCSTEP 累积/setdebt 守恒/condGC 门/incstep/setpause/fullinc/
  LUAI 常量）逐项验证为忠实镜像——分歧纯为输入口径（项 3/项 7）。
  官方 :487 自身宿主上下文敏感（CLI 0.68 vs harness 宿主 1.93）。
  口径分离研究结论 = **ADR-0012**（维持统一保守口径，复评触发器登记）。

## 薄边际断言分类（GC-010 口径研究，2026-12-20）

官方 5.4.9 测试套件中 pacing/计费敏感的断言全量分类（逐条实测归属；
薄边际面 = 仅 gc.lua:201/:487 两处，均已登记）：

| 位置 | 断言 | 分类 | golua54 状态 |
|---|---|---|---|
| gc.lua:201 | `dosteps(10) < dosteps(2)` step 计数关系（`if not _port` 守卫——仅 standalone 触发） | **薄窗**——step 计数算术（TD-005(7) 表计费 367B vs 官方 ≈68B → d₁ 符号翻转） | standalone FAIL（KI-048 登记）；套件上下文 PASS |
| gc.lua:487 | `collectgarbage("count") <= m + 1` 1KB 残差容差（弱表块尾 "everything collected"） | **薄边际**——count 残差；官方自身宿主敏感（CLI 0.68 ✓ / luaL_dofile 宿主 1.93 ✗） | suite-basic FAIL（KI-049 登记；CLI 实测 1.03 超 0.03KB） |
| gc.lua:473/475-476 | 弱表 count 窗口 `> m+2^13` / `[m+2^12, m+2^13)` | 稳健——MB 级边际 ≫ 字节级口径差 | PASS（GC-009 后：c1−m=8193.86/c2−m=4096.93 vs 官方 8192.63/4096.59） |
| gc.lua:205-207 | `dosteps(20000) == 1` + step(20000)==true ×2 | 稳健——巨预算 ≫ 任何 debt 量级 | PASS |
| api.lua:833-857 | ±1KB/±4KB count 边界（userdata 收集时机族） | 薄边际但 **INACTIVE**——testC 模块门控（C-ABI 边界 KI-001，套件正常模式 T=nil） | SKIP（conformance 登记） |
| api.lua:1322-1324 | gcinfo 断言（官方已注释掉） | INACTIVE | N/A |
| events.lua:385-392 | 单次默认 `collectgarbage("step")` + 存活断言（"bug in 5.4" 循环元表） | 稳健——pacing nudge 非 step 计数算术 | PASS（events.lua 唯一 FAIL :464 = KI-042） |
| gengc.lua | step(0) 探针 + age 断言（`not T or` 门控） | 稳健——age 断言 T 门控不活动；分代引擎 GC-004 落地 | PASS |
| all.lua:109-119 | showmem count——仅展示无断言 | 稳健——输出值异但退出状态不受影响 | PASS（trailer 判定） |

分类结论：pacing/计费可观察面的薄边际收敛于 :201/:487 两处已登记
偏差；其余 count/step 观察或为 MB 级边际、或巨预算、或门控不活动、
或仅展示。口径分离研究（pacing 估算 vs SEC-002 预算测量）= ADR-0012。

## Step/Raise 站点矩阵（GC-011 复核，2026-12-20）

ADR-0012 触发器 4 落实（GC-010 计费面变化 → GC step 落点全量重走）。
官方 5.4.9 step 站点全集（22 处 debt-gated 机会 + 非 debt-gated 面）
逐行源码核验（ldo.h:26-58 宏族；`luaD_checkstackaux` 触发
`stack_last - top <= n`，pre 仅在增长路径执行——正常构建 else 臂
`condmovestack = ((void)0)`（llimits.h:366），非增长路径恒不步；
`checkstackp`/`luaD_checkstack` pre 空 = **never steps**；
`checkstackGCp`/`checkstackGC` pre = `luaC_checkGC` = 增长路径步、
debt>0 门（lgc.h:167-169））。结论：**无缺失站点**；三族 pacing 级
分歧登记（TD-005(10)-(12)），全部保守向或非循环路径，可观测输出
零差异。

### 官方站点 → golua54 对照

| # | 官方站点（源码行号核验） | 性质 | golua54 对照 | 判定 |
|---|---|---|---|---|
| 1 | OP_NEWTABLE lvm.c:1380 无条件 `top=ra+1`（luaH_new 前，"correct top in case of emergency GC"）+ :1385 `checkGC(ra+1)` | VM debt-gated | exec_table.go:468-482：CheckMemory → New → JoinTable → Set → SetTopUnfilled(ra+1) → CheckGC | ✓ 镜像（raise 时点差：官方分配前抬 top = emergency GC 保护；golua54 分配后抬——KI-051 下 Go 分配失败 = process-fatal、无 emergency GC 路径，分配与 raise 之间无 step，等价） |
| 2 | OP_CONCAT lvm.c:1590 `top=ra+n`（标记操作数）→ ProtectNT(luaV_concat) → :1593 `checkGC(L->top.p)`（concat 确保 top=ra+1） | VM debt-gated | exec_concat.go:60-70：SetTopUnfilled(ra+n) → luaVConcat → SetTopUnfilled(ra+1) 显式 → CheckGC | ✓ 镜像（ProtectNT = savestate 不移动 top + updatetrap——savepc/trap 无对应物，CheckGC 文档注释登记） |
| 3 | OP_CLOSURE lvm.c:1881 `checkGC(ra+1)`；pre 钩仅 debt>0 抬 top（condGC 门） | VM debt-gated | exec_closure.go:125-141：SetTopUnfilled(ra+1) 无条件 → CheckGC | ✓ 镜像 + TD-005(9) 已登记（无条件抬 vs debt>0 门——保守向） |
| 4 | OP_VARARG lvm.c:1887 Protect(savestate `top=ci->top`) → getvarargs ltm.c:263 `checkstackGCp(nextra)`（增长步、top=ci->top）→ :264 `top=where+nextra` | VM+stack debt-gated | exec_vararg.go:69-82（fd8de55）：ci.Top>top → SetTopUnfilled(ci.Top) → SetTopUnfilled(ra+nextra)（内部 CheckStack 增长路径 CheckGC 步，top 仍 =ci.Top）→ 序逐点一致 | ✓ 镜像（fd8de55 + vararg_gc_raise_test.go 钉；条件抬 vs 官方无条件 savestate——well-formed 几何 top=base+nfix ≤ ci.Top 下等价，malformed 几何防御臂） |
| 5 | tryfuncTM ldo.c:441 `checkstackGCp(1,func)`（__call 元方法） | stack debt-gated | call.go:309 CheckStack(1) | ✓ GC 站点镜像 |
| 6 | precallC ldo.c:546 `checkstackGCp(LUA_MINSTACK,func)` | stack debt-gated | call.go:385 CheckStack(MinStack) | ✓ GC 站点镜像 |
| 7 | precall Lua ldo.c:629 `checkstackGCp(fsize,func)`（fsize=maxstacksize） | stack debt-gated | frame.go:68-73 CheckStack(fsize) | ✓ GC 站点镜像 |
| 8 | vararg move-down ldo.c:582 `checkstackGCp` | stack debt-gated | exec_call.go:210 CheckStack(fsize-delta) | ✓ GC 站点镜像 |
| 9 | lua_newthread lstate.c:298 `luaC_checkGC` | 创建 debt-gated | coro.go:176-181 parent.CheckGC()（NewThread） | ✓ 镜像 |
| 10 | GCStep lapi.c:1166-1183（data>0 臂累积 debt 后 :1177 checkGC；data==0 臂 SetDebt(0)+无条件步 :1170-1172） | 显式 API | gcapi.go:147-165 两臂逐点 | ✓ 镜像（GC-003） |
| 11 | API 入口 9 站：tolstring lapi.c:416 / pushlstring :532 / pushstring :549 / pushvfstring :560 / pushfstring :573 / pushcclosure :599 / concat :1295 / newuserdatauv :1351 + createtable :770 | API 入口 debt-gated（宿主边界自动 pacing） | **无步进**：宿主面 NewUserdata（userdata.go:25，急切计费+链入）/Register·NewFunction（library.go:187/210，C 闭包计费）/raw value.Str（value.go:115，TD-005(2) 未链口径）；库内 Tolstring/render 计费无步；createtable 无公开对照（表 Lua 级创建） | ⚠ **分歧 C2 → TD-005(11)** |
| 12 | lua_load lapi.c:1092 | API 入口 | Load 路径：parser 零簿记（TD-005(1)）→ 零 debt 面 | ✓ 豁免（TD-005(1)） |
| 13 | parser body 尾 lparser.c:773（shrinkvector ×7 后 checkGC） | 编译 debt-gated | parser 零簿记 → 无对应 | ✓ 豁免（TD-005(1)） |
| 14 | luaG_runerror ldebug.c:852（"error message uses memory"，pushvfstring 前） | 错误路径 debt-gated | 错误装饰 NewString 计费（GC-010 接线），**无步** | ⚠ **分歧 C3 → TD-005(12)**（非循环路径豁免，见下） |
| 15 | luaT_adjustvarargs ltm.c:244 **plain** `luaD_checkstack(maxstacksize+1)` — never steps | plain | exec_vararg.go:155 CheckStack(ensure=max(maxstacksize+1, nfix+1)) — 增长路径步 | ⚠ **分歧 C1 → TD-005(10)** |
| 16 | tracecall hook ldo.c:371-372 `top=ci->top` raise（protect entire activation register）+ :373 **plain** checkstack(MinStack) | plain | hook.go:218-224：top raise ✓ 镜像 + CheckStack(MinStack) 增长步 | ⚠ **分歧 C1 → TD-005(10)** |
| 17 | ccall ldo.c:658 `checkstackp(L,0,func)`（free EXTRA_STACK，n=0 恒不增长） | plain no-op | 无对照 | ✓ 豁免（Go 切片无 EXTRA_STACK） |
| 18 | luaD_inctop ldo.c:341-344 plain（调用方 lparser.c:1949/1952、lundump.c:124/327——编译/装载期） | plain | 无 VM 对照 | ✓ 豁免（编译期 top 管理，零 GC 面） |
| 19 | lua_checkstack lapi.c:111-125 → `luaD_growstack(L,n,0)` 纯增长**无步**（:120）；库守卫族全经 luaL_checkstack → 同纯增长：lstrlib.c:188/738/1769、liolib.c:580/640、lutf8lib.c:142、ltablib.c:201、lcorolib.c:34/41、lbaselib.c:372 | plain | 库守卫 + API 镜像守卫 CheckStack——增长步（站点群见 C1） | ⚠ **分歧 C1 → TD-005(10)** |

非 debt-gated 面（另行登记，不在本矩阵展开）：collectgarbage 选项族
（fullgc/restart/genc/inc——GC-003/004 落地，language.md «GC» 行）；
GCStep data==0 臂（行 10）；emergency GC（官方 luaM 分配失败 →
luaC_fullgc）——KI-051（Go 分配失败 = process-fatal，路径不可达）。

### golua54 侧站点清点（2026-12-20 枚举）

- **CheckGC 显式 6 站**：gcapi.go:158（行 10）/ coro.go:181（行 9）/
  exec_concat.go:70（行 2）/ exec_table.go:481（行 1）/
  exec_closure.go:141（行 3）/ state.go:775（growStack 烘焙——机制，
  见 C1）。
- **CheckStack 21 调用点**：GC 镜像 4 直接站（call.go:309/385、
  frame.go:73、exec_call.go:210）+ VARARG MultRet 经 SetTopUnfilled
  （state.go:750 共用守卫，行 4）+ C1 plain/guard 族 16 站
  （exec_vararg.go:155、hook.go:221、tbc.go:227、state.go:479/504/514、
  utf8/library.go:298、string/pack.go:639、string/basic.go:189、
  string/find.go:25、io/read.go:383、debug/library.go:117、
  table/library.go:626、stdlib/coroutine/library.go:56/67、
  runtime/coro.go:380）。
- **公开 API 层（lua/ 包）零 CheckGC**：宿主创建面计费不步
  （NewUserdata/Register/NewFunction）；宿主字符串 = raw value.Str
  （TD-005(2) 未链口径）；CheckMemory（budget.go:347-357）= 纯预算
  门，无步进补偿机制。

### 分歧类与处置（全部 pacing 级，可观测输出零差异）

- **C1 — plain/guard 站点增长过步（TD-005(10)）**：golua54 growStack
  在增长路径烘焙 debt-gated 步进（state.go:775——checkstackGCp pre
  位置镜像，KI-017 排序修复的有意产物：扩容与收缩交互需 CheckGC
  先于增长）；官方仅 5 个 checkstackGCp 站点步（行 4-8），plain/守卫
  站点恒不步（行 15/16/19）。golua54 的 16 个 plain/guard 对照点在
  增长时过步。方向 = **保守**（GC 推进不慢于官方，liveness 与预算
  安全同向受保护）；可达性 = 防御性/边界几何（帧经 precall GC 镜像
  预留——VARARGPREP ensure 超出 fsize 1 槽，仅当预留恰好耗尽栈时
  可增长）；影响 = 仅 pacing（step 计数窗口族——薄边际面已登记
  KI-048 口径分歧）。处置 = **登记不修复**：修复需并行非步进增长
  路径（16 站点），零可观测收益，且 growStack CheckGC 位置为 KI-017
  有意设计。
- **C2 — API 入口步进密度缺席（TD-005(11)）**：官方在宿主 API 创建/
  转换入口自动 pacing（行 11 九站，含库内 API helper 路径——
  print→lua_tolstring:416 族）；golua54 宿主入口计费不步。登记边界
  corollary：embedding.md «无公开 GC 步进»（:120-122）+ «未公开表面
  登记»（:126-133，lua_gc 步进/lua_checkstack 公开形）+ calling.md:78。
  后果面 = API-only 宿主循环（不执行 Lua）不推进 Lua 收集器 →
  __gc/finalizer 顺延至 Lua 执行时；count 不随 API churn 回落。
  VM 驱动工作负载（主导嵌入形态 + 全部 conformance/differential
  覆盖）步进平价（行 1-10 站点全镜像）。处置 = **登记不修复**：修复
  涉及公开 GC 控制面设计（embedding.md 规则「宿主需求出现时按任务
  登记，不静默缺失」——需求未出现）+ 嵌入级验证（API-only 场景/
  __gc 时机/golden count 影响）。
- **C3 — runerror 步进缺席（TD-005(12)）**：错误消息构造计费不步
  （行 14）；错误路径非循环（unwind → 保护边界 → VM 恢复 → 下一
  站点步；未捕获 → 程序终止）。输出平价实测验证（gc010 差分电池
  pcall(error) 探针字节级一致，dbf1095）。处置 = **豁免登记**。

### 增长触发几何观察（随记，非 GC 分歧本身）

官方增长触发 `stack_last - top <= n`，stack_last = end −
EXTRA_STACK(5)（lstate.c:188/193）；golua54 `top+n > len` 单边界、
无 EXTRA_STACK（state.go:731-737）→ 官方至多早 6 槽触发（5 边际 +
1 边界保守性 ≤n vs >n）。EXTRA_STACK 缺席按站点处理（tbc.go
"assumes EXTRA_STACK" → 边界检查模式，同 tryFuncTM 政策）。溢出
深度分歧 KI-026 另行登记（帧窗口口径，消息/装饰/exit 一致）；容量
触发边界 = Go 切片几何口径，无独立可观测输出面。

## GC-012 Interning 评估（2026-12-20，零代码变化——文档批）

### 官方机制逐字核实（lstring.c 全文 / lstring.h / llimits.h / lgc.c / lcode.c / llex.c / lapi.c）

- **luaS_newlstr**（lstring.c:222-233）：`l <= LUAI_MAXSHORTLEN`（**40**，
  llimits.h:215-216）→ internshrstr；否则 luaS_createlngstrobj 每 occurrence
  新建对象（从不入 stringtable、不去重——相等按 luaS_eqlngstr 内容比较，
  lstring.c:34-40）。
- **internshrstr**（lstring.c:189-216）：luaS_hash(str, l, g->seed) 桶链
  遍历（`l == ts->shrlen && memcmp`）；**命中臂 = 零计费**（直接返回现有
  TString，不经 createstrobj/luaC_newobj；isdead → changewhite 复活）；
  未命中 → growstrtab（nuse ≥ size → 倍增、MAXSTRTB 封顶；nuse == MAX_INT
  → fullgc 后 toobig，lstring.c:175-183）→ createstrobj（sizelstring(l) =
  offsetof(TString,contents)+l+1，lstring.h:26-27；luaC_newobjdt = GCdebt +=
  size 且**急切链入 allgc**，lgc.c:255-268）→ 桶头插入 + nuse++。
- **luaS_new**（lstring.c:242-256）：strcache 快速路（地址 hash，
  STRCACHE_N×M，strcmp 命中）再落 luaS_newlstr——API 侧零终止串缓存。
- **清扫臂**（lgc.c:804-813）：LUA_VSHRSTR 回收 → luaS_remove（桶链摘除 +
  nuse--，lstring.c:165-172）+ free；LUA_VLNGSTR 仅 free（从未入表）。
- **收缩**（lgc.c:875-884 checkSizes）：!gcemergency 且 nuse < size/4 →
  luaS_resize(size/2) + GCestimate 校正。
- **close 断言**（lgc.c:1515-1526 luaC_freeallobjects）：deletelist(allgc) +
  deletelist(fixedgc) 后 **lua_assert(g->strt.nuse == 0)**——interned 字符串
  必须全部经清扫臂移出表。golua54 对应物 = TD-005 项 5（fixedgc 链/此断言
  无对应，等价不变量 = 链上仅余主线程）。
- **常量表 addk**（lcode.c:544-571）：scanner 级共享缓存表（ls->h）为
  **chunk 内全部函数共享**（lcode.c:540-542 注记 "all functions share the
  same table"），但复用须对**当前函数常量表重验**（k < fs->nk && 类型 tag
  一致 && rawequalobj）——去重效果 = 每函数常量表槽位复用；stringK 以字符串
  自身为键（lcode.c:576-580）。**长字符串常量不跨函数共享地址**（lexer 每
  occurrence 新建，llex.c:136 → luaS_newlstr >40 臂；共享缓存命中但重验失败
  → 新槽）；短字符串跨函数地址共享来自 interning 而非 addk。——
  **KI-050 旧文修正**（原文「长字符串常量经 addk/stringK 编译期去重（同
  chunk 内跨函数共享地址）」不准确，修正已落 KI-050 行）。

### golua54 现状 × 影响面评估（五轴）

| 轴 | 官方 | golua54 现状 | interning 采纳影响 |
|---|---|---|---|
| 计费口径（KI-046） | 命中 = 零计费；未命中 = sizelstring 计费 + 急切链入 allgc | State.NewString 每创建计 SizeObjectBase+len（IsLinked 去重 = 每对象恰计费一次；口径注释 gc.go:182-187） | 短串命中 → 零计费 → count 收敛；**残余**：size 公式独立偏差（TD-005 项 7——sizelstring vs SizeObjectBase+len，interning 不消除）+ stringtable 容器自身计费面（官方 luaM_reallocvector 簿记） |
| count 形状 | Total>>10 KB 拆分 + pacing 随计费节奏 | 算术口径一致、绝对值不可移植（cg06/m03 登记）；保守向 | 计费减少 → 步频减少 → pacing 移动：gc.lua:201/487（KI-048/049）+ cg06/m03 goldens + SEC-002 预算**全需重验**；ADR-0012 触发器 3 联动（双口径分离复评） |
| %p 地址身份（KI-050） | lua_topointer default 臂：字符串 collectable → gcvalue(o) = TString 地址（短串共享/长串独立） | topPointerVal 渲染 GC 对象地址（format.go:907-925） | **根本冲突**：ADR-0002 值表示 = tagged struct + Go string 内联（无 unsafe/无 NaN-boxing）；Go string 为不可变值类型——同内容 ≠ 同地址；身份需引入间接对象（Value 持 *StringObj 或索引）= **值表示变更**：表键/比较/拼接/format 热路径全部付出间接成本 |
| 键身份（TD-005 项 3/KI-047） | 节点键 = TString 对象身份；iscleared 字符串臂每条键读取路径标记 | hkeysObj 出生对象 + 四路径 iscleared 标记（GC-009，502abf0）；键对象存活已与官方一致 | interning 统一键对象（同内容 = 同对象）→ 共享节省恢复；但 IsLinked 门/裸常量口径（TD-005 项 2）需重构（interned 常量须计费+链入） |
| 常量去重 | addk 共享 scanner + 每函数重验（lcode.c:544） | constpool.go 全镜像（包文档：经官方 luac -l 对照验证，含跨函数 staleness 场景） | **机制已一致**——分歧仅地址身份（运行时短串 + Go string 地址）；常量表索引语义不受 interning 影响 |

### 结论：维持暂缓（v1.0 拒绝全量 interning 采纳）

理由（按权重排序）：

1. **架构冲突（主因）**：身份语义需值表示变更（即 ADR-0002 留待项本身）
   ——热路径间接成本 + 无 unsafe 约束（CLAUDE.md §1）+ golden 全族波及。
2. **收益面有界**：可观测分歧仅 (a) %p 地址身份——literals.lua:226 /
   strings.lua:189 已登记 FAIL(expected)（official-tests.md §5.7），调试
   输出面；内容相等已忠实（compare.go:49）；(b) count 偏高——KI-046/
   TD-005 项 3/7 已登记，且绝对值本不可移植（采纳后收敛 ≠ 相等，size
   公式残余仍在）。
3. **波及面**：ADR-0012 触发器 3 联动 + count goldens（cg06/m03）+
   SEC-002 预算 + gc.lua pacing（KI-048/049）全族重验 + 常量去重路径
   变化；v1.0 验收标准已将这两文件按已知偏差纳入——**非阻断项**。
4. **合成 %p 拒绝**：以 interning 索引渲染「地址」为伪造输出（貌似指针
   而非指针）——违反禁止伪造原则（CLAUDE.md §1/§10）。

**复评触发条件**（任一成立 ⇒ 重开本评估）：

- (a) 嵌入需求要求指针身份语义（注意：C ABI 二进制兼容为声明边界，
  CLAUDE.md §1——需求面限于纯 Go 嵌入场景）；
- (b) 性能分析证明表键哈希共享收益超过间接成本（TD-001 / ADR-0002
  Alternatives 性能修订窗口，与 NaN-boxing 行联动）；
- (c) 验收标准要求 literals/strings 由 FAIL(expected) 转 PASS。

**归宿**：ADR-0002:64-65 留待项 = 维持暂缓处置已记录（:48 身份注记同步）；
ADR-0012 触发器 3 = 维持不活动（评估已完成、未采纳——TD-005(3) 口径
不变）；TD-005 项 2/3/5/7、KI-046/KI-047/KI-050 维持登记（KI-050 机制
文字同步修正）。零代码变化——与 TASKS GC-012 验收预期一致。

## 更新规则

- 口径变化（如 registry 接线、interning 评估、SEC 资源限制层）必须
  同步更新本表 + KNOWN_ISSUES TD-005 + 相关 ADR。
- 差分/探针 goldens 中 count 相关期望：形状 golden 可移植（m03 型）；
  绝对值 golden 仅作对照登记（cg06 型），不得当作跨实现期望。