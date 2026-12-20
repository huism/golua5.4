# Profiling 性能画像记录（FIN-002）

- **日期**：2026-12-20
- **任务**：FIN-002——代表性负载 CPU/alloc profile（pprof）+ benchmark
  对比表落文档；未测项诚实标注 NOT MEASURED。
- **性质**：测量任务，零代码变化。profile 二进制文件仅为构建产物，
  存放 `/tmp/fin002_*_{cpu,mem}.out`，**不入库**（CLAUDE.md §5）。

## 1. 口径声明

- 本记录是**归因画像**（哪个站点花费/分配了什么），不是性能带统计。
  profile 跑为每负载单跑（count=1）、`-benchtime=5s`、带采样开销；
  权威性能带 = FIN-001（docs/compatibility/security.md «性能记录»
  «FIN-001 复测»，count=3、默认 benchtime 1s、无 profiling）。
- benchmem 数字（ns/op、B/op、allocs/op）为 testing 框架**精确计数**；
  pprof 站点拆分为**采样估算**（Go MemProfileRate 采样 + pprof 放大）——
  小总量负载（loop 全跑仅 ~0.6MB 自身分配）的对象级估算噪声大
  （实测：PrecallLua objects 估算 2.08/op vs 精确 1 宿主调用/op），
  绝对值一律以 benchmem 为准。
- 分派计数（315,222 / 400,010 / 600,015）= 节首二分探针实测
  （security.md «负载分派计数»；vm_bench_test.go generousBudget 注释），
  非假设。strwork 分派数未单独实测（不编造，维持 security.md 口径）。

## 2. 环境与方法

- 宿主：AMD Ryzen 7 9800X3D（8 核 16 线程）/ WSL2 linux/amd64 /
  go1.25.6（与 FIN-001 同宿主；FIN-001 基线核对见 security.md）。
- 采集（每负载串行单跑，避免并行采样互染）：

  ```bash
  go test ./tests/benchmark -run '^$' -bench '^BenchmarkVM<X>$' \
    -benchtime=5s -benchmem \
    -cpuprofile=/tmp/fin002_<X>_cpu.out -memprofile=/tmp/fin002_<X>_mem.out
  ```

  X ∈ {Fib, Loop, Table, String}（四负载 = FIN-001 矩阵默认模式列）。
- 分析：`go tool pprof -top`（CPU 默认 samples；alloc 加
  `-sample_index=alloc_space` / `alloc_objects` / `inuse_space`）+
  `-peek` 调用方归因（Builder.grow ← strings.Join ← luaVConcat；
  Table.Get ← execTable ← dispatch；mapaccess2 ← getHash）。

## 3. Profiler 开销（profile 跑 vs FIN-001 清洁均值）

| 负载 | FIN-001 均值 | profile 跑 | 采样税 |
|---|---|---|---|
| fib(22) | 7.490 ms | 8.095 ms | +8.1% |
| sumloop(200000) | 3.380 ms | 3.449 ms | +2.0% |
| tabloop(100000) | 8.799 ms | 8.680 ms | −1.4%（噪声带内） |
| strwork(5000) | 4.662 ms | 5.434 ms | **+16.6%** |

观察：alloc 采样税集中于分配密集负载（strwork +16.6%——每迭代
~7 次分配 × GC 扫描联动）；纯分派负载影响小（loop +2.0%）。故本
记录结论以**站点归因**为准，绝对性能以 FIN-001 带为准。

## 4. 负载画像

### 4.1 fib(22) —— 递归调用分派

精确（benchmem）：8,095,006 ns/op；8,253,690 B/op；57,317 allocs/op；
分派 315,222/调用 → **≈25.7 ns/分派（绝对）**。

CPU（总样本 7,880ms）：

