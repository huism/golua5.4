# io 库兼容矩阵（Lua 5.4.9 基准）

STD-007 专矩阵（language.md 标准库行指向本文件）。状态图例：
✅ 已实现且有测试证据 | ❌ 明确不支持（边界）| 🚧 开发中。
证据列记录测试/差分/commit 依据；无证据不得标 ✅。

探针电池位置：`testdata/scripts/io_lib/`（i01-i13 + zz6/zz9，
goldens 官方 5.4.9 **先捕获**，md5 防漂移守卫内嵌于 Go 测试
（integration/differential 双份 md5 map）；夹具 data.txt/nums.txt/
nums2.txt/one.txt/two.txt + adir/（EISDIR 探针）；探针以 cwd = 临时
夹具副本运行——wo*.txt 副作用文件不入仓库树）。

通道架构（A2 设计）：官方 FILE* 为进程级 C stdio；golua54 通道为
宿主所有——标准句柄包装所属 State 的 stdin/stdout/stderr 槽
（访问时经 Stream.host 闭包解析；协程创建臂继承创建者通道），
常规/tmpfile 句柄包装 *os.File，popen 句柄包装 "sh -c cmd" 子进程
管道单端（io_pclose 先关父端再 wait——阻塞子进程经 SIGPIPE/EOF
终止而非死锁等待）。官方 FILE 缓冲——**文件句柄忠实镜像 glibc 模型**
（CONF-001，2026-12-20）：mode 路由（full 默认/line/no）、宽度 =
常规文件 st_blksize（platform.FileBlksize，无 unsafe 口径 ADR-0009；
非常规文件 BUFSIZ=8192）、flush 点 = 换行（line）/缓冲满（glibc fill
循环）/seek/显式 flush/close/切 "no"、ro 句柄（裸 "r"/popen 读端）写
立即 EBADF（glibc 方向规则）、setvbuf size record-only = 忠实（glibc
buf==NULL 时忽略 size——官方恒用该形，liolib.c:731）；glibc 探针 +
官方 golden 文件先验证，buffer_test.go 电池钉模型（KI-034 残余 =
分配失败不模拟/popen 全局 fflush(NULL)/宿主通道写直通）。

## 表面矩阵

