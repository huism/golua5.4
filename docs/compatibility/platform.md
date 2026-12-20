# 平台差异兼容记录（Lua 5.4.9 基准）

本文件登记 golua54 与官方 5.4.9 C 数据模型相关的平台依赖事实
（ADR-0009 文档化责任落地，2026-12-16，提交 D 0a48095）。
实现载体：`internal/platform/`（//go:build 标签隔离，公共路径无分支）；
实现证据：TASKS «Phase 8» STD-002 提交 D 行。

## 四项平台事实（string.pack 消费方）

| 常量 | C 来源 | string.pack 语义 |
|---|---|---|
| `SizeLong` | `sizeof(long)` | `'l'`/`'L'` 选项宽度（getoption `df = sizeof(long)`） |
| `SizeSizeT` | `sizeof(size_t)` | `'T'` 选项宽度与 `'s'` 无数字默认宽度（getsize default） |
| `MaxAlignDefault` | `offsetof(struct cD, u)`（LUAI_MAXALIGN，luaconf.h:782） | 裸 `'!'` 的默认值与上界——`getnumlimit(h, fmt, maxalign)`（lstrlib.c:1521-1522）；`initheader` 的 maxalign=1 不变 |
| `NativeLittleEndian` | `nativeendian.little` union 探针（lstrlib.c:1408-1411） | `'='` 选项与 initheader 端序默认 |

注：`'x'`（Kpadding）不读数字；`'X'`（Kpaddalign）消耗下一个选项
整体（含数字）作对齐来源，align 钳制到当前 maxalign
（lstrlib.c:1551-1552）——这些是格式引擎语义而非平台事实，但裸
`'!'` 的上界依赖 MaxAlignDefault。

## 数据模型矩阵（ADR-0009 已验证目标）

| GOOS/GOARCH | SizeLong | SizeSizeT | MaxAlignDefault | NativeLittleEndian |
|---|---|---|---|---|
| linux/amd64、linux/arm64 | 8 | 8 | 8 | true |
| darwin/amd64、darwin/arm64 | 8 | 8 | 8 | true |
| windows/amd64、windows/arm64 | **4**（LLP64） | 8 | 8 | true |

- 矩阵全 64 位：linux/darwin 为 LP64（`long`=8）；**Windows 为
  LLP64（`long`=4）**——官方 C 构建行为相同（MSVC 下 sizeof(long)=4），
  `'l'`/`'L'` 在 Windows 上宽 4 字节是忠实镜像而非偏差。
- LUAI_MAXALIGN union 成员（lua_Number/double/void*/lua_Integer/long）
  对齐均 ≤8 → `offsetof(struct cD, u)` = 8 于全部矩阵目标。
- 构建标签文件：`size_matrix64.go`（(linux||darwin)&&(amd64||arm64)）、
  `size_windows.go`（windows）、`size_other.go`（!windows && !矩阵）、
  `endian.go`（非大端四者）、`endian_big.go`（s390x/ppc64/mips/mips64）。

## 矩阵外目标（文档化 best-effort）

- 64 位 LE 外部目标（riscv64、loong64、mips64le、ppc64le、js/wasm、
  aix/ppc64 等）：落入 `size_other.go`/`endian.go`——LP64 风格假设
  （8/8/8、LE），注释承载假设本身。
- **32 位 GOARCH 分歧**（386、arm、mips、mipsle…）：
  `sizeof(long)=sizeof(size_t)=4`，且 `offsetof(struct cD, u)` 为
  ABI 特定（i386=4、arm EABI=8）；不属矩阵，若矩阵扩展须逐目标
  重导出常量（size_other.go 注释登记）。
- **windows/386** 不在矩阵：其 `sizeof(size_t)=4` 而非 8；
  size_windows.go 注释承载分歧注记。
- 大端四者（s390x、ppc64、mips、mips64）：`NativeLittleEndian=false`
  → `'='` 与 initheader 默认在任何可编译 Go 目标上跟随官方行为。