- `vm.Execute` cum 81.2% / `dispatch` cum 81.2%——解释器循环主导。
- **全局名解析 ≈31.7%**：`execTable` cum 31.7%（调用方 dispatch）←
  `Table.Get` cum 26.7% ← `getHash` → `runtime.mapaccess2` cum 21.7% +
  `aeshashbody` 14.2% flat（Go map 字符串键哈希）。机制：递归体
  `fib(n-1) + fib(n-2)` 每次调用经 GETTABUP 解析全局 `fib` 两次
  （~114,626 次哈希查找/op）。**语义注**：与官方 5.4 等价（GETTABUP
  每访问一次全局表哈希查找）——这是动态全局解析的成本，非缺陷；
  负载设计口径 = 测含全局解析的完整热路径（局部化递归可消去此段）。
- `CheckInterrupt` 1.9% flat（每分派中断检查门，见 §4.2 同项）。
- `runtime.futex` 8.4%（分配器/GC 同步）；`regIdx` 2.0% flat；
  `getarg`（inline）1.5%；`frameClosure` cum 2.5%；`normalizeKey`
  1.5% flat（字符串键规范化）。

alloc：

- `vm.PrecallLua` **99.9%**（6.44GB flat 估算）——每 Lua 帧一个
  `CallInfo` 堆分配（frame.go:75 `ci := &runtime.CallInfo{...}`）。
- 调用数算术核对：naive 递归 fib(n) 调用数 = 2·F(n+1)−1；F(23) =
  28657 → fib(22) = 57,313 次调用 ≈ allocs/op 57,317（+4 harness）。
  平均 8,253,690/57,313 = **144.0B/调用** = CallInfo size class
  （字段合计 136B：4×int + uint16 + int + int + bool + 5×int +
  *Error + func + int + int，对齐后 136B → 144B 类）——精确闭合。
- inuse（跑毕 Close 后）：仅 runtime 残留（allocm/acquireSudog），
  无 Lua 对象驻留——Close 拆毁口径一致（GC-007 基线复认）。

### 4.2 sumloop(200000) —— 最紧内循环

精确：3,449,480 ns/op；338 B/op；5 allocs/op；分派 400,010/调用 →
**≈8.6 ns/分派（绝对）**。

CPU（总样本 6,260ms）：

- `Execute` cum **99.2%**——纯分派负载，无外部机器。
- `regIdx` **15.0% flat**——寄存器索引计算 = 单点最大 flat 站点。
- `State.Get`（inline）12.8% / `State.Set`（inline）10.4%——寄存器
  读写访问器。
- **`CheckInterrupt` 10.9% flat**——每分派中断检查门
  （interrupt.go:68：`atomic fn.Load` + nil 检查 + raise 窗口检查；
  非内联调用路径）。默认模式下的语义必需（信号/调试 hook），但与
  security.md «首版门直接调用不可内联 CheckBudget +4-5%» 观察**同族**
  ——可内联门化（调用前字段测试，HasBudget 拆分同型）为优化候选
  §7(a)，本批不实施。紧循环中门成本占比最高（分派越轻占比越大：
  fib 1.9% / loop 10.9% / table 4.0%）。
- `execArith` cum 47.3%（`arithReg` cum 39.6% + `noErr.func6` 8.3% +
  `noErr` inline 3.0%）；`execForloop` cum 23.3%（`execFor` 27.5% 含
  `forWindow` 11.3%）。

alloc：

- 精确 338 B/op / 5 allocs——golua54 主站点 = `PrecallLua`（每宿主
  调用一个 CallInfo）。pprof 对如此小总量的站点拆分噪声大（见 §1），
  分配谱顶部为 harness/profiler 自身（StartCPUProfile 25.3% /
  allocm 21.9% / flate 19.3%）——**诚实标注**：低分配负载的 alloc
  profile 被 profiling 自身开销主导，站点归因仅限 PrecallLua 一项。

### 4.3 tabloop(100000) —— 表构建/探测

精确：8,679,596 ns/op；8,393,970 B/op；25 allocs/op；分派 600,015/
调用 → **≈14.5 ns/分派（绝对）**。

CPU（总样本 7,850ms）：

- `Execute` cum 88.4% / `dispatch` cum 79.6%；`execTable` cum **49.2%**
  （表读写分派主导）← `Table.Set` cum 25.6% / `State.Get`（inline）
  8.8% / `getInt`（inline）2.4%。