| 表面 | 状态 | 证据 | 备注 |
|---|---|---|---|
| io 表 11 名（close/flush/input/lines/open/output/popen/read/tmpfile/type/write，官方 iolib[] 注册序） | ✅ | i01_surface golden + e2e + live 差分字节一致；TestNewLib 注册序钉 | 注册序 = 官方（library.go iolibReg） |
| io.open（mode 文法 [rwa]+'?'[b]*） | ✅ | i02_open golden + e2e + 差分；l_checkmode 镜像（liolib.c:40-44） | 失败 fileresult 三结果形（nil, "fname: msg", errno）；非法 mode → argcheck RAISE（i02 钉 5 形）；'b' 惰性（Linux fopen no-op） |
| io.close / io.flush / io.type | ✅ | i01/i08/i09 golden + e2e + TestIOFlush | io.close/io.flush 经默认输出句柄；io.type → "file"/"closed file"/nil（pushfail 臂） |
| io.input / io.output（名/句柄/无参） | ✅ | i08_defaults golden + e2e + TestIOInputOutputRebind | g_iofile getfield+replace（liolib.c:227-241）；名 → opencheck RAISE 形（"cannot open file '%s' (%s)"）；数字强制（lua_tostring 臂） |
| io.lines（默认输入/文件名 + to-be-closed 4 结果协议） | ✅ | i05_lines golden + e2e + 差分；zz9 (g) 4 结果形钉 | 文件名臂 opencheck + toclose=true → (iterator, nil, nil, file) 4 结果（TFORPREP 注册 to-be-closed）；MAXARGLINE 250 → 第 252 参 "too many arguments"（zz9 (h) 钉） |
| io.read / io.write（默认输入输出） | ✅ | i03_read golden + e2e + TestIOWriteMethodAndDefault | g_read/g_write 经默认句柄；io.write 渲染数字经 NumberToString |
| io.tmpfile | ✅ | i09_misc golden + e2e + TestIOTmpfile | 失败 fileresult 无文件名臂（官方 fileresult(L,0,NULL)） |
| io.popen（"sh -c" spawn + execresult close） | ✅ | TestIOPopen/TestIOPopenEdges（zz8 九边捕获先钉）+ A3 交叉编译核实 + STD-010 CLI 级 fd 放置差分（TestPopenCLIDifferential 五形态进程级 golden） | l_checkmodep 恰 "r"/"w"（POSIX 臂）；close → (true/nil, "exit"/"signal", stat) 三结果（luaL_execresult 镜像）；signal 15/EBADF×2/ESPIPE/w-mode 文件侧通道全钉；fd 0/1/2 继承 = 官方口径（r-mode 子进程 stdin 继承父 fd 0——STD-010 修复钉）；KI-035 登记 |
| File Handle 方法 7（close/flush/lines/read/seek/setvbuf/write，官方 meth[] 序）+ __index/__gc/__close/__tostring/__name | ✅ | i01/i07 golden + e2e + TestIOMetatable（排序键）+ f_tostring 电池 | __name = "FILE*"（typeError 通道消费）；__gc/__close = f_gc（tofile 校验 + closeKind 分派）；__tostring = f_tostring（"file (0x…)"/"file (closed)"——指针渲染 harness 经 __tostring 分派消费，B） |
| f:read 格式族（a/n/l/数字 size） | ✅ | i03_read golden + e2e + TestIOReadFormats | LUA_TNUMBER 门：数字串走 FORMAT 路径非 size（"3" → invalid format；zz9 钉）；真数字走 checkinteger（2.5 → "number has no integer representation"）；read(0) 探测臂（test_eof） |
| readNum 数字文法（十进制/hex/指数/p-P） | ✅ | i04_num golden + e2e + 差分 + stream_test.go 单元 | hex p/P 指数修正（0x1F/1e3/0x1p4 形）；小数点 '.' only（KI-011 增补）；数字强制经 NumberToString |
| f:seek（cur/set/end + 可选偏移） | ✅ | i07_seek golden + e2e + 差分 | ESPIPE 经 os.File.Seek/宿主通道 file==nil 臂（zz6 双侧管道确定）；optinteger 0 偏移；非法 option RAISE |
| f:setvbuf（mode + size） | ✅（mode 生效） | i09_misc golden + e2e + TestIOSetvbuf + CONF-001 buffer_test.go（glibc 探针先验证） | mode 驱动写路由（full/line/no——切 "no" 先 flush pending）；size record-only = 忠实（glibc buf==NULL 忽略 size，liolib.c:731）；非法 option/缺 mode RAISE（'?' C 边界名臂）；分配失败不模拟（KI-034 残余） |
| f:lines / f:write / f:close | ✅ | i05/i06 golden + e2e + TestIOFLines | f:lines toclose=false（循环后句柄仍开——TestIOFLines 钉序）；f:write 返回 self；f:close 经 tofile（closed 句柄 RAISE "attempt to use a closed file"） |
| 标准句柄 io.stdin/io.stdout/io.stderr | ✅ | i12_stdin golden（stdin 管道）+ e2e + 差分 | host 通道访问时解析（SetStreams 换通道）；协程继承臂（newState copy） |
| 参数错误名通道（A1 seam） | ✅ | i13_funcname golden + e2e + 差分 + z9 隔离探针 | runtime.State.ArgName——getfuncname/funcnamefromcall 调用帧模型：method 臂 arg--（"bad argument #1 to 'seek'"）/"on bad self" 臂；NULL 臂 pushglobalfuncname io 拓扑回退（"io.open" 形 / 文件方法 '?'）；与官方字节一致 |
| io.lines 目录读取（EISDIR） | ✅ | i02_open golden（"nil\tIs a directory\t21"）+ zz9 (a) 装饰形钉 | opencheck 成功（O_RDONLY on dir）→ 首读 EISDIR → io_readline n>1 raise 形（"chunk:line: Is a directory"，不关闭——句柄骑 GC） |
| 原生 C 动态扩展 | ❌ 边界 | KI-001/ADR-0010（既有登记） | 与 io 无交互面；loadlib 边界见 package.md |

## 登记偏差

| 编号 | 偏差 | 说明 |
|---|---|---|
| KI-033 | huge-n 流式 | 官方 io.read(巨大 n) 经 luaL_prepbuffsize OOM（"not enough memory"，机器相关）；golua54 流式块读至 EOF。官方行为本身不可作 golden 钉（zz5 排除裁定）。 |
| KI-034 | 缓冲残余（文件句柄已忠实落地） | 文件句柄现忠实镜像 glibc 缓冲（mode/宽度 st_blksize→BUFSIZ/flush 点/ro 方向 EBADF/错误浮现点——CONF-001，glibc 探针 + 官方 golden 先验证；官方 files.lua :669-694 缓冲段端到端通过）。残余（三）：缓冲分配失败不模拟（Go process-fatal——KI-051 同族，仅资源枯竭路径）；popen 前置 fflush(NULL) 不追踪全局打开流列表（其他句柄 pending 跨 spawn 保持——官方套件不测此）；标准宿主通道写直通（经宿主自有通道不可观测）。 |
| KI-035 | popen 平台形态 | "sh -c cmd" spawn（官方 POSIX popen(3) 臂）；无 sh 宿主经 fileresult 明确失败（不模拟 ISO C 臂 "'popen' not supported"——平台不适用即明确报错）。Windows mode 语法 [rw][bt]? 未镜像（POSIX l_checkmodep 处处生效）。 |
| KI-011（增补） | readNum 小数点 | 官方经 lua_getlocaledecpoint 读 locale；golua54 恒 '.'（无 locale 层）。官方 CLI 同 C locale——两侧字节一致（i04 + 差分钉）。 |
| KI-028（部分闭合） | 参数错误名 | A1 seam 与官方 getfuncname 模型字节一致（i13 + z9 隔离探针钉）；调用点名通道已由 seam 复现——VM-010 处置（2026-12-20）：(1)(2)(4) 闭合（n01-n10 电池），残余 (3)(6) 登记 KNOWN_ISSUES——io 电池仅探 C 边界/方法/全局拓扑形态，无局部名分歧。 |

