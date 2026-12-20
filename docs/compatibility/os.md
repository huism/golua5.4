# os 库兼容矩阵（Lua 5.4.9 基准）

STD-008 专矩阵（language.md 标准库行指向本文件）。状态图例：
✅ 已实现且有测试证据 | ❌ 明确不支持（边界）| 🚧 开发中。
证据列记录测试/差分/commit 依据；无证据不得标 ✅。

探针电池位置：`testdata/scripts/os_lib/`（o1-o9 + o12-o18，
goldens 官方 5.4.9 **先捕获**，md5 防漂移守卫内嵌于 Go 测试
（integration/differential 双份 md5 map）；探针以 cwd = 临时空目录
运行——o9 自建文件（rmtest.txt/rn_a.txt→rn_b.txt）、os.tmpname 写
/tmp 并自删，副作用不入仓库树）。

架构：os 库为**独立原生函数集合**——无 userdata 元表族（区别于
io 的 FILE*）、无 registry 槽。date/time 核心镜像 loslib.c 的
struct-tm 层：getfield/getboolfield/setallfields/checkoption/
l_checktime、strftime 说明符引擎（C99 LUA_STRFTIMEOPTIONS 集：
1 字符块 "aAbBcCdDeFgGhHIjmMnprRStTuUVwWxXyYzZ%" + E/O 两字符块
"CcEExXyY" / "deHOmOSuUvwWy"，C locale 下为基底的恒等——renderSpec
剥前缀渲染基底），以及 int32 tm_year 可表示性边界（官方
"date/time result cannot be represented in this installation" 错误
背后：tm_year = year-1900 须 ∈ [INT_MIN, INT_MAX]）。参数错误名通道
骑 STD-007 A1 seam（os 函数为全局 os 表字段 → "os.<name>"）；
getfield 字段错误为裸 luaL_error（无参数装饰）。

## 表面矩阵

