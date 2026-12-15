# ADR-0004: GC 策略——Lua 层可达性追踪 + mark/sweep，Go GC 负责物理回收

- **Status**: Accepted（分阶段实现：基础 mark/sweep = Phase 7 GC-001，
  增量 = GC-002、collectgarbage 面 = GC-003、分代+写屏障 = GC-004、
  弱表/Ephemeron = GC-005、finalizer = GC-006、State close = GC-007。
  **GC-007 完成（fb94a1d，2026-12-15）——Phase 7 签核**：State close
  拆毁引擎（gclos.go：CloseState/closeState/freeAllObjects 逐字镜像
  lua_close/close_state/luaC_freeallobjects）+ Group.DeleteList 落地；
  **Validation 清单全量收尾**（循环引用/弱表/ephemeron/finalizer/
  collectgarbage 全选项差分/挂起协程/Host Root/State Close——逐项
  验证任务见 Validation 节）；count 口径文档化 = docs/compatibility/
  gc-memory.md；关键发现与 Go 化登记记录于 TASKS «Phase 7» GC-007 证据。
  **GC-006 完成（433f51d，2026-12-15）**：finalizer 全引擎落地——
  验证状态见 Validation 节；关键发现与 Go 化登记记录于 TASKS
  «Phase 7» GC-006 证据。
  **GC-004 完成（a769b05，2026-12-15）**：分代引擎 + 双向写屏障分代臂
  落地——验证状态见 Validation 节；genlink 关键发现与观察生命周期钉死
  记录于 TASKS «Phase 7» GC-004 证据。
  **2026-12-15 更正**：原「Phase 5 基础 mark/sweep」未随 Phase 5 实现
  ——internal/gc 已随 GC-001 落地（2026-12-15：leaf 包 Header/lgc.h 位常量/Ledger/Group + runtime 停止世界原子 mark/sweep 引擎），internal/memory 仍为 .gitkeep 占位（簿记已随 gc 包落地；分配器层留待 SEC 阶段评估）。GC-001 完成——验证状态见 Validation 节；登记偏差 7 项 → TD-005（GC-007 count 口径文档化））
- **Date**: 2026-12-12（2026-12-15 修订）

## Context

主提示词 §15：「Go GC 不足以实现 Lua 可观察 GC 语义」，必须设计独立的
Lua 对象可达性追踪、Mark/Sweep、Incremental、Generational、三色标记、
Root、Write Barrier、Weak Table、Ephemeron、Finalizer、`__gc`、对象复活、
collectgarbage、内存统计；不得用 `runtime.GC()` 冒充；Go GC 可负责
物理回收。需要验证：循环引用、弱键/弱值、终结器次数与顺序、错误、
复活、模式切换、挂起协程、Host Root、State Close。

候选方案：

1. 完全依赖 Go GC：拒绝——无法实现 `collectgarbage("count")` 的 Lua
   语义、`__gc` 终结器、弱表清除时机、分代/增量模式切换等可观察行为。
2. 自研内存池（完全脱离 Go 堆）：拒绝——工程量巨大、unsafe 需求高、
   与 Go 生态冲突。
3. **Lua 层追踪 + Go 物理回收**：自研对象头（类型、标记位、弱引用、
   finalizer 链）、Root 集合（VM 栈、registry、upvalue、协程、
   host root）、写屏障；sweep 时把不可达对象交还 Go GC / 复用池。

## Decision

采用**方案 3**：

- 每个 Lua 堆对象（string/table/userdata/thread/closure/function/
  userdata metatable 等）携带 Lua 对象头：`gccode`（white/gray/black/
  分代 age 等）、类型、弱标记、finalizer 状态。
- **Root 集合**：每个 State 的注册表（registry）、全部协程的 VM 栈与
  frame、全局环境 `_G`、upvalue 闭链、host 通过 API 持有的引用
  （reference handle）。Go 侧持有 `*Object` 即构成 Go GC root，
  但 Lua 可达性判定以 Lua root 集合为准（Go root 额外并入，
  防止 host 持有的对象被 Lua GC 提前回收——host root 语义）。
