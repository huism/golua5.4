# Benchmark 套件 — 全功能模块覆盖（PRJ-014）

- **日期**：2026-12-20
- **任务**：PRJ-014——用户指示：「补充benchmark覆盖到全部功能模块。」
- **性质**：测试基础设施 + 测量记录。**零生产代码变化**；VM 既有 16 项
  benchmark（FIN-001 矩阵）原样保留，其权威口径（security.md /
  profiling.md）不变。

## 1. 口径声明

- 权威测量 = CI 形态 `go test -run='^$' -bench=. -benchmem -count=1 ./...`
  （默认 benchtime 1s）：**exit 0，wall 123s，81 项全 PASS**（§3 数字表）。
  复核（PRJ-015 review 修复后——SetsGets/gcchurn/gccoll 增结果断言，
  每迭代一次比较、测量路径无实质变化）：冒烟 10x 81/81 PASS + 全量跑
  exit 0 81/81；全量复跑发生于三个 review 代理并行之下——计时膨胀
  ~20-36%（fib 10.2ms vs 记录 7.48ms）而 B/op/allocs 与记录一致
  （8253338 vs 8253362）——环境性非回归。§3 数字 = 原记录跑（空闲
  宿主，带一致）保持不变。
- 环境：go1.25.6 linux/amd64，WSL2，16 逻辑核，基线 005961a 工作树
  （本批新增文件未提交时测量；测量后入库）。
- 定位：本记录 = **覆盖记录 + 单次运行快照**，不是权威性能带——权威带
  纪律 = FIN-001/security.md（count=3 清洁均值）；周 CI benchmark.yml
  按 workflow 纪律记录环境。
- 负载纪律：每 timed op < 100ms（例外：StdlibTable/Sort ≈115ms/op——
  重载排序负载，b.N 低但覆盖信号足够，见 §4）；新增 65 项全部带结果
  断言（精确值或语义校验）——负载错误会 loudly 失败，不会静默降级
  （例外注记：platform——环境依赖无断言，见 §4；既有 VM 16 项——
  错误通道校验、返回值弃用，FIN-001 口径原样保留）。冒烟
  （`-benchtime=10x`）+ 权威跑（1s）双轮验证全中。

## 2. 套件地图（模块 → benchmark）