## 刻意跳过的钉（登记原因，非掩盖）

1. **i10_popen/zz8 不入 live 差分（fd 放置部分已随 STD-010 闭合）**：
   spawn 子进程的 fd 1 骑测试二进制 stdout（官方捕获共享同一描述符
   ——"cat" 将 "piped" 回显进 golden；harness 缓冲捕获不到）——
   进程内跳过理由仍成立；**fd 放置问题已随 STD-010（2026-12-20）
   闭合**：CLI 级差分电池 TestPopenCLIDifferential（tests/
   differential/popen_cli_diff_test.go——两侧皆进程、官方 golden 先
   捕获、五形态：管道回显/stderr 继承/stdin 继承/w-mode 子 stdout/
   exit-signal 状态）。电池暴露并钉住 r-mode 子进程 fd 0 继承分歧
   ——golua54 lPopen 曾未接线 c.Stdin（Go exec 未接线端 → 子进程读
   /dev/null），官方 popen 子进程恒继承父 fd 0；已随电池同批修复
   （stream.go lPopen + 注释口径更正，KI-035 同批）。popen 形态仍由
   A3 电池钉（TestIOPopen/TestIOPopenEdges——捕获先于实现，期望值
   固定）；zz8 #9 以文件侧通道等价钉（子进程 echo 写入 sink 文件）。
2. **zz5 不入电池/差分**：官方 pairs 序经 FILE* 元表非确定（Lua 5.4
   每状态随机化字符串哈希种子——两次捕获运行分歧）+ huge-n OOM 行
   机器相关（KI-033）。元表形态由 TestIOMetatable（排序键）钉。
3. **zz7/rf 无 golden**：交互形态探针，其形（句柄即值 typeerror、
   read(0)+read(100) 回推交互——s.read 回推槽修复）由 A2/A3 单元测试钉。
4. **地址渲染不入差分**：f_tostring 指针渲染官方非确定（%p）；
   harness print 经 __tostring 分派消费程序定义渲染（B），
   电池以 gsub("0x%x+","PTR") 归一钉。

## 验证证据（2026-12-17 实测）

- **电池**：i01-i13 共 12 探针 golden 首跑字节一致（复捕获全数
  复核，zz5 除外——见上）；夹具 5 文件 + adir/。
- **e2e**：tests/integration/std007_io_test.go（12 golden +
  md5 双守卫）+ internal/stdlib/io 单元电池（smoke_test.go 10 例 +
  behaviors_test.go 12 例——tmpfile/flush/setvbuf/f:lines/重绑定/
  read 格式/tostring/popen 校验/popen 九边/typeerror/write 方法/
  错误分支 + stream_test.go errno/readNum 单元）。
- **差分**：tests/differential/io_lib_diff_test.go 14 探针
  （12 电池 + zz6 + zz9 无指针重写）两侧字节一致 + exit 0；
  首跑捕获 i02 跨侧夹具泄漏真缺陷（官方 w-mode 创建 wo.txt 后
  golua54 侧 r-mode 结果翻转）→ 每侧独立夹具目录修复。
- **覆盖**（TD-004 纪律：`-count=1` + coverpkg union）：
  iolib **87.2%**（union 口径）、全局 **87.3%** ≥85%（§7 达标）。
- **race**：go test -race differential/integration/iolib 清洁
  （0 DATA RACE）。
- **交叉编译**：syscall.WaitStatus 全方法集 windows/darwin 构建
  核实（GOOS=windows/darwin go build——无 build tags）。
- **CONF-001 缓冲增补（2026-12-20 实测）**：glibc C 探针（setvbuf
  size 参数不达宽度——size-16 请求生效宽度与 16 无关、5000 字节写
  恰刷 st_blksize=4096；popen 方向——ro 句柄 EBADF 逐调用、clearerr
  不恢复可写；模式切换——切 "no" 先 flush、跨模式保持 pending）+
  官方 golden 文件（bufgold/iobuf_edges 双实现差分一致 rc=0）+
  官方 files.lua :669-694 缓冲段端到端通过；buffer_test.go 模型
  电池（宽度不变量可移植——常规文件 st_blksize 否则 BUFSIZ=8192，
  精确 4096 由差分 golden 钉）；platform.FileBlksize（linux/darwin 臂
  FileInfo.Sys *syscall.Stat_t seam——ADR-0009 无 unsafe；windows/
  other 臂 false → BUFSIZ fallback；PRJ-023 臂命名统一）；flush/seek/close/setvbuf("no") flush 点
  接线 + ioFlushNative/fFlushNative 真 flush（fileresult errno 形，
  liolib.c:737-745）。
- **提交链**：fee16cf（A1 userdata metatable + ArgName seam）+
  4a68041（A2 io 核心 + host 通道）+ 21ece78（A3 popen）+
  79c1b77（B harness __tostring 分派）+ 21048b5（B golden 电池）+
  9c43ff1（C live 差分）+ 文档批（本文件所属提交）。