| 表面 | 状态 | 证据 | 备注 |
|---|---|---|---|
| os 表 11 名（clock/date/difftime/execute/exit/getenv/remove/rename/setlocale/time/tmpname，官方 syslib[] 注册序） | ✅ | o1_surface golden + e2e + live 差分字节一致；TestOSSurface 排序键钉 | 注册序 = 官方（library.go osReg）；无元表/registry |
| os.date（!format 时间戳 + strftime + "*t" 表形） | ✅ | o2/o3/o4/o5 golden + e2e + 差分 | optstring(1,"%c") + l_checktime(2)；'!' → UTC（gmtime 臂）；"*t" → 九字段表（setAllFields）；strftime 循环逐字（loslib.c:305-341） |
| os.date strftime 说明符集（C99 1 字符块 + E/O 两字符块） | ✅ | o4（37 说明符）+ o5（19 E/O）golden + e2e + TestOSStrftimeSpecs | checkoption 校验（1 字符块先扫，E/O 两字符块在 '\|' 分隔符后 oplen=2）；非法 → "invalid conversion specifier '%<剩余格式>'"（含全部剩余字符——o16 钉 "%Qxy"/"%E"/"%O"/尾 "%"）；E/O = 基底恒等（C locale） |
| os.date 可表示性边界（int32 tm_year） | ✅ | o17 golden（6.5e16→2059769972 OK / 6.8e16 错误 / -6e16 OK / -7e16 错误）+ e2e + TestOSRepresentability | timeRepresentable（Go time.Unix 内部回绕守卫）+ dateRepresentable（tm_year ∈ int32）；官方 stm==NULL 臂 |
| os.date 错误通道（说明符/时间参数/表示性） | ✅ | o6 golden + e2e + TestOSDateErrors | 说明符 argerror 名臂 'os.date'；2^62/-2^62 → 表示性裸错误；"notanumber"/1.5 → checkinteger 通道（"number expected, got string" / "number has no integer representation"） |
| os.time（表形九字段 + 归一化回写 + 默认值） | ✅ | o7 golden + e2e + TestOSTimeRoundTrip/FieldErrors/MutatesTable | getfield year/month/day d=-1（必需）/hour d=12/min·sec d=0；getboolfield isdst；time.Date 本地 zone mktime 等价（归一化 month 13→次年 1 月——o7/o14 钉）；**setallfields 回写输入表**（o14 钉九字段归一值） |
| os.time 字段错误（裸 luaL_error） | ✅ | o7/o13 golden + e2e + TestOSTimeFieldErrors | "field 'month' missing in date table"（d=-1 缺失）/"field 'year' is not an integer"（toIntegerX 失败）——**无参数装饰**（裸 luaL_error，非 argerror）；非表 → checkTable typeerror |
| os.time isdst 字段（getboolfield → mktime DST） | ✅（记录形） | o7 golden（isdst=false）+ e2e + TestOSTimeIsdstIgnored | **登记偏差 KI-037**：golua54 读 isdst（getboolfield）但**丢弃**——Go time.Date 仅从 location 解析 DST；glibc mktime 强制 tm_isdst 偏移。无 DST 宿主两侧一致（isdst=false/缺失）；DST zone 真值 isdst 分歧（官方 1672498800 vs golua54 自然值 1672502400） |
| os.difftime（两操作数 → lua_Number） | ✅ | o8 golden + e2e + TestOSDifftime | checkinteger×2（l_checktime）；差推为 float（50.0/1.0）；错误通道（缺参/字符串/非整浮点）钉 |
| os.execute（"sh -c" spawn + execresult） | ✅ | o9 golden + e2e + 差分 | system(cmd) 臂：exec.Command("sh","-c",cmd) + **继承 stdio**（os.Stdin/Stdout/Stderr——Go exec 默认 /dev/null）；luaL_execresult 镜像（exit-0→true，else nil + what + stat）；NULL cmd → shell 可用性（LookPath("sh") 布尔）；**登记偏差 KI-039**（平台形态） |
| os.exit（状态计算 + lua_close 臂） | ✅ | o18 golden（错误通道）+ e2e + TestOSExitErrorChannel/ExitCodes（子进程再执行） | boolean → EXIT_SUCCESS/FAILURE，else optinteger（默认 0）；arg2 真值 → CloseState（lua_close 臂）；os.Exit。**退出码通道子进程钉**（成功 exit 终止进程——pcall 不能捕获）：0/0/1/3/3/255 与官方一致；错误通道（"x"/{}/1.5）raise 先于 exit（in-process 安全） |
| os.getenv（getenv → nil 臂） | ✅ | o9 golden + e2e + TestOSGetenv | getenv(checkstring(1))；NULL → nil（lua_pushstring(NULL) 臂）；数字强制（42 → "42"，未设 → nil） |
| os.remove / os.rename（fileresult） | ✅ | o9 golden + e2e + TestOSRemoveRename | remove → fileresult(**filename**)（失败消息**前缀**文件名）；rename → fileresult(**NULL**)（失败消息**裸** strerror，无前缀——o9/o13 钉）；errnoOf glibc strerror 表 |
| os.tmpname（mkstemp 形态） | ✅（记录形） | o9/o13 golden + e2e + TestOSTmpname | 官方 POSIX mkstemp "/tmp/lua_XXXXXX" + close（文件留）；golua54 os.CreateTemp("","lua_") + Close（前缀+位置+存在钉，**后缀长度/TMPDIR 登记偏差 KI-038**）；失败 → "unable to generate a unique filename" |
| os.clock（CPU 时间秒） | ✅ | o9 golden（type）+ e2e + TestOSClock | clock()/CLOCKS_PER_SEC 浮点；Unix Getrusage(RUSAGE_SELF)（utime+stime）/Windows GetProcessTimes（原始 100ns 计数和，非 Filetime.Nanoseconds 纪元偏移）——**build-tagged，自身无 unsafe**（stdlib 预封装绑定）；windows/darwin 交叉编译核实 |
| os.setlocale（category 校验 + C locale） | ✅（记录形） | o15 golden + e2e + TestOSSetlocale/ MiscErrorChannel | optstring(1,NULL) + checkoption(2,"all") category；**登记偏差 KI-036**：golua54 无 locale 层——nil/"C" → "C"，其他无法兑现 → nil（官方 setlocale-NULL 臂）；category 仍校验（"invalid option '<name>'"）；非字符串 locale → checkstring 通道 |
| 参数错误名通道（A1 seam） | ✅ | o13 golden + e2e + 差分 + TestOSMiscErrorChannel | runtime.State.ArgName——os 函数为全局 os 表字段 → pushglobalfuncname 解析 "os.<name>"；NULL 臂回退同限定名；getfield 字段错误裸 luaL_error（无装饰）；与官方字节一致 |
| 原生 C 动态扩展 | ❌ 边界 | KI-001/ADR-0010（既有登记） | 与 os 无交互面；loadlib 边界见 package.md |