- **构建缺口登记（PRJ-020 实测）**：plan9——internal/stdlib/{os,io} 依赖
  syscall.Errno / syscall.WaitStatus（plan9 未定义：lauxlib.go / sys.go /
  handle.go）；clock 通道已经 cpu_other.go 臂闭合，余缺口为既有项（非本轮
  范围，支持矩阵之外——不声称构建成功）。GOOS=js/wasm 经 cpu_other 臂
  闭合后实测 rc=0（原两臂分裂 "undefined: cpuSeconds" 诊断项闭合）。
- **平台通道族臂命名统一（PRJ-023，2026-12-20）**：原 `!darwin`
  （nan/date 族）与 `unix`（cpu/tty/blksize 族）臂拆分为
  windows/linux/darwin/other 四规范臂（命名统一为矩阵词汇 windows/
  linux/darwin）；矩阵内 6 目标行为逐项不变（常量/机制逐字迁移，
  windows/other 臂承载拆分前同值 + 未核实注记）。**矩阵外 bsd 目标
  降级登记**：CPUSeconds Getrusage→0（cpu_other 臂）、IsTTY
  ModeCharDevice 探针→官方宽松 true（tty_other 臂）、FileBlksize
  st_blksize→BUFSIZ fallback（blksize_other 臂）；nan/date 常量与
  windows 臂值与拆分前一致（无降级）。

## 平台通道族（stdlib 消费通道，PRJ-020 登记）

数据模型事实之外，internal/platform 承载三族 stdlib 消费通道（ADR-0009：
平台特有行为集中于此、公共路径无分支；PRJ-020 自 stdlib 子包归纳）：

- **CPUSeconds**（os.clock 消费通道；loslib.c:188-191）：
  cpu_linux.go/cpu_darwin.go（`linux`/`darwin` 标签——syscall.Getrusage
  user+system 秒和，clock() 忠实等价；Timeval 宽度差经 float64 统一
  加宽）/ cpu_windows.go（windows 标签——GetProcessTimes kernel+user
  原始 100ns 计数和 /1e7，时长口径非 1601 纪元偏移，自身无 unsafe）/
  cpu_other.go（`!linux && !darwin && !windows`——矩阵外 best-effort
  臂返 0）。原 stdlib/os 两臂分裂对非 unix 非 windows 目标无臂
  （GOOS=js 构建败 "undefined: cpuSeconds"——既有诊断登记项，PROGRESS
  review 波次记录）；cpu_other 臂闭合（js/wasm 构建实测 rc=0）。
  PRJ-023 命名统一：原 `unix` 臂拆分为 linux/darwin 规范臂，bsd 目标
  降级至 cpu_other（«矩阵外目标» 登记）。平台差异（通道可用性）为
  宿主能力问题非语义偏差；单元测试 cpu_test.go 钉形态（`!(got >= 0)`
  拒绝 NaN）。