- `memclrNoHeapPointers` **11.9% flat** + `madvise` 3.3%——大数组增长
  的 Go runtime 页面管理（清零/复制 + 页返还）。
- `regIdx` 9.7% flat；`CheckInterrupt` 4.0% flat；`futex` 2.2%。

alloc：

- `table.(*Table).growFor` **99.88%**——数组部分倍增增长重分配
  （每调用新建表，长到 100K 项）；≈8.4MB/op（benchmem 精确）；
  25 allocs/op（增长序列 + CallInfo + 小项）。

### 4.4 strwork(5000) —— 字符串/模式/stdlib 入口

精确：5,434,290 ns/op；9,961,192 B/op；35,008 allocs/op（≈**7
allocs/迭代**、≈2.0KB/迭代）；分派数未单独实测（NOT MEASURED）。

CPU（总样本 8,780ms）——分配密集画像：

- `runtime.futex` **15.5%**（GC/分配器同步——高分配 churn 联动）。
- GC 扫描机器可见：`scanobject` cum 6.3% / `findObject` 4.2% /
  `nextFreeFast` 2.1% / `scanblock` 2.2% / `tgkill` 2.5% /
  `asyncPreempt` 1.5% / `madvise` 1.7%——**Go GC 税**随分配率上升。
- `memmove` 6.4%（字符串复制：concat 结果 + []byte 转换）；
  `aeshashbody` 4.9%（map 哈希：每迭代 `string`/`os` 全局解析 +
  os.getenv 环境查找）；`Table.Get` cum 10.4%（每迭代全局名解析）。

alloc（pprof 总量 11,383MB ≈ 10.2MB/op，含 setup；精确 9.96MB/op）：

- `string.findAux` **flat 39.0%**——PrepState 实参 `[]byte(s)` 主题
  转换复制（find.go:101；pattern.go:104 PrepState 持切片引用不复制，
  复制在转换处）≈768B/find（主题 s..s = 384×2 = 768B）。Go
  []byte(string) 转换 = 复制语义；官方 C 路径 char* 指针零复制。
- `luaVConcat` → `strings.Join` → `Builder.Grow` **cum 46.3%**
  （flat 1.5% + grow 38.5%）——concat 结果缓冲堆预分配（Grow 总长
  后写入）：768B/concat × 5000/迭代。官方 luaV_concat 的缓冲策略
  本记录未逐行核验（**UNVERIFIED**——若实施 §7(c) 须先核验 lvm.c）。
- `precallC` flat 14.6% / cum 53.6%——每 find/getenv 调用的 C 边界
  机器；`value.Str`→`NewString` 6.3%——匹配结果字符串装箱
  （≈128B/匹配，Object 基址 + len 口径）。

## 5. Benchmark 对比表（默认模式；profile 跑 + FIN-001 带）

| 负载 | ns/op（profile 跑） | B/op | allocs/op | 分派/调用 | ns/分派（绝对） | FIN-001 清洁均值 |
|---|---|---|---|---|---|---|
| fib(22) | 8,095,006 | 8,253,690 | 57,317 | 315,222 | ≈25.7 | 7.490 ms（7.446..7.531） |
| sumloop(200000) | 3,449,480 | 338 | 5 | 400,010 | ≈8.6 | 3.380 ms（3.356..3.409） |
| tabloop(100000) | 8,679,596 | 8,393,970 | 25 | 600,015 | ≈14.5 | 8.799 ms（8.755..8.837） |
| strwork(5000) | 5,434,290 | 9,961,192 | 35,008 | 未实测 | 未实测 | 4.662 ms（4.524..4.761） |

- 受限模式（SEC-001/002/003）4×4 矩阵与**边际门成本**（预算门
  1.4-2.0 ns/分派 = SEC-001 − 默认差值/分派数）不在本记录重复——
  权威 = security.md «性能记录» «FIN-001 复测»。注意两个 ns/分派
  口径不同：本表 = 绝对分派成本（含全部机器）；security.md = 受限
  门边际成本。
- B/op·allocs/op 四模式全同（FIN-001 实测——门零分配成本），故本表
  分配列对全模式有效。

## 6. 跨负载观察