## 登记偏差

| 编号 | 偏差 | 说明 |
|---|---|---|
| KI-036 | os.setlocale 无 locale 层 | golua54 无 locale 层（同 KI-011 族根因）——os.setlocale 校验 category 但无法兑现非 C locale：nil/"C" → "C"，其他 → nil（官方 setlocale 失败臂）。locale 相关渲染（strftime 月/weekday 名 %B/%b/%a/%A/%c/%x/%X、小数点）恒 C locale。官方实际 setlocale(3) 改进程 locale 并影响后续渲染；两侧在 C locale 宿主字节一致（o15 + 差分钉）。 |
| KI-037 | os.time isdst DST-zone 分歧 | 官方经 glibc mktime 消费 tm_isdst（>0 强制 DST 偏移，<0 从 zone 解析）；golua54 的 time.Date 仅从 location 解析 DST，**丢弃 isdst 提示**。无 DST 宿主（Asia/Shanghai）两侧一致；DST zone 真值 isdst 分歧一个 DST 偏移（官方 2023-01-01 isdst=true → 1672498800 强制历史 CDT+9；golua54 → 1672502400 自然 +8）。o7 电池钉 isdst=false 臂（两侧一致）；TestOSTimeIsdstIgnored 钉 golua54 自然值（isdst 真/假/缺失全等——host-independent）。 |
| KI-038 | os.tmpname 后缀形态 | 官方 POSIX mkstemp "/tmp/lua_XXXXXX"（**硬编码 /tmp**，6 随机字符）+ close（文件留）；golua54 os.CreateTemp("","lua_") → os.TempDir()（**尊重 TMPDIR**，默认 /tmp）+ "lua_" + 更长随机后缀。前缀 + 位置 + 存在性钉（o9/o13）；确切后缀长度 + TMPDIR 兑现不钉（形态类匹配）。 |
| KI-039 | os.execute 平台形态 | 官方 system(3)（POSIX shell = /bin/sh）；golua54 exec.Command("sh","-c",cmd) + 继承 stdio（POSIX 镜像 system(3)）。无 sh 宿主经 fileresult 明确失败（不伪造成功）。**Windows 分歧**：官方 Windows system() 用 cmd.exe /c，golua54 恒 "sh -c"（Windows 目标上模式面窄于官方——同 KI-035 popen 族；测试宿主 Linux/WSL2，Windows 交叉编译核实无 build tag）。 |
| KI-011（族内一致） | locale 渲染 | os 库 locale 相关渲染（strftime 名/小数点）恒 C locale——官方 CLI 同 C locale 时两侧字节一致（o2-o5/o17 + 差分钉）；KI-036 为其 os.setlocale 观测点。 |
| KI-028（部分闭合） | 参数错误名 | A1 seam 与官方 getfuncname 模型字节一致（o13 + 差分钉）；调用点名通道已由 seam 复现——VM-010 处置（2026-12-20）：(1)(2)(4) 闭合（n01-n10 电池），残余 (3)(6) 登记 KNOWN_ISSUES——os 电池仅探 C 边界/全局拓扑形态，无局部名分歧。 |

