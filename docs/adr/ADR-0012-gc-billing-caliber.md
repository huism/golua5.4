# ADR-0012: GC 计费口径——pacing 与预算共用结构估算口径（暂不分离的决定）

- **Status**: Accepted
- **Date**: 2026-12-20

## Context

GC-010 的后半任务（TASKS «Phase 7» GC-010 行：pacing/预算口径分离研究，
KI-048 登记）要求评估「pacing 估算与 SEC-002 预算测量分离」的 ADR 级选项。
调查基于三组已核实事实：

**1. 计数器层面已经分离（SEC-002 落地时即如此）。** 两个消费者读两个不同
计数器，同一批计费chokepoint（Link 事件 + 表增长增量）喂两者：

- **pacing**：`Ledger.GCDebt`（有符号；Add/Del 增减、SetDebt 守恒重置
  lstate.c:89-96、setpause 停车、restart 归零 lapi.c:1147-1150）→
  condGC debt>0 门（lgc.h:167-169）+ incstep 工作预算
  （debt/work2mem×stepmul + stepsize）。
- **预算（SEC-002/ADR-0010）**：`Group.memAlloc`（单调不减——gc.go 注释
  「the budget bounds total allocation work, so GC reclamation does not
  restore capacity」）→ `MemoryUsed()` + 分配前投影 vs `MemLimit`
  （runtime/budget.go CheckMemory）→ "memory budget exhausted"。

**2. 但两者共用同一尺寸估算口径。** TD-005(3)：无 interning——每次创建
都计费（官方 luaS_newlstr 命中臂零计费）；TD-005(7)：Go 侧结构估算
（SizeObjectBase=104——gc.go:112-119 的 Go 结构布局推导，+ len；官方为
C sizeof：sizelstring/sizetable/...）。两口径均**保守向**：计费 ≥ 官方
⇒ debt 更早过零 ⇒ 收集 cycle 更早启动（liveness 安全方向）；预算单调
保守 ⇒ 限额触发不晚于官方用量。分歧面仅在 pacing 可观察量（step 计数、
count 残差），不在保留性/存活性。

**3. 实测分歧面有界且已登记（CONF-001 调查，2026-12-19 C harness ground
truth——liblua.a 静态链 + G(L) debt 探针）。** 官方表有效计费 ≈68B/表
（dosteps 100 轮 +20504B/300 表）vs golua54 ≈367B/表结构计费 → gc.lua:201
`dosteps(10) < dosteps(2)` 薄窗：官方 d₁≈−2882 ∈ (−4096,−2048]（step(2)
两次过零=2、step(10) 一次=1）vs golua54 d₁=+56924（两者皆 1，"1<1"
false）→ standalone FAIL 登记 KI-048（套件上下文通过——上下文敏感）；
gc.lua:487 `collectgarbage("count") <= m + 1` 1KB 残差容差：golua54 CLI
实测 1.03（超 0.03KB），而官方自身宿主敏感（CLI 0.68 ✓ / luaL_dofile
宿主 1.93 ✗）→ 登记 KI-049。步进引擎算术（GCSTEP 累积/setdebt 守恒/
condGC 门/incstep stepsize/setpause/fullinc/LUAI 常量 200-100-13）逐项
验证为忠实镜像——分歧纯为输入口径，非引擎 bug。

**4. 计费面变化能暴露潜伏缺陷（GC-010 调查期间的实证）。** 计费接线
改变 debt 累积节奏，从而改变 GC step 在指令流中的落点与 blast 深度——
OP_VARARG MultRet 增长点的 stale-top 危害（finalizer 推送覆写运行中
表达式的寄存器）由此暴露并修复（fd8de55，官方 Protect/savestate
lvm.c:1120,1127,1887 镜像 + 确定性回归钉）。这证明口径/节奏变化是
**行为级**风险的放大器，不止是计数差异。

## Decision

**维持统一结构估算口径（选项 A）**：pacing（Ledger.GCDebt）与预算
（memAlloc）继续共用 TD-005(3)/(7) 尺寸口径；**不**实施校准保真估算，
**不**实施双口径分离。KI-048/KI-049 维持登记偏差；薄边际断言全套件
分类落 docs/compatibility/gc-memory.md「薄边际断言分类」节。

**复评触发器**（任一成立 ⇒ 启动选项 B 设计并修订本 ADR）：

1. pacing 敏感的一致性失败超出 KI-048/KI-049 登记面——套件上下文出现
   新的 step 计数/count 残差失败，或出现真实行为/存活性分歧；
2. SEC-002 预算需要针对官方字节簿记做宿主可观察校准（现 memAlloc
   单调保守口径满足 ADR-0010 限额语义，无此需求）;
3. interning 评估落地（TD-005(3) 口径变化 ⇒ pacing 与预算两面同时
   移动，必须复评）；
4. 任何口径/计费面变化后 GC step 落点矩阵（raise-site 矩阵：
   OP_VARARG/OP_CLOSURE/OP_CONCAT/OP_NEWTABLE/表增长/字符串计费点）
   需要重新全量验证时（见 Consequences 负面项）。

## Alternatives

- **B. 校准保真估算（双口径分离）**：pacing 侧按参考构建的 C sizeof 逐
  类型校准（string/table/function/...），预算侧维持结构估算。改善
  :201/:487 保真度；但 (1) C sizeof 是构建特定的移动靶（指针宽度/对齐/
  padding 随平台变化），「保真」目标本身不稳定；(2) Go 实际内存布局与
  C 不同——校准只是「簿记保真」而非「物理保真」；(3) 双估算表使审计面
  翻倍（GC-010 接线审计刚把单口径的站点矩阵走通一遍）；(4) 全部 count
  golden（cg06/m03 形状族、GC-003 口径登记）与 SEC-002 预算测试需重
  验证；(5) 官方 :487 断言自身宿主敏感（0.68 vs 1.93）——即便校准，
  该断言仍随宿主翻转，收益上限有顶。