| 模块 | 文件 | benchmark | 负载口径 |
|---|---|---|---|
| VM（既有，保留） | vm_bench_test.go | VMFib/Loop/Table/String × default/Limited/Sec002/Sec003（16 项） | FIN-001 四模式 × 四负载矩阵（口径见 security.md/profiling.md） |
| lexer | pipeline_bench_test.go | LexerTokens Small/Medium/Large | 64/512/2048 行生成源全 token 流（`All()`） |
| parser（+semantic） | pipeline_bench_test.go | ParserAST Small/Medium/Large | Parse → AST；semantic 由 parser 内部 analyzer sink 驱动（无独立入口——随 parser 覆盖，见文件注） |
| compiler | pipeline_bench_test.go | CompilerCompile Small/Medium/Large | Parse+CompileMain（每轮含解析段——fresh AST，注记于文件） |
| bytecode | bytecode_bench_test.go | Dump/DumpStrip/Undump/Disassemble/DisassembleListing | medium proto 序列化（带/去调试信息）/反序列化（**ESC 分派字节后起读**——与 loader 及官方语料 round-trip 同构）/反汇编到字符串/全 listing 到 io.Discard |
| loader | loader_bench_test.go | SourceText/SourceBinary/File | Load 三路：文本源/内存二进制 chunk/文件（page-cache 注记） |
| value | value_bench_test.go | ArithInt/ArithFloat/ArithMixed/Bitwise/Compare/Convert/ToInt/Accessors | 4096-op 固定负载（转换 1024）；操作数预建——测 op 机器非构造分配 |
| table | table_bench_test.go | SetArray/GetArray/SetHash/GetHash/Iterate/SetList | 10K 数组部/5K 哈希部（字符串键）/Next 混合遍历 7000 项/SetList 1000 |
| gc | gc_bench_test.go | GCLinkSweep/GCChurn/GCCollect | 内部簿记 5K Link+Sweep（fresh group）；公共 API 20K 分配 churn / 50K 活集全 collect（Go GC 背景税含内——ADR-0004 口径） |
| pattern | pattern_bench_test.go | Find/PlainFind/Gmatch/Gsub | 经 string 库：晚匹配扫描主导/plain 快路径/`%w+` 迭代/gsub 替换 |
| coroutine | coroutine_bench_test.go | ResumeYield/Create/GoHandles | Lua 侧 1000 resume-yield 循环/2000 创建 churn；Go 侧 CreateThread→Resume→CloseThread 句柄循环（51 resumes）。**补 profiling.md §8 协程负载缺口** |
| stdlib（8 库） | stdlib_bench_test.go | String Format/Rep；Table Sort/Insert/Concat；Math；UTF8；Base；OS；Debug；Package | 每库代表性负载（固定 n；searchpath = p13 探针核实模板形态 miss 路径；OS 含墙钟调用——sanity 无精确断言） |
| stdlib io | io_bench_test.go | IOFileRoundTrip | 临时文件 500 行 write+`lines()` 读回环（page-cache 界——相对口径） |
| 公共 API（lua/） | api_bench_test.go | Lifecycle/LifecycleOpenLibs/Stack/SetsGets/FuncNoOp/FuncArgs/PCall/SetHookLine/RegistryRef/UserdataMetatable/Types（11 项） | 宿主侧机器：状态构建+拆毁/栈 100 推取/全局访问/GoFunc 边界（no-op+三参）/保护调用/线钩子（**warmup 验证钩子实触发**）/registry ref 50 循环/userdata·metatable/类型查询 |
| platform | platform_bench_test.go | IsTTY | TTY 探测 syscall 包装 ×2 流（环境依赖诚实注记） |
| runtime | —（间接覆盖） | — | PrecallLua = VM fib 负载（CallInfo 144B/调用——profiling.md §4.1 归因）；PrecallC = API FuncNoOp/FuncArgs；resume 机器 = coroutine GoHandles；hook 布线 = SetHookLine |
| ast / token | —（管线覆盖） | — | 无独立计算的数据结构——随 lexer/parser/compiler 负载覆盖 |
| cmd CLI | —（明确排除） | — | CLI = 公共 API 薄包装 + 命令行解析；进程级计时 = OS 域（进程启动成本），非模块性能——公共 API bench 已覆盖热路径 |

## 3. 实测数字（2026-12-20，单次运行；CI 形态口径）

列 = ns/op | B/op | allocs/op；表序 = 日志输出序。

### 3.1 VM 既有 16 项（与 FIN-001 带一致性核对——同宿主复现证据）

| Benchmark | ns/op | B/op | allocs/op |
|---|---|---|---|
| BenchmarkVMFib | 7482168 | 8253362 | 57318 |
| BenchmarkVMLoop | 3377599 | 320 | 5 |
| BenchmarkVMTable | 8789026 | 8393858 | 25 |
| BenchmarkVMFibLimited | 7934076 | 8253355 | 57317 |
| BenchmarkVMLoopLimited | 3903694 | 320 | 5 |
| BenchmarkVMTableLimited | 9574973 | 8393858 | 25 |
| BenchmarkVMString | 4714148 | 9961070 | 35008 |
| BenchmarkVMStringLimited | 4813398 | 9961068 | 35008 |
| BenchmarkVMStringSec002 | 4798901 | 9961062 | 35008 |
| BenchmarkVMStringSec003 | 4543374 | 9961061 | 35008 |
| BenchmarkVMFibSec002 | 7522368 | 8253347 | 57317 |
| BenchmarkVMLoopSec002 | 3516592 | 320 | 5 |
| BenchmarkVMTableSec002 | 9024542 | 8393859 | 25 |
| BenchmarkVMFibSec003 | 7436331 | 8253360 | 57318 |
| BenchmarkVMLoopSec003 | 3304488 | 320 | 5 |
| BenchmarkVMTableSec003 | 8664293 | 8393860 | 25 |