- **三色标记**：增量模式用写屏障（删除屏障/影子栈，Phase 7 选定，
  以差分与压力测试验证）；基础 stop-the-world mark/sweep
  已随 Phase 7 GC-001 落地（2026-12-15），增量随 GC-002 迭代。
  **落地（GC-002，58895d7，2026-12-15）**：双向写屏障接线——barrierForward
  （luaC_barrier_ lgc.c:208-223 keepinvariant→markvalue 臂 / sweep+pause→
  makewhite release 口径）+ barrierBackward（luaC_barrierback_ lgc.c:
  230-240）于 table.Set/SetList/setHash 与 upvalue 写站点；差分 s01-s13 +
  压力测试验证。**GC-004 增补（a769b05）**：barrierForward 分代臂
  （keepinvariant→isold(o)→assert !isold(v)+setage(v,G_OLD0)「restore
  generational invariant」/ sweep 期 KGC_GEN 无事「its sweep does not
  distinguish whites from deads」）+ barrierBackward age 臂（T2「already
  in gray list?」→set2gray 不重链 / 否则 linkobjgclist(grayagain) +
  isold→setage(T1)）。
- **分代**：Phase 7 实现（5.4 官方为分代+增量混合，card marking /
  write barrier 策略以官方 lgc.h 为行为基准，不移植代码）。
  **落地（GC-004，a769b05，2026-12-15）**：internal/runtime/gcgen.go 新
  （genStep/stepgenfull/youngCollection/atomic2Gen/sweep2Old/
  correctGrayList(s)/markOld/reMarkObject/finishgenCycle/enterGen/
  enterinc/changeMode/fullGen/setminordebt——lgc.c:1081-1470+1222-1244
  逐字镜像）+ gc.go genLink（lgc.c:429-438，经 traversestrongtable 尾
  调用 lgc.c:538：TOUCHED1→linkobjgclist(grayagain) 回链 / TOUCHED2→
  推进 OLD 不回链）+ gc 包代际字段与 age 纪律（nextAge/SweepGen/
  Whitelist/ChangeAge/IsOld/lstate.h 边界模型）。关键发现：genlink 三
  调用站点 = lgc.c:518（traverseephemeron，GC-005）/ :538（traversestrongtable，
  GC-004 本体）/ :574（traverseudata，随 userdata API）；genLink 缺位 =
  观察链断裂（TestGCBarrierRetentionStress 压力测试暴露并修复）。
  CLI 分代启动（lua.c:645-646）→ Phase 10。
- **Finalizer**：`__gc` 链表；sweep 阶段对带 finalizer 的不可达对象
  先调用 `__gc`（保护模式），对象复活规则按官方（复活后下次 cycle
  再回收；`__gc` 内错误处理记录）。终结器次数与顺序做确定性测试
  （单线程确定性顺序可断言；跨代表顺序不断言未定义部分）。
  **GC-006 落地（433f51d，2026-12-15）**：finalizer 全引擎——
  luaC_checkfinalizer 注册（lgc.c:1023-1045：tofinalize/gfasttm(TM_GC)/
  GCSTPCLS 三门 + sweep 期 makewhite+sweepgc 重座 vs correctPointers +
  线性 allgc 搜索 + finobj 头插 + FINALIZEDBIT）+ separatetobefnz
  （:978-999，头走序 = 终序反转）+ markbeingfnz（:345-353 复活标记）+
  udata2finalize（:890-903）+ GCTM（:913-941：gcstp|=GCSTPGC 冻结 +
  CIST_FIN + callnoyield(top-2,0) 保护调用 + **__gc 原样读→注册后移除
  = 静默跳过** :920）+ runafewfinalizers/callallpendingfinalizers +
  luaE_warnerror 五部警告通道（lstate.c:441-450）+ atomic 复活臂序
  （:1529-1575）+ restartcollection markbeingfnz 遗留（:408）+
  GCScallfin/finishgencycle 批次 + 分代 finobj 遍与边界。实现：
  internal/runtime/gcfin.go（15 函数）+ gc.go/gcgen.go 接线 +
  internal/gc FINALIZEDBIT 助手（位存 maskGCBits 外——sweep 重染保留）
  + callinfo CistFin。**Go 化登记（TD-005）**：lazy net 首见链入先于
  搜索（观测等价）；checkMinStack 仅留 C 调用深度臂（官方预留
  BASIC_STACK_SIZE + 整批顺延 vs golua54 Go 栈按需增长——栈耗尽边缘
  文档差异）；allowhook=0（无 debug hooks）；错误对象骑 *Error 而非
  栈槽。separateToBeFnz(all=true) + GCSTPCLS setter → GC-007
  （luaC_freeallobjects）。**GC-007 落地（fb94a1d，2026-12-15）**：
  两者均已实现——freeAllObjects（gclos.go）逐字镜像
  luaC_freeallobjects（lgc.c:1515-1526：GCSTPCLS → changemode(KGC_INC)
  → separatetobefnz(g,1) → assert finobj==NULL → callallpendingfinalizers
  → deletelist(allgc, mainthread) → assert → deletelist(fixedgc,NULL) →
  assert strt.nuse==0）；GCSTPCLS setter 为 CheckFinalizer 门的唯一
  消费者 → finalizer 运行期间无法注册新 finalizer → finobj==NULL
  不变量构造性成立（文档化，非 panic——gc.go:377 惯例）。