- **C. interning 保真**：引入 stringtable（官方命中臂零计费），消除
  TD-005(3) 保守超额——但改变字符串身份语义（%p 地址族 KI-050），与
  ADR-0002 值表示的留待决定冲突，波及面大（常量去重、比较、golden 全
  族）。不在本 ADR 范围；若未来启动 interning 评估，触发器 3 强制复评。
  （**GC-012，2026-12-20：评估已启动并完成——结论 = 维持暂缓/未采纳，
  触发器 3 维持不活动；记录见 Consequences «触发器 3 已评估» 注记与
  gc-memory.md «GC-012 Interning 评估» 节**）
- **D. 预算侧改用 Go runtime 实测（runtime.MemStats 等）**：物理内存
  口径——脱离官方字节簿记语义（官方无对应可观察量）、跨平台不可移植、
  与 ADR-0010「分配计数（ADR-0004 统计口径）」的决策表行冲突。拒绝。

## Consequences

- **正面**：单一簿记路径（审计面最小——GC-010 接线已按单口径走通全部
  站点矩阵）；保守方向同时保护 liveness（cycle 早启动）与预算安全
  （限额不晚触发）；既有 golden/登记全部继续有效；薄边际偏差有界
  （0.03KB 级 / standalone 上下文级）且官方自身翻转（:487 宿主敏感）
  证明「追平」没有稳定靶。
- **负面**：standalone :201 维持 FAIL（KI-048 登记，套件上下文通过）；
  count 绝对值维持不可移植比较（TD-005(7)，cg06 族登记）；若未来
  pacing 敏感失败扩大，选项 B 的设计成本（双估算表 + golden 重验证 +
  raise-site 矩阵重走）必须支付——触发器 1-4 即为此设。
- **中性**：计数器分离已存在（Ledger 有符号 vs memAlloc 单调）——选项
  B 落地时无需重构计数器，只需 pacing 侧第二估算表；GC-010 调查证明
  计费节奏变化会改变 GC step 落点并可能暴露潜伏缺陷（fd8de55），故
  **任何口径变化都必须重走 raise-site 矩阵全量验证**，不止 count
  golden——此义务记入触发器 4。
- **触发器 4 已落实（2026-12-20，GC-011）**：raise-site 矩阵全量
  复核完成——官方 22 处 debt-gated step 机会逐行源码核验 →
  golua54 对照：无缺失站点；三族 pacing 级分歧登记 TD-005(10)-(12)
  （plain/guard 增长过步·保守向 / API 入口步进密度缺席·登记边界
  corollary / runerror 非循环路径豁免）；矩阵全表 =
  docs/compatibility/gc-memory.md «Step/Raise 站点矩阵»。复核结论
  维持本 ADR 决定：统一保守口径继续有效，触发器 1-3 仍不活动。
- **触发器 3 已评估（2026-12-20，GC-012）**：interning 评估启动并完成
  ——官方 luaS_newlstr/internshrstr/addk 机制逐字核实 × golua54 五轴
  影响面评估（计费口径 / count 形状 / %p 身份 / 键身份 / 常量去重）→
  **结论 = interning 维持暂缓（未采纳）**：身份语义需值表示变更
  （ADR-0002 冲突——Go string 内联无稳定地址），收益面限于 %p 身份与
  count 口径（均已登记，FAIL(expected) 非阻断），波及面 = 触发器 3
  联动与 golden 全族重验。触发器 3 的成立条件（interning 落地 ⇒
  TD-005(3) 口径变化）未成立 → **维持不活动**，统一保守口径决定
  不变。记录 = docs/compatibility/gc-memory.md «GC-012 Interning 评估»
  节。

## Validation

- C harness ground truth（2026-12-19，liblua.a 静态链 + G(L) debt 探针，
  /tmp/debt_harness）：官方/golua54 debt 轨迹逐项对照（debt₀/threshold/
  d₁/step 预算/setpause 公式）——全文见 docs/PROGRESS.md «验证记录»
  Phase 7（GC-008/GC-009）节；步进引擎算术忠实镜像逐项核实。
- 薄边际断言全套件分类（gc.lua:201/:473/:475-476/:487/:205-207、
  api.lua:833-857/:1322-1324、events.lua:385-392、gengc.lua、
  all.lua:109-119）：docs/compatibility/gc-memory.md「薄边际断言分类」
  节——薄边际面 = 仅 :201/:487 两处（KI-048/KI-049 登记）。
- 一致性：scripts/test-conformance.sh EXIT 0（per-file gc.lua FAIL =
  KI-048 登记、suite-basic gc.lua FAIL = KI-049 登记、unexpected FAIL 0）。
- GC-010 计费电池：tests/integration/gc010_billing_test.go（8/8 精确
  delta，SizeObjectBase+len 口径）+ tests/differential/gc010_billing_diff_test.go
  （行为平价——嵌入确定性探针对官方 5.4.9 字节级一致，2026-12-20 实测）。
- stale-top 危害回归钉：tests/integration/vararg_gc_raise_test.go 双侧
  验证（有修复 bad=0/fired=200 = 官方 golden 2026-12-20 捕获；无修复
  bad=1/fired=201——finalizer 函数覆写 select 寄存器槽）。