带一致性（FIN-001 清洁均值带，profiling.md §5）：fib 7.482ms ∈
7.446..7.531 ✓；loop 3.378ms ∈ 3.356..3.409 ✓；table 8.789ms ∈
8.755..8.837 ✓；string 4.714ms ∈ 4.524..4.761 ✓——**四项全部带内**。

### 3.2 新增 65 项

| Benchmark | ns/op | B/op | allocs/op |
|---|---|---|---|
| BenchmarkAPILifecycle | 849.3 | 3552 | 16 |
| BenchmarkAPILifecycleOpenLibs | 59611 | 149593 | 928 |
| BenchmarkAPIStack | 470.0 | 0 | 0 |
| BenchmarkAPISetsGets | 26328 | 41600 | 500 |
| BenchmarkAPIFuncNoOp | 161.5 | 288 | 4 |
| BenchmarkAPIFuncArgs | 238.0 | 448 | 7 |
| BenchmarkAPIPCall | 195.9 | 320 | 5 |
| BenchmarkAPISetHookLine | 80429 | 192898 | 2011 |
| BenchmarkAPIRegistryRef | 2881 | 0 | 0 |
| BenchmarkAPIUserdataMetatable | 200.8 | 176 | 2 |
| BenchmarkAPITypes | 30.33 | 0 | 0 |
| BenchmarkBytecodeDump | 39549 | 62882 | 2529 |
| BenchmarkBytecodeDumpStrip | 10760 | 15760 | 758 |
| BenchmarkBytecodeUndump | 99028 | 177274 | 7504 |
| BenchmarkBytecodeDisassemble | 649215 | 399118 | 9122 |
| BenchmarkBytecodeDisassembleListing | 559032 | 114809 | 9102 |
| BenchmarkCoroutineResumeYield | 552778 | 315083 | 5021 |
| BenchmarkCoroutineCreate | 2873189 | 5825731 | 38090 |
| BenchmarkCoroutineGoHandles | 18040 | 12376 | 264 |
| BenchmarkGCLinkSweep | 122875 | 320002 | 5000 |
| BenchmarkGCChurn | 15688305 | 33621674 | 299924 |
| BenchmarkGCCollect | 27243212 | 49798907 | 449926 |
| BenchmarkIOFileRoundTrip | 6170945 | 398961 | 15846 |
| BenchmarkLoaderSourceText | 8304 | 11416 | 171 |
| BenchmarkLoaderSourceBinary | 2448 | 2640 | 183 |
| BenchmarkLoaderFile | 13888 | 12320 | 177 |
| BenchmarkPatternFind | 1557972 | 333779 | 1511 |
| BenchmarkPatternPlainFind | 238122 | 586804 | 1011 |
| BenchmarkPatternGmatch | 11544606 | 16793234 | 122408 |
| BenchmarkPatternGsub | 1700572 | 894032 | 3908 |
| BenchmarkLexerTokens/Small | 60648 | 184482 | 362 |
| BenchmarkLexerTokens/Medium | 496910 | 1486862 | 2772 |
| BenchmarkLexerTokens/Large | 3470811 | 8139940 | 11034 |
| BenchmarkParserAST/Small | 55594 | 45744 | 1151 |
| BenchmarkParserAST/Medium | 424915 | 331803 | 8636 |
| BenchmarkParserAST/Large | 1781591 | 1327860 | 34334 |
| BenchmarkCompilerCompile/Small | 85330 | 94129 | 1517 |
| BenchmarkCompilerCompile/Medium | 690230 | 718942 | 11055 |
| BenchmarkCompilerCompile/Large | 3033993 | 2944448 | 43721 |
| BenchmarkPlatformIsTTY | 2246 | 640 | 4 |
| BenchmarkStdlibString/Format | 1297029 | 867928 | 17906 |
| BenchmarkStdlibString/Rep | 463972 | 400320 | 3005 |
| BenchmarkStdlibTable/Sort | 115296474 | 289147006 | 2007497 |
| BenchmarkStdlibTable/Insert | 3017868 | 4849537 | 30021 |
| BenchmarkStdlibTable/Concat | 2382231 | 1451598 | 10016 |
| BenchmarkStdlibMath | 1455865 | 1440333 | 10005 |
| BenchmarkStdlibUTF8 | 2609521 | 3232319 | 28005 |
| BenchmarkStdlibBase | 775317 | 839205 | 7906 |
| BenchmarkStdlibOS | 1425345 | 576320 | 4005 |
| BenchmarkStdlibDebug | 5433029 | 7520320 | 43005 |
| BenchmarkStdlibPackage | 3040840 | 779520 | 12005 |
| BenchmarkTableSetArray | 311712 | 1053032 | 15 |
| BenchmarkTableGetArray | 16549 | 0 | 0 |
| BenchmarkTableSetHash | 1227195 | 2747761 | 96 |
| BenchmarkTableGetHash | 225801 | 0 | 0 |
| BenchmarkTableIterate | 166836 | 256001 | 2000 |
| BenchmarkTableSetList | 8113 | 32768 | 1 |
| BenchmarkValueArithInt | 8352 | 0 | 0 |
| BenchmarkValueArithFloat | 12836 | 0 | 0 |
| BenchmarkValueArithMixed | 6013 | 0 | 0 |
| BenchmarkValueBitwise | 8256 | 0 | 0 |
| BenchmarkValueCompare | 23435 | 0 | 0 |
| BenchmarkValueConvert | 11378 | 2976 | 924 |
| BenchmarkValueToInt | 0.7855 | 0 | 0 |
| BenchmarkValueAccessors | 1628 | 0 | 0 |