- **ExpandExecDir + ErrModuleFileName**（loadlib.c setprogdir `!` 展开
  镜像）：execdir_windows.go（os.Executable→末 `\` 截断→ReplaceAll "!"；
  失败臂 ErrModuleFileName "unable to get ModuleFileName"——官方
  GetModuleFileNameA 失败消息镜像）/ execdir_other.go（no-op 存根——
  官方非 Windows setprogdir 镜像）。单元测试钉两臂（windows "A"+exeDir+
  "B" / other 字面 "A!B"）。
- **LuaDirSep / LuaPathDefault / LuaCpathDefault**（luaconf.h v5.4.9
  平台常量）：lua_paths_windows.go（_WIN32 臂——`\` + `!\` 根 .dll
  模板）/ lua_paths_other.go（POSIX 臂）。package.go 别名至官方常量
  localities（dirSep/pathDefault/cpathDefault——无分支公共路径）。
  KI-054 族——登记与实证口径见 «已知平台边界»；Windows 臂 2026-12-21
  经 MSVC 参考实证核实（转录丢 7 处反斜杠已修复——PRJ-024）。
- **shell 派生通道**（System / ShellAvail / Popen / PopenModeValid /
  Proc；cc0e8ce + aee5738）：shell_windows.go——"cmd /c" 逐字命令行
  （syscall.StartProcess 的 SysProcAttr.CmdLine）+ 显式环境块继承
  （os.Environ——StartProcess 的 unset Env → 空块）+ COMSPEC NULL 臂
  + exit-code 直通；shell_other.go——"sh -c" exec 接线 +
  l_inspectstat wait 映射。KI-035/039 闭合面；popen 文本模式转换
  待落地 = KI-057。
- **CRT 文本模式转换通道**（TextReader / TextWriter；827d073）：
  textio_windows.go——CRT 文本模式口径（读侧 CRLF→LF 折叠、写侧
  LF→CRLF 渲染；mode 'b' 选二进制臂），io 文件句柄与 CLI stdio /
  loader stdin 消费；textio_other.go 恒等臂。
- **os.tmpname 宿主形态**（TempName；64060aa）：tmpname_windows.go
  （CRT tmpnam 形 "<TEMP>\s<3 随机>.<counter>"，文件不创建）/
  tmpname_other.go（POSIX mkstemp 形——CreateTemp("lua_")，文件留）。
  KI-038/KI-058。
- **CRT open/rename 目标判定**（EmptyNameErrno / DirTargetErrno /
  ReadOnlyRemoveErrno / RenameExistsErrno）：opentarget_windows.go /
  opentarget_other.go——官方 CRT open/erase/rename 目标判定 errno
  （消费者预检模式）；POSIX 臂惰性（0）。KI-053/KI-058。
- **NaN 词/域口径**（PrintfNaN / NaNPrintfHasSign / DomainNaN /
  FmodDomainNaN / FrexpNonFiniteExponent）：nan_* 四臂 +
  nan_domain_windows/other——宿主 NaN 词形与域值口径（3e2710d）。
  KI-058/KI-059；«宿主行为事实» NaN 条。
- **os.date 宿主机口径**（StrftimeOpts1 / StrftimeOpts2 /
  DateWindowOK / DateGmtimeZoneName / DateGmtimeOffsetIsZero）：
  date_caliber_windows/other + date_<host>.go 四臂——选项集、
  可表示性窗口与 gmtime 臂口径（64060aa；KI-058）。

## golden e2e 平台绑定（t03h.out）

`tests/integration/std002_string_test.go` TestStringPackProgram 的
golden（t03.lua 231 行 md5 cd0618b98af975521d0d4ceb8272bbf8 →
t03h.out md5 132de330689e5ccae2b5e4ad00655710，6763 字节）在
**x86-64 LE LP64（linux/amd64）**捕获，烘焙了平台事实：

1. `'l'`/`'L'`/`'T'` 宽度与裸 `'!'` 上界（8）。
2. LE 字节序（裸与 `<` 形；golden 第 30 行 `-1025` 读数为 LE 原生
   特定 → 单元测试以显式 `"<"` 标记钉死）。
3. `0/0` NaN payload 位（golden 130-131：f "0000c0ff" = 0xFFC00000、
   n "000000000000f8ff" = 0xFFF8000000000000——x86 符号置位默认 NaN，
   来自变量除法 z/z）。

守卫策略：不满足宿主 `t.Skipf` 带原因（平台事实差异，skip 永不
fail、永不静默过；ADR-0009）；单元测试（pack_test.go）以
`nativeHex(leHex, beHex)`（`platform.NativeLittleEndian` 驱动）与
amd64 守卫处理 NaN 位断言，NaN-ness roundtrip 全宿主运行。

## 测试与 CI 策略（CI-001 复核记录，2026-12-19）

- **原生运行**（ci.yml test job：ubuntu/macos/windows × go
  1.25.x/stable）：全电池（unit/integration/differential/
  regression/examples 五族独立运行）。
- **交叉编译**（ci.yml cross-compile job：linux/darwin/windows ×
  amd64/arm64，CGO_ENABLED=0）：验证构建标签隔离可编译、公共
  路径无分支。**仅构建验证**——不声称交叉编译二进制在构建之外
  被「测试」（诚实注记随 job 注释入库）。矩阵外外部目标
  （s390x/ppc64/mips/mips64/riscv64/386/arm/wasm/aix 等）为
  best-effort（见上文「矩阵外目标」），扩展时逐目标重导出并
  登记本表。
- **race job**（ubuntu，tooling 允许 cgo）：`go test -race`。
- **coverage job**（ubuntu）：coverprofile + 函数摘要。
- **reference-tests job**（ubuntu）：CI 内构建官方参考
  （scripts/setup-reference.sh --ci）后跑 conformance +
  differential 脚本（参考缺失时脚本诚实 SKIP）。
- **fuzz 定时 job**（.github/workflows/fuzz.yml，CI-001 落地）：
  每周固定时长逐靶扫描（FuzzLexer/FuzzParser/FuzzChunkLoad/
  FuzzTable/FuzzBudget 各 120s），crasher 失败 job；种子语料
  随主 test job 常规运行。
- golden 字节对比仅在捕获宿主（x86-64 LE LP64）运行；其余宿主
  守卫 t.Skipf 带原因（skip 永不静默过）。
- `internal/platform` 自有单元测试（strerror_test.go errno 表一致性[既有] +
  PRJ-020 新增 cpu_test.go CPUSeconds 形态 / execdir_windows_test.go +
  execdir_other_test.go `!` 展开两臂形），不再「纯常量包」；四项数据模型
  事实仍经 string 包测试驱动，string 包总覆盖 92.4% ≥85%（§7 stdlib 门）。

### 已知平台边界（登记指向）

- TTY 探针通道（KI-044(3)）：纯 Go ModeCharDevice 探针
  （internal/platform.IsTTY；Windows 臂经 os stat mode bit——
  GetFileType FILE_TYPE_CHAR 映射 ModeCharDevice，非 GetConsoleMode
  系统调用）而非 isatty(0)/_isatty——管道 stdin 差分场景两侧字节一致，
  偏差面为探针通道本身。
- Windows LLP64（`long`=4）：官方 C 构建同行为（MSVC sizeof
  (long)=4），忠实镜像而非偏差（数据模型矩阵上文）。
- 32 位 GOARCH / 大端目标：矩阵外 best-effort，分歧注记承载于
  size_other.go / endian_big.go 注释（上文「矩阵外目标」）。
- popen 文本模式转换（KI-057）：Windows _popen 管道端未接 textio
  转换（现接原始管道——登记缺口，落地方向 = textio 接 Popen 管道端）。
- MSVC CRT 行为伪象族（KI-060）：i07_seek 文本模式位置追踪损坏 /
  zz6 管道 seek 答 success / tonumber hex 溢出 strtod 失 spec——
  差分电池 Windows 臂跳过或双侧语料排除，登记不镜像。
- Windows 官方套件宿主依赖族（KI-061）：官方 MSVC 构建同形失败
  （attrib.lua:154 ll_require loader-data dirsep vs 套件 POSIX 字面量 /
  main.lua:67 cmd 引号无扩展名路径 / main.lua:41 echo 管道语义——
  双侧探针 2026-12-21）——conformance KNOWN 登记（files.lua/KI-055
  先例）；C helper 单元需 gcc/make = CI-ubuntu 独有（原生 INFRA
  登记宿主限制，MSVC 移植 = CI-004 TODO）。
- Windows 参考实证通道：scripts/build-reference-msvc.ps1（MSVC
  工具链构建官方固定版本源码——参考层级 #1）取代 KI-053/KI-054
  的「无官方 Windows 二进制」前提；upstream.md «Windows 参考构建»。
- CLI 宿主形态族（KI-044/KI-045 登记，DOC-001 审计归属）：cmd/lua 与
  cmd/luac 各五项宿主形态偏差——横幅身份行（PUC-Rio 版权非我方所印，
  CLAUDE.md §5/§8）、luaL_checkversion 跳过（单版本 5.4.9 实现即该
  检查唯一职责）、TTY 探针通道、luac listinput/选项宿主形等；
  cmd/*/main.go 头注同源，差分/金板电池对横幅行归一 BANNER。
  **CLI 无独立兼容矩阵**——审计结论：宿主形态偏差归登记指向（本节）
  + main.go 头注 + 电池归一承载，无特性级矩阵面（评估记录见
  compatibility/README.md «DOC-001 审计记录»）。
- KI-016（C 栈基线偏移，仅 CLI 极端边界可观测；同族 KI-006 →
  embedding.md）：官方 CLI nCcalls 基线记账未逐项核实（探针 p41b
  计数递归 n=197 触发 "C stack overflow"，静态分析预测 198–200）；
  golua54 runtime 从 0 起计、恰第 200 次 Call 触发（单元阈值
  199/200/201/219/220 固定，lstate.c:170 checkCstack 逐例核实）。
  缓解：差分 CDEPTH 采用远离边界阈值（150 成功/300 溢出），不依赖
  精确触发点。
- Windows 错误口径族（KI-053，登记 2026-12-20）：Go 面呈 raw win32/
  Go 组合 errno（EBADF=536870921 等组合值；仅 ENOENT=2 恰与 win32
  重合），官方 MSVC CRT 口径无本地可核实捕获（UNVERIFIED）——口径钉
  （golden errno 断言）Windows 跳过，机制断言改宿主常量或平台条件；
  sh 依赖族（KI-035/039：io.popen/os.execute）与 SIGINT 投递
  （KI-044(5) 族：Signal(Interrupt) 未实现）同列。测试矩阵保留
  （降低验收禁止），适配证据见 KNOWN_ISSUES KI-053。
- package 库路径常量族（KI-054，登记/修复 2026-12-20）：官方
  luaconf.h v5.4.9 按 _WIN32 分支 LUA_DIRSEP/LUA_PATH_DEFAULT/
  LUA_CPATH_DEFAULT（Windows 臂 `\` + `!\` 根 .dll 模板），loadlib.c
  setprogdir 在库打开时（setpath 尾部）以可执行文件目录替换 `!`
  （仅 Windows；非 Windows no-op 存根）。golua54 构建标签隔离镜像两臂
  （internal/platform/lua_paths_windows.go / lua_paths_other.go +
  execdir_windows.go / execdir_other.go，ADR-0009 纪律；PRJ-020 自
  stdlib 子包归纳）；POSIX 臂实证核实（官方 5.4.9
  Linux 参考构建——p01 golden + live 差分），Windows 臂无官方二进制
  实证捕获（lua.org 下载页仅指向第三方构建）——期望值全部源派生
  （参考层级 #2 官方源码），实证项 UNVERIFIED；golden 电池 POSIX 捕获
  Windows 按 windowsHostPathSkip 跳过（p01/p04/p06/p17/p26/p33/p23），
  std006_platform_test.go 四源派生钉承接（默认模板展开 / env `!` 展开 /
  searchpath 默认 dirsep / searcher_L 替换形态）。残余（MAX_PATH 伪象 /
  ANSI 码页 / 防御错误臂）登记 KNOWN_ISSUES KI-054；矩阵归宿
  compatibility/package.md «登记偏差»。

## 宿主行为事实（2026-12-20 macOS 兼容审查）

本地全量运行审查（用户指示「在本地运行所有测试/脚本等，观测是否成功。
检查mac平台的兼容性」→「全部修复，平台兼容相关代码都归纳到
internal/platform里」）发现的宿主行为事实，全部经 build-tagged 文件
集中 internal/platform（ADR-0009；公共路径零平台分支）：

- **strerror 渲染表**（`platform.StrError`）：io/os 文件操作错误消息 =
  宿主 C-locale strerror(3) 渲染（官方 lauxlib.c errfile → strerror）。
  每 GOOS 一张表（strerror_linux.go：linux 核实，strerror_other.go
  矩阵外目标继承为 best-effort；strerror_darwin.go：darwin 编号与
  字符串均异——EDEADLK 11/
  EAGAIN 35/ELOOP 62/ENAMETOOLONG 63/ENOTEMPTY 66/ENOLCK 77/ENOSYS 78，
  ENXIO/EBUSY/EXDEV/ENODEV/ERANGE 字符串异）；表外编号回退形亦异
  （`UnknownErrnoFormat`：glibc "Unknown error %d" vs macOS
  "Unknown error: %d" **带冒号**，C 探针 2026-12-18/20）。
- **NaN printf 约定**（`platform.NaNPrintfHasSign`）：宿主 C printf 对
  符号位 NaN 是否渲染前导 "-"——glibc "-nan"（核实）/ macOS "nan"。
  数值渲染族（value.NumberToString、io.write %.14g、string.format 非
  穷尽词）须镜像宿主约定，否则 NaN 输出全族分歧。windows 臂
  **MSVC 已核实（2026-12-21 探针电池 ps10 族）**——PrintfNaN 词通道
  （硬件不定值与软件域错误渲染 "-nan(ind)"，fmod/log10/asin/acos 域
  渲染无符号 "nan"，%G/%A 整词含后缀大写）；other 臂继承 glibc 约定
  （best-effort，宿主 printf 未核实；PRJ-023 命名统一：原 `!darwin`
  臂拆分为 linux/darwin/windows/other 四规范臂）。域值口径通道化
  （KI-058/KI-059）：nan_domain_windows/other（DomainNaN /
  FmodDomainNaN / FrexpNonFiniteExponent）镜像各宿主域分歧；
  tests/harness/host_nan.go 金板比较折叠 Windows 词形为无符号
  （符号严格性由 MSVC 活差分承载）。
- **gmtime 区形态**（`platform.DateGmtimeZoneName` /
  `DateGmtimeOffsetIsZero`）：官方 os.date 的 gmtime 臂（loslib.c）
  区名/偏移随宿主 libc——glibc 答 "GMT"/"+0000"；macOS 区名 "UTC"，
  且 strftime 在 tm_gmtoff==0 时回退 C `timezone` 全局 = **该区标准时
  偏移**（C 探针：TZ=Australia/Sydney "!%z"→"+1000" 而非 DST 活跃
  +1100）。golua54 darwin 臂（date_darwin.go）镜像该 quirk（os/date.go
  消费），差分对官方 macosx 构建字节精确；**windows 臂 MSVC 已核实
  同机制（2026-12-21 EST5EDT 夏时探针：!%z="-0500" 标准 vs 本地
  %z="-0400" DST 感知）**——DateGmtimeOffsetIsZero=false 复用
  标准偏移渲染路径；other 臂继承 glibc 约定（best-effort，宿主
  strftime 未核实；PRJ-023 臂拆分，矩阵内行为不变）；std008 golden（linux 捕获 "GMT +0000"）经
  gmtimeGoldensForHost 宿主变换（tests/integration/std008_os_test.go，
  官方 mac 构建 TZ=Asia/Shanghai 实测字节一致核验 2026-12-20）。
- **Windows os.date/shell 口径族**（KI-058，2026-12-21 MSVC 参考实证
  ——scripts/build-reference-msvc.ps1，参考层级 #1）：
  ① strftime 选项集 = C89 时代 LUA_STRFTIMEOPTIONS（loslib.c:33-34）
  ——platform.StrftimeOpts1/2 通道（date_caliber_windows/other；C99
  集在 other 臂）；'#' 双字符族 UCRT 渲染异于基形（数值无零填充；
  #c/#x 全名长形）→ renderHashSpec 镜像探针捕获。② 可表示性窗口
  DateWindowOK：UTC [-43200, 32536850399] / 本地 [0, 32536799999]
  （逐秒二分、TZ 无关；localtime 拒绝一切负 epoch 秒）。③ !%Z =
  系统时区本地化显示名（"中国标准时间"；纯 Go 不可镜像——保持
  "GMT" 口径登记，差分不达该行：o2 先死于 %e）。④ os.tmpname =
  CRT tmpnam 形 "<TEMP>\s<3 随机 [0-9a-z]>.<counter>"（文件永不
  创建）——platform.TempName。⑤ os.rename 目标存在 = EEXIST 17
  （源缺失优先 ENOENT；同文件 no-op 成功）——platform.
  RenameExistsErrno + 预检。⑥ TZ：官方尊重 TZ（"UTC" 特例 + POSIX
  "std offset" 形；IANA 名回退系统时区），Go 的 time.Local 在
  Windows 直读系统 TZI 忽略 TZ——登记分歧。⑦ shell 子进程环境
  继承（CRT system()/_popen 口径）：Go syscall.StartProcess 的
  unset ProcAttr.Env → 子进程空环境块——shellAttr 显式
  os.Environ()（aee5738）。frexp 非有限指数口径（KI-059）：
  glibc 0 / MSVC -1——platform.FrexpNonFiniteExponent。
- **VM Go 栈上限**（`platform.VMGoStackCeiling`，KI-056）：递归 VM 每
  Lua 层消耗 Go 栈，darwin/arm64 实测每层 ∈ (1.0, 1.25] KB（bail
  二分探针）→ 无参帧 1 slot/层、MaxStack 1M 守卫 ~1M 层触顶时最坏
  ~1.25GB **超 Go runtime 默认 1GB 上限** → 不可捕获进程 fatal 先于
  Lua 守卫（违 ADR-0008）。amd64‖arm64 抬上限至 3GB（2.4× 裕度，
  SetMaxStack go1.27.4 实测生效），lua.NewState 经 raiseVMGoStackOnce
  应用（宿主已更高则回护）；其余平台 0 = 维持默认（32 位无法映射，
  矩阵外）。回归钉 lua/stack_test.go + tests/regression（!race e2e）。
- **stdin/宿主通道 seek fd 语义**（KI-055）：官方 io.stdin/stdout/
  stderr 为进程 fd 上 FILE*，seek = fd lseek 语义——管道恒 ESPIPE，
  但 macOS BSD lseek 对 /dev/null 与普通文件**接受**（官方探针
  seek("set",1000) 两侧均 1000）→ 可寻址性随调用上下文漂移
  （files.lua:83-84 宿主绑定）。golua54 seekHostChannel type-assert
  *os.File 经其 Seek 镜像 fd 语义；非文件通道（嵌入方缓冲/harness
  替换）保持 ESPIPE 近似。
- **脚本宿主事实**（scripts/，非库代码）：① timeout/gtimeout macOS
  常缺 → perl alarm 包装（rc 142→124 归一；test-conformance.sh
  run_timed）；② /bin/bash 3.2 无关联数组 → 索引数组（KNOWN 表）；
  ③ /bin/date %N 支持随宿主漂移 → now_ns() 探针（`date +%s%N` 含字面
  "N" 则 perl Time::HiRes 回退）；④ sha256sum 或 shasum -a 256 任选
  （实测同输入同摘要；ci-local.sh/setup-reference.sh SHA_BIN 探测）；
  ⑤ 官方参考构建 make 目标 Linux→linux / Darwin→macosx（uname 判定，
  其余显式报错；setup-reference.sh）。

## 变更纪律

- 扩展矩阵（新增 GOOS/GOARCH）必须逐目标重导出 `size_other.go`/
  `endian_big.go` 常量并更新本表。
- 新平台事实必须经本文件登记 + ADR-0009 交叉引用，禁止公共路径
  隐式假设。