1. **每帧一个 CallInfo**（144B size class）是 Lua 调用的基础分配成本：
   fib = 57,313 调用 × 144B 精确闭合；宿主调用路径同型（loop 1
   CallInfo/op）。递归深度负载的分配率 ∝ 调用数。
2. **全局名解析是递归负载的最大 CPU 段**（fib ≈31.7%）：GETTABUP →
   Go map 哈希（aeshashbody 14.2%）。语义与官方等价（每访问一次
   哈希查找）；热递归局部化是 Lua 侧惯用法，非实现缺陷。
3. **每分派双门**（CheckInterrupt + HasBudget/CheckBudget）在紧循环
   中可见：CheckInterrupt 10.9% flat（loop）；预算 cell 常驻地
   +3.4..+8.9%（FIN-001 SEC-002 观察，security.md）。
4. **分配密集负载付 Go GC 税**：strwork futex 15.5% + 扫描机器
   ~15% cum——物理回收由 Go GC 负责（ADR-0004 口径）的运行时成本
   面，首次以 pprof 量化。
5. **表增长 = 页面管理成本**：tabloop memclr 11.9% + madvise 3.3%
   ——大数组倍增的 Go runtime 侧成本，与 growFor 分配 99.9% 一致。

## 7. 优化候选登记（仅观察，本批不实施）

FIN-002 为测量任务；实施须相应 ADR 复评 + benchmark 全矩阵重验
（与 FIN-001 SEC-002 登记同纪律）：

- **(a) CheckInterrupt 可内联门化**：每分派 atomic fn.Load 调用路径
  在紧循环 10.9% flat；候选 = 调用前字段测试（HasBudget 拆分同型，
  security.md SEC-002 观察族）。语义约束：hook 安装竞态（CAS 替换
  逻辑，interrupt.go）必须保持。
- **(b) findAux 主题 []byte 转换复制**：≈768B/find（39.0% strwork
  分配面）；候选 = string 索引 matcher 接口或缓冲复用。波及面 =
  pattern 包接口（PrepState 签名）。
- **(c) luaVConcat strings.Join 堆缓冲**：38.5% strwork 分配面；
  候选 = 小 concat 栈式缓冲。**前置**：官方 lvm.c luaV_concat 缓冲
  策略核验（本记录 UNVERIFIED）。

## 8. NOT MEASURED（诚实标注）

- 受限模式（SEC-001/002/003）CPU/alloc profile——本批仅默认模式。
- 协程密集负载画像（2026-12-20 补注（PRJ-014）：benchmark 套件已补代表性
  协程负载——tests/benchmark/coroutine_bench_test.go（resume-yield 循环/
  创建 churn/Go 侧句柄循环）；pprof 画像仍未采集，维持 NOT MEASURED）。
- GC step 成本专项 profile（gc-memory.md 有 pacing 口径测量，无
  pprof 画像）。
- stdlib fuzz 负载画像。
- strwork 分派计数（二分探针未跑——维持 security.md 口径，不编造）。
- SEC-003 分支级成本（security.md 已登记 NOT MEASURED——低于宿主
  分辨力）。
- 官方 C 构建的跨实现性能对比（超出本任务范围；官方构建定位 =
  一致性/差分参考，scripts/setup-reference.sh 口径）。
- loop 负载 alloc 站点细拆（小总量 → 采样估算噪声；绝对值以
  benchmem 为准）。

## 9. 复现

```bash
# 采集（§2 命令模板，X ∈ Fib|Loop|Table|String）
go test ./tests/benchmark -run '^$' -bench '^BenchmarkVMFib$' \
  -benchtime=5s -benchmem -cpuprofile=/tmp/fin002_Fib_cpu.out \
  -memprofile=/tmp/fin002_Fib_mem.out
# 分析
go tool pprof -top /tmp/fin002_Fib_cpu.out
go tool pprof -top -sample_index=alloc_space /tmp/fin002_Fib_mem.out
go tool pprof -peek 'PrecallLua$' /tmp/fin002_Fib_mem.out
```

profile 文件为构建产物不入库；本记录 = 全部结论的权威落点。