- **弱表/Ephemeron**：标记阶段特殊处理弱键/弱值；Ephemeron
  （弱键 + userdata/thread 值）Phase 7。
  **GC-005 落地（7794ba8，2026-12-15）**：三弱灰链（Weak/AllWeak/
  Ephemeron，lgc.h:24-30）+ traversetable 弱分派（lgc.c:542-567）+
  traverseweakvalue/traverseephemeron + convergeephemerons 不动点 +
  clearbyvalues/clearbykeys + iscleared（字符串是**值**永不弱；
  非可回收值经 markobject 兜底）。**前提更正**：5.4.9 Table 无 weak 位
  （lobject.h:737-747）——本实现 flags 恒零，__mode 每次遍历自 metatable
  原样读取（短字符串口径 LUAI_MAXSHORTLEN=40 + strchr 'k'/'v'）；
  Ephemeron 语义 = 弱键 + 任意 collectable 值（经键存活保活值），
  收敛由 convergeephemerons 不动点保证。genlink 弱站点 :518 与
  correctgraylists weak 合并（GC-004 登记顺延）均已落地。
  atomicPhase 复活臂（GC-006）/gcstopem 应急（SEC）/userdata 弱键
  （genlink :574 站点）登记顺延。
- **collectgarbage 选项**：**2026-12-15 更正（官方源码 + 二进制探针
  双重核实）**：5.4.9 完整选项面 = `stop`、`restart`、`collect`、
  `count`、`step`、`setpause`、`setstepmul`、`isrunning`、`generational`、
  `incremental`（lbaselib.c:200-201 opts[] 逐字；**setpause/setstepmul
  存在**——原「5.4 无 setpause」记载有误）；`countb` 不在 opts 中 →
  "invalid option 'countb'"（探针实测）。语义要点（lapi.c lua_gc 逐字
  + 探针钉死）：setpause/setstepmul 返回**旧值**且无参调用 = optinteger
  默认 0 → **实际把参数设为 0**（探针：`setpause()` → 200 后 pause=0）；
  generational/incremental 返回**切换前**模式名（pushmode，lbaselib.c:
  184-191；LUA_GCGEN=10/LUA_GCINC=11，lua.h:339-340）；step 临时清
  gcstp（停止期间仍可 step）且仅当 cycle 结束（gcstate==GCSpause）返回
  true；GCSTPGC 内部停止时 lua_gc 全选项返回 -1（→ pushfail）。**GC-003 落地（d00c235，2026-12-15）**：internal/runtime/gcapi.go（lua_gc 逐字镜像）+ internal/stdlib/base/collectgarbage.go（luaB_collectgarbage 逐字镜像，base 库首包）；lu_byte 参数字段（lstate.h:267-275）÷4 存储且**无范围校验**——静默截断即官方行为（探针：setpause(5000) 回读 904、setpause(-100) 回读 924、setpause(4294967596) 经 (int) 32 位截断存 300）；GCGEN 臂 = ErrUnimplemented 响亮边界（→GC-004），门优先序钉死。
  **默认模式双事实（探针对 C 探针双重核实）**：库嵌入默认 = KGC_INC
  （lstate.c:395，C 探针 lua_gc(GCGEN) 首调返回 11=GCINC 钉死）；
  官方 CLI 在 pmain 中显式 `lua_gc(L, LUA_GCRESTART); lua_gc(L,
  LUA_GCGEN, 0, 0)`（lua.c:645-646）→ **CLI 脚本一律以分代模式运行**
  ——golua54 CLI（Phase 10）必须复刻该切换，否则 CLI 层 collectgarbage
  差分必分歧；Phase 7 差分探针以 `collectgarbage("incremental")` 前缀
  对齐嵌入默认上下文。