## 刻意跳过的钉（登记原因，非掩盖）

1. **o7 isdst="x" 不入电池/差分**：研究捕获末行用 isdst="x"（真值）。
   真值 isdst 在 DST zone 分歧（KI-037——glibc mktime 强制 DST 偏移，
   golua54 time.Date 从 location 解析）。电池末行重塑为 isdst=false
   （标准时间——无 DST 宿主两侧一致，1672502400）；golua54 自然真值由
   TestOSTimeIsdstIgnored 钉（isdst 真/假/缺失全等——host-independent，
   不依赖 zone）。研究原件留 /tmp/std008p。
2. **o13 tmpname 行重塑**：研究捕获末行 print(pcall(os.tmpname)) 逐字
   打印——官方 mkstemp 后缀随机，golden 无法字节稳定。电池重塑为确定
   形态（ok, type, "lua" 包含）；o9 钉完整前缀 + 删除。研究原件留
   /tmp/std008p。
3. **os.exit 退出码通道不入 in-process 电池**：成功 os.exit 终止进程
   （os.Exit），无法 in-process 运行。退出码通道由差分 TestOSExitDifferential
   + 单元 TestOSExitCodes（子进程再执行——os.exit 真 fires，父进程读子
   退出码）钉；in-process 安全错误通道（失败形 raise 先于 exit）由
   o18 + TestOSExitErrorChannel 钉。
4. **os.date()/os.time() 无参当前时间不入 golden**：依赖 time(NULL)
   （非确定）。电池以 type() 钉类型（o7）+ 固定时间戳钉值（o2-o5/
   o17）；当前时间臂由 e2e 类型检查覆盖。

## 验证证据（2026-12-17 实测）

- **电池**：o1-o9 + o12-o18 共 16 探针 golden 首跑字节一致（官方
  5.4.9 先捕获；o7/o13 重塑 + o18 新增——见上裁定）；探针 cwd = 临时
  空目录（自建文件 + /tmp tmpname）。
- **e2e**：tests/integration/std008_os_test.go（16 golden + md5 双守卫）+
  internal/stdlib/os 单元电池（smoke_test.go 11 例 + behaviors_test.go
  11 例——surface/date·time·difftime/getenv/execute/remove·rename/
  tmpname/clock/setlocale 形态 + 错误通道 + strftime 说明符引擎 +
  可表示性边界 + isdst 偏差 + os.exit 退出码子进程钉）。
- **差分**：tests/differential/os_lib_diff_test.go——TestOSLibraryDifferential
  16 探针两侧字节一致 + exit 0（每侧独立夹具目录）；TestOSExitDifferential
  6 退出码形（0/0/1/3/3/255）子进程再执行两侧一致。
- **覆盖**（TD-004 纪律：`-count=1` + coverpkg union）：
  oslib **89.1%**（union 口径，336/377；self-mode 86.7%）、全局
  **93.4%** ≥85%（§7 达标）。
- **race**：go test -race ./... 清洁（0 DATA RACE，含 os 子进程再执行）。
- **交叉编译**：os.clock 平台通道（PRJ-020 归纳至 internal/platform/
  cpu_*.go——cpu_windows.go GetProcessTimes 原始 100ns 计数和，非
  Filetime.Nanoseconds 纪元偏移；cpu_other.go 矩阵外臂返 0 闭合原两臂
  分裂 GOOS=js 缺口）+ 全包 GOOS=windows/darwin go build 核实（cpu_*.go
  build tag 隔离；sys.go os.execute 无 build tag——sh -c 恒形，Windows
  分歧登记 KI-039）。
- **提交链**：4827d62（A os 核心 + 单元电池 + harness 接线）+
  5295979（B golden 电池）+ 5ba0d03（C live 差分）+ 文档批（本文件
  所属提交）。