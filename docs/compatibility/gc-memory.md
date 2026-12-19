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
| 3 | 字符串键按内容存储 | interned TString——节点键指针保身份，同内容共享一份 | 无 interning——keyStr 规范化按内容比较；**GC-009 更新（502abf0）**：hkeysObj 平行切片保留键值出生对象（append 写入/覆写保留首键 = node-key 语义），四条键读取路径经 iscleared 字符串臂标记（lgc.c:186-193）；IsLinked 门——未链裸常量保持项 2 口径不可见 | 键对象存活与官方一致（gc009 电池 + wk01 golden true×3）；interned 共享节省缺席 → count 偏高（KI-047） |
| 4 | 栈增长不重簿记 | reallocstack 调整 GCdebt | Go 切片按需增长，无 GCdebt 调整 | 大栈场景 count 偏低 |
| 5 | 主线程豁免机制 | 恒 root（restartcollection traversepush + atomic markobject + freeallobjects deletelist 显式豁免）；luaC_fix（lgc.c:243-251）= 内部字符串专用（fixedgc 链） | 恒 root 镜像正确；fixedgc 链无对应物（无 interned 永久字符串——字符串是普通 allgc 对象） | 无行为差异；close 后 fixedgc deletelist/strt.nuse==0 断言无对应（等价不变量 = 链上仅余主线程） |
| 6 | registry/全局元表 root 缺席 | registry + g->mt[] 为 atomic root | registry 属 Phase 8；全局元表（host 持有 Go 对象）root 缺席 | Phase 8 接线后复评 |
| 7 | size = 结构估算 | sizelstring/sizetable 等真实 C 结构大小 | sizeOfObject 每类型估算 | count 绝对值不可移植比较（cg06 golden 登记）；**GC-003 增补**：count 脚本可观察化（gc06/m03 goldens）——形状可移植、绝对值登记；**GC-008/GC-009 调查增补（2026-12-19）**：薄边际断言首个套件级可观测面——gc.lua:201 dosteps pacing 窗（KI-048）/gc.lua:487 残差 1KB 容差（KI-049）；步进引擎算术经 C harness ground truth 验证忠实镜像 |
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

## 字符串创建计费与键存活（GC-008/GC-009 增补，2026-12-19）

- **创建计费（GC-008，2853849）**：官方 luaS_newlstr 未命中臂 →
  createstrobj → luaC_newobj → `GCdebt += sizelstring(l)`（lmem.c:212；
  lstring.h:26）+ 急切链入 allgc（lgc.c:258-268）。golua54
  `State.NewString` 镜像：value.Str + Link（IsLinked 守卫去重 lazy net →
  每字符串恰计费一次）。接线：string 库（basic/find/format/gsub/pack）+
  OP_CONCAT + base/render；stdlib 余站未接线（GC-010，KI-046）。
- **键存活（GC-009，502abf0）**：官方节点键指针 = TString 对象（节点
  保留键身份），iscleared 字符串臂（lgc.c:186-193）在每条键读取路径
  标记。golua54 hkeysObj 平行切片保留出生对象（覆写保留首键 = node-key
  语义，luaH_finishset 只更新值）+ 四路径标记（强表 markkey 镜像 /
  traverseweakvalue markkey / traverseephemeron 字符串子臂 /
  clearbykeys clearedKey(Ref)）。未链常量（value.Str 直建）经 IsLinked
  门保持不可见（项 2 口径）——零簿记移动（gc009 测试钉）。
- **薄边际断言（调查结论，KI-048/KI-049）**：gc.lua:201 dosteps 关系与
  :487 残差容差为官方精确字节簿记产物——C harness（liblua.a 静态链 +
  G(L) 探针）ground truth：官方 d₁≈−2882 ∈ (−4096,−2048]（setpause 负
  debt 与表创建 +20.5KB 实际计费几乎相消）；golua54 结构计费 ≈367B/表 →
  d₁>0 → dosteps(2)=1。步进引擎算术（GCSTEP 累积/setdebt 守恒/condGC
  门/incstep/setpause/fullinc/LUAI 常量）逐项验证为忠实镜像——分歧纯为
  输入口径（项 3/项 7）。官方 :487 自身宿主上下文敏感（CLI 0.68 vs
  harness 宿主 1.93）。

## 更新规则

- 口径变化（如 registry 接线、interning 评估、SEC 资源限制层）必须
  同步更新本表 + KNOWN_ISSUES TD-005 + 相关 ADR。
- 差分/探针 goldens 中 count 相关期望：形状 golden 可移植（m03 型）；
  绝对值 golden 仅作对照登记（cg06 型），不得当作跨实现期望。