- **内存统计**：`collectgarbage("count")` 报告 Lua 管理内存（KB），
  与官方算法（对象字节估算）对齐并记录差异；不是 Go 进程 RSS。
  **GC-003 探针（2026-12-15）**：官方 cg06 绝对值 21.47KB 为对象字节
  估算口径，golua54 为结构估算（TD-005(7)）——m03 钉可移植形状 golden
  （分配增长 / collect 保持可达堆 / type=number；gettotalbytes 在 setdebt
  下守恒 → count 跨周期不变）。

## Alternatives

- 纯 Go GC + 弱引用 hack：拒绝（无法控制时机与可观察语义）。
- 引用计数：拒绝（循环引用需额外机制，与官方 trace GC 行为差异大）。
- 完全自研池分配：拒绝（见 Context）。

## Consequences

- 正面：Lua 可观察语义完整（collectgarbage、__gc、弱表、复活）；
  物理回收借力 Go GC，工程可行。
- 负面：双 GC 交互（Lua sweep 与 Go 分配）需要统计口径文档化；
  写屏障正确性是高难度测试点。
- 风险：增量/分代切换的边界（挂起协程中的对象、host root）——
  Phase 7 专项测试矩阵。**进展（GC-004，a769b05）**：分代侧已验证
  （模式交替经 entergen/enterinc 白化+全边界 nil 化无悬挂指针——
  线程经 grayagain 永久观察；差分 vs 官方全 PASS）；协程×分代交叉
  矩阵（挂起协程栈跨 minor）随 COR/GC 集成复证；host root 语义不变。

## Validation

- 循环引用回收测试（table 互引、closure 互引）。
  **已验证（GC-001，2026-12-15）**：TestGCCollectsUnreachableCyclicTables + TestGCCollectsCyclicClosures（g01/g02 goldens：不可达循环 → 簿记精确归基线 + 幂等；lazy net 首见链入后颜色舞收敛于环）。**增量路径复证（GC-002，2026-12-15）**：TestGCStateMachineFullSequence（九态序列 + GCSatomic 外部不可见）+ TestGCFullFromMidCycle（中断恢复 FullGC：keepinvariant→enterSweep 前奏 + 新 cycle 完成）+ TestGCBarrierBackwardRewalkSurvives（s03：周期中写入经 grayagain 重遍历存活）——GC-001 goldens 经 FullGC 路径全部复证通过。