## 4. 诚实注记

- **io / platform**：数字 page-cache / syscall 绑定，环境依赖——仅相对
  比较口径；platform 仅 2 个 syscall 包装函数（无算法内容可测）。
- **管线生成器**：do…end 48 行分组——官方主函数局部变量上限 200
  （MAXVARS，"too many local variables"），块作用域于 `end` 释放。
- **Undump 契约**：reader 自 ESC 分派字节**之后**起读（官方 f_parser 经
  zgetc 消费首字节；loader `src[1:]` 与语料 round-trip helper 同构）。
- **stdlib 覆盖 = 每库代表性负载**，非逐函数穷举（套件地图 = 模块级
  覆盖口径）。
- **OS 负载**含墙钟调用（getenv/time/clock）——sanity 校验，无精确断言。
- **GC 公共 API 数字含 Go GC 背景税**（ADR-0004 口径：物理回收 = Go GC；
  Lua 层簿记 = GCLinkSweep 内部项）。
- **StdlibTable/Sort 负载偏重**（200 × 1000 元素排序 ≈ 115ms/op → b.N 低）
  ——覆盖信号足够，非精确带。
- **SetHookLine**：warmup 调用验证钩子实触发（防静默测空）；线钩子
  Go 回调开销面（80µs/op ≈ 500 行 × 回调）。
- **协程 GoHandles**：CreateThread+Resume 循环驱动 Lua body（Go 侧句柄
  机器）；51 resumes = 50 yields + 1 完成。
- **cmd CLI 排除**：进程启动计时 = OS 域测量，非模块性能；CLI 为公共
  API 薄包装（api_bench 覆盖热路径）。

## 5. 复现

```bash
# 权威口径（CI benchmark.yml 同形）
go test -run='^$' -bench=. -benchmem -count=1 ./...
# Make 入口
make bench
# 快速冒烟（10 迭代/项，验证负载与断言）
go test ./tests/benchmark -run '^$' -bench . -benchtime=10x
```