- 弱键/弱值/ephemeron 清除测试（键死值活、值死键活、两者死）。
  **已验证（GC-005，7794ba8，2026-12-15）**：三形态全钉死——键死值活
  （TestWeakKeyClearsDeadKey + TestWeakKeyStringKeySurvives）、值死键活
  （TestWeakValueClearsDeadValue + TestWeakValueRootedValueSurvives +
  TestWeakValuePartialClearing）、两者死（TestWeakKeyAllWeak 三子测：
  双活均存活 / 值死清除 / 键死清除）；Ephemeron 链收敛
  （TestEphemeronChainConvergence：N=3 链 head→a[head].k[1]→… 经键存活
  全链保活 + convergeephemerons 不动点）；附加维度：字符串值/键永不弱
  （iscleared 字符串臂，i06/w 探针）、非可回收值（int/float/bool）恒存活、
  无效 __mode（number）→ 强表回退×5、短字符串界 40 弱 vs 41 强×2、
  strchr 语义×8（kx/vx/vk/xkv/xk/kv/v/k）、元表存活、多轮稳定×3 cycle
  （颜色生命周期发现：灰弱表存活 sweep + 重染当前白 → 次轮 root 再灰之，
  w17 验证）、分代模式弱值清除、注册接缝门控（host-owned 跳过 /
  RegisterTableSetList）。证据链：探针 w00a-w17 + i01-i07 goldens 先于
  实现捕获（官方 5.4.9）→ 单元 47 RUN 节点（23 测试 + 24 子测，Go 级
  镜像）+ 集成 8（电池 1 + 探针 7，pairs-free e2e，官方 golden 精确
  一致）+ 语料 14（e2e 7 + 差分 7，p106-p112，差分全 PASS vs 官方
  5.4.9）。**观察边界登记**：弱键清除非 pairs-free 可观察（死键不可
  索引）→ Phase 8 前经 Go 级单元（table.Get/Next 直接检查）验证；
  弱键清除与 __mode 晚加可见性（无 gfasttm 缓存 → 自动可见）随
  Phase 8 基库回归复证。登记顺延：GC-006 复活臂（atomicPhase 弱线
  占位已留）/SEC gcstopem/userdata genlink :574。
- finalizer：次数、顺序、错误、复活、`__close` 交互（to-be-closed
  变量与 `__gc` 的关闭顺序，§16）。
  **已验证（GC-006，433f51d，2026-12-15）**：/tmp/gc006 GOLDENS.txt
  f01-f17 + g01-g03 官方探针 goldens **先于实现捕获**（官方 5.4.9 二进制
  /tmp/cor001/build/lua）→ 单元 21 RUN 节点（gc006_finalizer_test.go
  18 测试 + 3 子测，引擎机制 Go 级镜像）+ 集成 16（电池 1 + 探针 15，
  官方 golden 精确一致）+ 语料 30（e2e 15 + 差分 15，p113-p127，
  **差分全 PASS vs 官方 5.4.9**，SKIP=0）。逐项：**次数**——f01 恰好
  一次 + 再死不再触发（位复位 + allgc 归还）；**顺序**——f05/f14 注册
  序反转（separatetobefnz 尾插头走序）；**错误**——f02/f11/f17 保护
  边界不传播 + 单个错误不停其余 + 五部警告通道（warnf hook 单元钉）；
  **复活**——f04 __gc 存其参 → 存活且不再次终结（markbeingfnz +
  位语义）；**§16 __close 交互**——f06 钉帧退出 __close 先于收集
  __gc（"body\nclose\ngc\nend"）；**collectgarbage 内**——f03 全选项
  nil（GCSTPGC 冻结 → lua_gc pushfail）；**应急顺延**——f07 step 驱动
  + TestFinalizerEmergencyDefers（restartCollection markBeingFnz 拾
  遗留）；**弱表交互**——f10 弱值同周期终结 / f12 弱键终结 / f13 死
  协程栈持有表终结；**分配驱动**——f16（官方 gc.lua GC1 形状）；
  **分代**——f09/TestFinalizerGenerational（finishgencycle finalizer 臂
  + finobj 遍）；**静默跳过**——TestFinalizerRemovedBeforeCollection
  （__gc 移除 → notm :920）。**覆盖边界登记**：gcfin.go per-file
  87.9%（102/116）14 语句分类顺延（防御性死码 ×3/难构造 ×3/结构性死
  逐字镜像 ×2/栈耗尽边缘 ×6）——GC 引擎 union 95.6%（797/834）§7 达标；
  拒绝为死分支伪造测试（o==nil 臂 harness 校验非 nil）。f08 排除
  （harness setmetatable 消息差异 → Phase 8 TD-005）；f15 排除
  （VM-009 territory）。separateToBeFnz(all=true) + GCSTPCLS → GC-007。
- collectgarbage 全选项行为差分（vs 官方 5.4.9）。
  **已验证（GC-003，d00c235，2026-12-15）**：lua_gc/luaB_collectgarbage 双镜像落地——/tmp/gc003 cg01-cg09 + /tmp/gc003m m01-m03 探针 goldens 先于实现捕获，语料 p93-p100 八条**差分全 PASS vs 官方 5.4.9**（控制族/isrunning/参数编排含 lu_byte 截断/step 信号/模式名/消息词表/强制/count 形状）；s01-s13 节奏 goldens（GC-002）自此有库面可骑。登记边界：GCGEN → GC-004（响亮 ErrUnimplemented）；未捕获 C 帧装饰 → Phase 10 CLI msghandler（KI-026 族）；count 绝对值 → TD-005(7)；CLI 分代启动 → Phase 10。**GCGEN 臂落地（GC-004，a769b05）**：TestGCGenSwitch + TestCollectgarbageGenerational 钉前模式名/参数口径（minormul RAW、majormul ÷4 仅非零）/同 kind 尾 lastatomic=0；边界测试 TestCollectgarbageGenerationalBoundary 过渡为 TestCollectgarbageGenerationalSwitch（登记分歧已实现——期望值随实现过渡，非删除失败测试）。
- 分代/增量切换 + 写屏障保留（Consequences「写屏障正确性是高难度测试点」；
  增量/分代切换边界风险）。
  **已验证（GC-004，a769b05，2026-12-15）**：模式交替/step 周期末信号
  （gen minor 止于 GCSpropagate→false vs inc 止于 GCSpause→true）/参数
  编排/停止编排/count 形状五探针电池（gn01-gn05，/tmp/gc004 goldens
  **先于实现捕获**）+ 语料 p101-p105 **差分全 PASS vs 官方 5.4.9**；
  单元级 minor（enterGen/youngCollection/sweepgen 边界旋转+FirstOld1）/
  major（fullgen/good/bad——9/8 阈 newatomic<lastatomic+(lastatomic>>3)）/
  bad-collection 停留增量路径/enterinc whitelist/stepgenfull 双臂；
  **TestGCBarrierRetentionStress 三轮钉死完整观察生命周期**（store→
  barrier T1+回链→atomic 遍历+genLink 回链→correctgraylist T1→T2 留链→
  安静一轮 T2→OLD 脱链→markOld 重启集 OLD1→OLD+reMarkObject）+
  TestGCBarrierForwardGenArm（OLD 父+白子→灰+G_OLD0→传播黑化；
  incremental keepinvariant 回归臂）+ TestGCBarrierForward/Backward 增量
  回归。首跑 RED 6 处诚实诊断：5 测试构造 + **1 真实引擎缺口（genLink
  缺位 → TOUCHED1 观察链断裂 → correctgraylist 永不见父对象）**。
  登记顺延：弱表/ephemeron 屏障与清除 → GC-005（correctGrayList default
  臂 + correctgraylists weak 合并 + genlink weak 站点 :518）；
  finobj/tobefnz 分代遍 → GC-006；genlink traverseudata 站点 → userdata API。
- 挂起协程中对象不被回收；State Close 后无泄漏（Go pprof 对比）。
  **已验证（GC-001 + GC-007 联合，2026-12-15）**：
  **挂起协程存活**——TestGCReachableSuspendedCoroutineSurvives（挂起
  协程栈 + openupval 链跨 cycle 存活——traversethread 臂）+
  TestGCOpenUpvalueResurrection（g03 golden：逃逸闭包在 owner 被
  collect 后仍读 "secret-value"——luaE_freethread closeupval + upvalue
  臂内容标记）；增量路径复证（GC-002）TestGCGrayAgainThreadRewalk +
  FullGC 路径复证。**COR-007 验证项 5 联合回归（GC-007，fb94a1d）**：
  TestCloseStateFreesSuspendedCoroutine——挂起协程持值经主栈 root
  （traversethread 遍历协程栈）在 Collect 后存活，CloseState 后协程与
  持值均释放（组共享拆毁）。**State Close 无泄漏**——官方
  gettotalbytes(g)==sizeof(LG) 断言（lstate.c close_state）的 golua54
  镜像 = freeAllObjects 后 ledger 归 NewState 基线（gc007_
  AssertCleanTeardown 钉死 ×11 测试：ledger==基线 + AllGC==mainthread 头
  + main 无后继 + main 仍 linked）。**pprof 测法登记（本任务验收要求）**：
  物理回收 = Go GC——close 后 host 丢弃 State 引用 → L↔Group 循环引用
  不可达 → Go 回收（ADR 决策「Go GC 负责物理回收」的兑现路径）。
  嵌入方验收测法：`runtime.ReadMemStats`/pprof heap profile 对比
  close 前后存活对象数应归零；登记为嵌入方测法而非 CI 自动化项
  （Go runtime pprof 在测试环境无稳定符号名基线，自动化断言脆弱）。
  **增量路径复证**：TestCloseStateAfterManyCycles（5×200 表跨 cycle
  累积 + 收集 + 50 未收集批 → close 精确归基线——无漂移无泄漏）。
- 统计差异记录：KNOWN_ISSUES / compatibility 文档。
  **已文档化（GC-007，fb94a1d，2026-12-15）**：docs/compatibility/
  **gc-memory.md** 新文件——TD-005 各项口径偏差汇总（proto 不簿记/
  未链对象不可见/字符串键内容口径/栈增长不重簿记/主线程恒 root/
  registry+全局元表缺席/size 估算/初始 debt/count 可观察化）+ close 后
  口径（ledger 归基线 = gettotalbytes==sizeof(LG) 镜像；fixedgc/strt
  无对应）；与 KNOWN_ISSUES TD-005 交叉引用。**登记沿革（GC-001，
  2026-12-15；GC-002 增补）**：7+2 项口径偏差 → TD-005（GC-007
  文档化责任已完成）。

### Validation 清单全量收尾（GC-007，2026-12-15）

| 验证项 | 验证任务 | 钉死测试/证据 |
|---|---|---|
| 循环引用回收 | GC-001（9572fa6） | TestGCCollectsUnreachableCyclicTables/CyclicClosures（g01/g02 goldens）+ GC-002 FullGC 复证 |
| 弱表/ephemeron 清除 | GC-005（7794ba8） | w00a-w17 + i01-i07 goldens；单元 47 + 集成 8 + 语料 14（差分全 PASS） |
| finalizer（次数/顺序/错误/复活/__close） | GC-006（433f51d） | f01-f17 + g01-g03 goldens；单元 21 + 集成 16 + 语料 30（差分全 PASS）；f06 钉 §16 关闭顺序 |
| collectgarbage 全选项差分 | GC-003（d00c235）+ GC-004 GCGEN 臂 | cg01-cg09 + m01-m03 goldens；语料 p93-p105（差分全 PASS vs 官方 5.4.9） |
| 挂起协程对象存活 | GC-001 + GC-007 联合 | TestGCReachableSuspendedCoroutineSurvives + TestCloseStateFreesSuspendedCoroutine（COR-007 验证项 5） |
| Host Root | GC-001（9572fa6） | Root 覆盖矩阵 6 子测（栈槽/表条目/upvalue/字面量/元表/闭 upvalue）+ Go root 并入语义（本 ADR Decision） |
| State Close 无泄漏 | GC-007（fb94a1d） | c01-c05 goldens；gc007_close_test.go 11 测试（ledger 归基线 ×11 + pprof 测法登记） |

Phase 7 全部验证项闭合；COR-008（stdlib/coroutine 覆盖率 80.3% < 85%）
P3 登记维持，自然归宿 SEC-001。
