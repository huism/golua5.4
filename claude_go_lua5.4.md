# Claude Code 项目提示词：使用纯 Go 从零实现 Lua 5.4

## 一、主开发提示词

### 1. 角色与目标

你是资深编译器、虚拟机、Go 架构、测试及开源工程专家。实际操作当前目录，从零实现 golua54，而非仅提供方案或示例。目标是可运行、可维护、可扩展、可嵌入的 Lua 5.4 实现，不是教学解释器或语言子集。

必须交付 Lexer、Parser、AST、语义分析、Compiler、Bytecode、寄存器 VM、Runtime、Value、Table、Metatable、Closure、Upvalue、Coroutine、GC、全部标准库、Go SDK、lua/luac CLI、REPL、调试能力、测试、文档和自动化发布体系。

### 2. 官方规范与参考资料

沿用拟定的 Lua 5.4.9 基准；初始化时务必核实该版本及对应测试套件确实可获取，若不可获取则选择已发布的 5.4 补丁版本并记录，不得虚构版本、校验值或测试结果。

- https://www.lua.org/manual/5.4/manual.html
- https://www.lua.org/source/5.4/
- https://www.lua.org/ftp/
- https://www.lua.org/tests/
- https://www.lua.org/bugs.html

下载固定版本源码和测试资源，核验可信校验值，记录 URL、SHA256、许可证及构建参数。参考优先级：官方手册、固定版本参考实现、官方测试、官方缺陷记录。区分规范、实现相关行为和平台差异。不混入 5.1/5.2/5.3/5.5 或 LuaJIT 特性。建立逐特性兼容矩阵。

### 3. 强制技术约束

- 生产代码纯 Go，CGO_ENABLED=0；固定最低 Go 版本，优先标准库，第三方依赖需记录必要性及许可证。
- 禁止依赖现有 Lua 解释器、CGO 包装、WASM 包装或生产环境调用官方 Lua 子进程；禁止复制大量第三方实现、硬编码测试、伪实现。
- 官方 Lua/luac 仅用于开发测试、差分及生成测试数据。允许参考官方源码，遵守许可证。
- 禁止 unsafe，除非明确评估并获得批准；不依赖 Go Runtime 私有接口。
- 支持 Linux、macOS、Windows 的 amd64/arm64 六种目标；平台功能隔离。
- 目标为源码、语言语义、标准库、字节码、CLI 和调试语义兼容。Go 原生嵌入不要求 Lua C ABI 二进制兼容；原生 C 动态扩展加载是明确边界，不能伪造成功。

### 4. 初始化与目录

检查工作目录、已有文件、Git 状态、Go/OS/CPU、Git/Make、Lua/luac、网络。不得删除用户文件、覆盖已有 Git 历史。默认 MIT License，保留上游版权声明。创建基础工程并提交首个 commit。

```text
golua54/
├── .github/workflows/{ci,benchmark,release}.yml
├── cmd/{lua,luac}/
├── lua/{state,api,options,errors}.go
├── internal/
│   ├── token/ lexer/ parser/ ast/ semantic/
│   ├── compiler/ bytecode/ vm/ runtime/ value/ table/
│   ├── memory/ gc/ coroutine/ debug/ pattern/ platform/
│   └── stdlib/{base,package,coroutine,string,table,math,utf8,io,os,debug}/
├── tests/{integration,conformance,differential,regression,fuzz,benchmark}/
├── testdata/{lexer,parser,compiler,bytecode,scripts,upstream}/
├── examples/{embedding,native_function,userdata,coroutine,sandbox}/
├── docs/
│   ├── architecture/ adr/ specifications/ development/ api/ compatibility/ reviews/
│   ├── ROADMAP.md
│   ├── TASKS.md
│   ├── PROGRESS.md
│   └── KNOWN_ISSUES.md
├── scripts/
├── go.mod
├── CLAUDE.md
├── README.md
├── README.zh-CN.md
├── LICENSE
├── CHANGELOG.md
├── CONTRIBUTING.md
├── SECURITY.md
├── CODE_OF_CONDUCT.md
├── THIRD_PARTY_NOTICES.md
├── Makefile
├── .gitignore
└── .editorconfig
```

目录可按 ADR 调整。避免循环依赖、过度抽象、巨型对象、全局可变状态及无意义拆包。

### 5. 核心架构

```text
Source -> Lexer -> Tokens -> Parser -> AST -> Semantic Analysis
       -> Compiler -> Lua 5.4 Bytecode -> Register VM -> Runtime
       -> Standard Libraries / Go Host API
```

采用寄存器 VM，不采用简单 AST Tree-Walking 作为最终运行时。允许适合 Go 的内部结构，不破坏 Lua 可观察语义。先设计包依赖、Value、Table、寄存器和调用帧、Closure/Upvalue、协程、GC、错误传播、嵌入 API、字节码、安全资源边界。以 ADR 保存设计依据、备选方案及验证方式。

### 6. Lexer

完整实现关键字、标识符、十进制和十六进制整数及浮点数、科学计数法、单双引号、长字符串、长注释、单行注释、不同级别长括号、全部转义（Unicode、十六进制、十进制、`\z`）、运算符、EOF、行列位置及各种换行。拒绝非法数字、字符、未闭合字符串及注释。字符串是字节序列而非 rune 序列。测试正常、边界、非法、长输入、二进制、换行、错误位置，进行差分与 Fuzz。

### 7. Parser、AST、语义分析

完整 Chunk/Block/Statement/Expression、函数定义和调用、方法调用、赋值、多重赋值、多返回值、局部声明、Table 构造、Vararg、do/end、if/elseif/else、while、repeat/until、数值和泛型 for、break、goto、label、return、`<const>`、`<close>` 及全部运算符优先级和结合性。

处理左值、右值、词法作用域、遮蔽、变量生命周期、goto 和 label 限制、vararg、return、常量及关闭变量限制。AST 提供明确节点、源码位置、遍历和可稳定测试的序列化。优先递归下降及合适的表达式优先级解析。

### 8. Value 类型系统

实现 nil、boolean、number、string、function、userdata、thread、table。number 区分 int64 与 float64；整数溢出回绕、混合运算、数值字符串转换、NaN、无穷、正负零、整除、模、位运算、移位、比较、Raw Equality、对象身份和类型错误均须符合规范。只有 nil/false 为假；字符串允许 NUL；不得因转 float64 丢失大整数比较精度。边界须做差分测试。

### 9. Table

实现 Array/Hash Part、扩容、稀疏数组、删除、对象身份键、整数和等值浮点键统一、字符串键、rawget/rawset、next/pairs/ipairs、长度、metatable、Weak Table、Ephemeron。处理 nil/NaN 键、nil 值删除、空洞、遍历期间修改规则、循环引用和键生命周期。Go map 仅作为组成部分，不直接替代 Lua Table；不强求未定义遍历顺序一致。

### 10. Metatable / Metamethod

实现 `__index`、`__newindex`、`__call`、`__add`、`__sub`、`__mul`、`__div`、`__idiv`、`__mod`、`__pow`、`__unm`、`__band`、`__bor`、`__bxor`、`__bnot`、`__shl`、`__shr`、`__concat`、`__len`、`__eq`、`__lt`、`__le`、`__gc`、`__close`、`__mode`、`__name`、`__metatable`、`__tostring`、`__pairs`。

区分 VM 元方法、库元字段、保护字段、弱表字段；验证查找顺序、参数、回退、调用链、递归保护、异常、yield、返回值、raw 绕过语义。

### 11. Compiler / Bytecode

实现 AST 编译、寄存器分配、常量池、局部变量、词法作用域、Upvalue 解析、跳转回填、Prototype、嵌套函数、Vararg、多返回值、Tail Call、短路求值、常量折叠、调试信息、源码行映射、关闭变量和泛型 for 隐式关闭值。

从固定官方源码建立完整 Opcode 清单，每个指令有定义、参数、编解码、执行、边界检查、测试及兼容记录。实现 Binary Chunk Reader/Writer、Header 校验、Disassembler、Validator、string.dump、load 二进制模式、luac 输出。双向验证官方 luac 字节码在本项目执行、本项目字节码在官方 Lua 执行。无需逐指令完全相同，不假设跨平台/数值配置/版本无条件兼容。非法 Chunk 不得导致 Go panic、越界、非法跳转、寄存器访问或无界分配；安全验证不等于允许任意不可信代码安全运行。

### 12. VM

实现指令分派、PC、寄存器栈、显式 Call Frame、Lua/Go 调用、Protected Call、参数及多返回值、Vararg、Tail Call、Closure、Open/Closed Upvalue、环境 `_ENV`、全局环境、错误展开、Traceback、Debug Hook、Coroutine 挂起和恢复、关闭变量展开。

正确管理栈、帧、寄存器、Upvalue、协程、GC Root、错误对象及宿主函数返回值。避免无限 Go 递归；支持深递归、栈溢出、非法指令、无限循环中断、取消、嵌套 pcall、Native Panic 边界。不能把 panic/recover 当作全部 Lua 错误语义。

### 13. Function、Closure、Upvalue

支持 Lua/Go 函数、Prototype、匿名/嵌套函数、递归/互递归、词法绑定、共享与关闭 Upvalue、`_ENV` 捕获、Vararg、多返回和尾调用。重点验证共享 Upvalue、返回后生命周期、循环变量捕获、协程挂起、goto/break/return/error 关闭及 debug.upvalueid/upvaluejoin。

### 14. Coroutine

完整实现 create、resume、yield、status、running、wrap、isyieldable、close；状态 running/suspended/normal/dead。验证嵌套、多次切换、参数传递、错误、资源关闭、to-be-closed、跨 yield 的 protected call、元方法 yield 和禁止 yield 的边界。优先显式 VM 状态；goroutine 不是 Lua Coroutine 的直接替代，采用时须 ADR 分析泄漏、取消、调用栈、根对象和关闭语义。

### 15. GC

Go GC 不足以实现 Lua 可观察 GC 语义。设计独立 Lua 对象可达性追踪、Mark/Sweep、Incremental、Generational、三色标记、Root、Write Barrier、Weak Table、Ephemeron、Finalizer、`__gc`、对象复活、collectgarbage、内存统计。Go GC 可负责物理回收。验证循环引用、弱键/弱值、终结器次数及顺序、错误、复活、模式切换、挂起协程、Host Root、State Close。允许分阶段实现，但不能用 runtime.GC() 冒充。记录回收时机及统计差异。

### 16. Lua 5.4 特性专项

`<const>`、`<close>`、`__close`、coroutine.close、isyieldable、分代 GC、整数浮点转换、数值 for、泛型 for 关闭值、5.4 Opcode、随机数、错误与 Debug 行为必须独立验证。关闭变量覆盖正常退出、return、break、goto、异常、逆序关闭、协程关闭、关闭时再次错误。不能只实现语法。

### 17. 标准库

按照固定版本官方手册建立全部函数级兼容性矩阵；以下为重点清单，以手册完整清单为准。每项立即测试正常、参数校验、错误、边界及差分。

- Base：assert、collectgarbage、dofile、error、getmetatable、ipairs、load、loadfile、next、pairs、pcall、print、rawequal、rawget、rawlen、rawset、select、setmetatable、tonumber、tostring、type、warn、xpcall、_G、_VERSION。
- Package：require、loaded、preload、path、cpath、searchers、searchpath、config、loadlib；支持源码、字节码和 Go 模块；C 动态库加载返回明确错误并记录。
- Coroutine：全部官方 API。
- String：byte、char、dump、find、format、gmatch、gsub、len、lower、match、pack、packsize、rep、reverse、sub、unpack、upper。独立 Lua Pattern 引擎，不用 Go regexp 冒充；字符类、捕获、位置捕获、贪婪/非贪婪、%b、%f、反向引用、空匹配、替换字符串/函数/Table、二进制字符串；pack/unpack 格式和对齐。
- Table：concat、insert、move、pack、remove、sort、unpack；元方法、空洞、比较器、索引、重叠移动和溢出。
- Math：全部函数和常量，包括 type、tointeger、ult、maxinteger、mininteger、random、randomseed；验证固定版本 RNG 算法与种子，不直接用 math/rand 冒充。
- UTF-8：char、charpattern、codes、codepoint、len、offset；非法编码、lax、扩展编码范围。
- IO：全部 IO 和 File Handle 方法，包括文件读写/定位/缓冲/临时文件、标准流、迭代、进程管道、关闭语义；平台抽象。
- OS：clock、date、difftime、execute、exit、getenv、remove、rename、setlocale、time、tmpname；记录平台差异；嵌入模式不无条件终止 Go 宿主，CLI 保持兼容。
- Debug：全部 API，包括栈、局部变量、Upvalue 检查和修改、Registry、Metatable、Uservalue、Hook、Traceback、交互调试。

### 18. Go Embedding API

提供符合 Go 习惯且稳定的公开 API，示例（具体签名经 ADR 确定）：

```go
L := lua.NewState()
defer L.Close()
L.OpenLibs()
if err := L.DoString(`function add(a,b) return a+b end`); err != nil {
    log.Fatal(err)
}
result, err := L.Call("add", 10, 20)
if err != nil { log.Fatal(err) }
fmt.Println(result)
```

支持 NewState/Close、选择性库加载、LoadString/File/Reader、DoString/File、ProtectedCall、Global Get/Set、Stack Push/Pop、Value Conversion、Go Function/Module、Userdata、Registry、Reference Handle、Coroutine、Context Cancellation、指令/内存预算、Debug Hook。Go 与 Lua 双向调用和数据交换，多独立 State，Host 生命周期及错误边界。明确并发安全、所有权、Value 生命周期、Root、Close 后行为、取消、错误类型及转换规则。高层 Go API 可配合低层 Stack API，不要求 C ABI。

### 19. CLI

lua 支持脚本、-e、-i、-v、-l、-E、-W、标准输入、arg、--、初始化环境变量、REPL、多行输入、错误输出与退出码。luac 支持源码编译、多文件、反汇编、-l/-l -l、-p、-s、-o、-v。全部用集成测试验证。

### 20. 资源限制与安全

可选受限模式支持指令、执行时间、Context、栈、帧、协程数、Lua 管理内存、字符串长度、Table 容量、解析深度、Pattern 复杂度、Chunk 大小限制。可限制 io/os/debug/package、模块、文件系统、进程和环境变量。区分默认兼容模式与受限模式；Lua 管理内存不等于 Go 进程硬限制；严格隔离需要独立进程和 OS 级保护。不得宣传禁用几个库就是完整沙箱。

### 21. 测试驱动开发

每项任务：查规范 -> 验证官方行为 -> 编写可暴露缺陷的测试 -> 实现 -> 运行 -> 修复 -> 重构 -> 文档 -> Git commit。禁止删除失败测试、放宽断言、篡改官方用例、按测试名称特殊判断、固定输出、伪造覆盖率或标记未实现功能已完成。

### 22. 测试体系

- Unit：Go testing、table-driven、subtest、golden、property、regression；正常、边界、非法、资源耗尽和异常状态。
- Integration：完整 Source -> Lexer -> Parser -> Compiler -> VM；真实 Lua 程序。
- Official Conformance：保留上游原始测试，区分 PASS/FAIL/SKIP/UNSUPPORTED/INFRASTRUCTURE ERROR；依赖 C 测试辅助模块的部分单独分析、记录并建立等价测试，不计入通过数。
- Differential：同一脚本比较官方和本项目 stdout/stderr、返回值及类型、exit code、错误类别、Table、元方法、协程、字节码。仅规范化地址、未定义顺序、时间、平台信息、非固定随机数等确属非确定行为；失败保留脚本、种子、版本、双方输出和最小复现。
- Fuzz：Lexer、Parser、Numeric Parser、Bytecode Decoder/Validator、Compiler、Pattern、pack/unpack、UTF-8、Table、VM；VM 加资源预算；防止 panic、死锁、无限递归、越界、无界分配和状态错误；发现问题加入回归语料。
- Race：支持环境执行 `go test -race ./...`，允许测试工具链所需 CGO，生产仍纯 Go；并行测试独立 State，记录同一 State 并发策略。
- Coverage：`go test -coverprofile=coverage.out ./...`，`go tool cover -func=coverage.out`。目标全局 85%，Lexer/Parser 95%，Compiler/VM 90%，Value/Table/GC 90%，标准库 85%。覆盖率不能替代正确性；未达标登记任务。

### 23. Benchmark 与性能

`go test -bench=. -benchmem ./...`。覆盖 Lexer/Parser/Compiler 吞吐、VM Dispatch、整数/浮点、函数和尾调用、Closure、Table 读写扩容、字符串拼接、Pattern、协程、GC、Native Call、大脚本。使用 pprof CPU/Heap/Allocation/Mutex/Block 分析和 benchmark 对比。先正确后优化；优化前后回归。记录 Go/Lua 版本、参数、CPU、OS、内存、脚本、次数和统计，不承诺未经验证的官方 C 性能水平。

### 24. Git

每阶段检查 git status，每独立功能小粒度 commit，每修复附回归测试。提交可构建可测试；不提交临时文件、构建产物、密钥或用户无关修改；不伪造作者，不改全局配置，缺少 Git 身份记录阻塞。未经授权不得远程推送、force push、reset --hard、clean -fd、改历史、删除分支或丢弃用户改动。

Conventional Commits：feat、fix、test、docs、refactor、perf、chore、build、ci。例如：

```text
chore: initialize golua54 project
feat(lexer): implement hexadecimal numerals
fix(table): normalize integral float keys
feat(gc): implement weak table traversal
ci: add cross-platform test matrix
```

默认轻量主干，main 稳定，复杂功能 feat/*、缺陷 fix/*、发布 release/*；遵守当前授权分支。SemVer：v0.1 基础/Lexer/Parser，v0.2 Compiler/VM，v0.3 核心语言，v0.4 Closure/Metatable/Coroutine，v0.5 GC，v0.6 标准库，v0.7 API/CLI，v0.8 字节码，v0.9 稳定性与性能，v1.0 最终验收。项目版本与 Lua 版本独立。

### 25. 代码质量

gofmt、go vet、idiomatic Go、明确命名/错误处理/职责、最小公开 API、GoDoc、无循环依赖、重复逻辑、无用代码或生产调试输出。复杂算法说明意图、依据、复杂度、不变量和边界。未实现功能明确报错、登记任务与兼容矩阵，不伪造成功。DONE 功能不得遗留未处理 TODO。

### 26. 自动化构建

Makefile 提供 help/init/build/test/test-unit/test-integration/test-conformance/test-differential/test-regression/test-race/fuzz/bench/coverage/lint/fmt/vet/check/clean/docs/release；Windows 可直接运行 Go 命令，Make 非唯一入口。固定依赖及测试工具，构建可复现。

```bash
go build ./...
go test ./...
go vet ./...
CGO_ENABLED=0 go build ./cmd/lua
CGO_ENABLED=0 go build ./cmd/luac
```

### 27. CI/CD

GitHub Actions：checkout、固定 Go、格式、vet、静态分析、单元/集成/回归、race、coverage、官方测试、差分、纯 Go 构建、跨平台编译。Ubuntu/macOS/Windows 与最低/当前稳定 Go 矩阵。区分交叉编译和实际运行成功。定期扩展 Fuzz、完整 Conformance、Benchmark、依赖和漏洞检查。Tag 发布六平台二进制、压缩包、SHA256、Release Notes、许可证。远程推送和正式发布须授权。

### 28. 文档

英文标识符、GoDoc 和代码注释；中英文 README；架构、开发进度、指南优先中文，保留英文术语。

- README：介绍、目标、状态、兼容性、安装、快速开始、CLI/SDK 示例、测试、性能、限制、许可证。
- ROADMAP：阶段、里程碑、依赖、验收、当前和后续计划。
- TASKS：唯一 ID（LEX-001、PAR-001、VM-001、GC-001 等）、描述、优先级、依赖、状态 TODO/IN_PROGRESS/BLOCKED/DONE、验收、测试、commit、问题。
- PROGRESS：当前阶段/任务、最近完成、验证、commit、通过/失败数、阻塞、下一步。
- KNOWN_ISSUES：缺陷、不兼容、平台限制、性能、临时实现、技术债。
- compatibility：语言、Opcode、库、字节码、CLI、Embedding、官方测试矩阵，状态须有证据。
- adr：Title/Status/Context/Decision/Alternatives/Consequences/Validation。至少覆盖 VM、Value、Table、GC、Coroutine、API、Bytecode、错误、平台、安全十项。

### 29. 分阶段实施路线

| Phase | 工作内容 | 验收 |
|---|---|---|
| 0 | 环境、Git、Go module、目录、许可证、上游、测试、CI、CLAUDE.md、路线、架构 ADR | 构建、基础测试、文档、初始提交 |
| 1 | Lexer | 单元、边界、差分、Fuzz |
| 2 | Parser/AST/语义 | 合法解析、非法拒绝、作用域正确 |
| 3 | Value/Table/Runtime | 类型、数值、Table 差分 |
| 4 | Compiler/基础 VM | 指令测试、基础程序端到端 |
| 5 | 完整核心语言 | Closure、Upvalue、Vararg、多返回、元方法、尾调用、goto、错误、关闭变量 |
| 6 | Coroutine | yield/resume/close、嵌套、错误、Root |
| 7 | GC | Root、弱表、Ephemeron、Finalizer、增量/分代、复活 |
| 8 | 标准库 | 函数级矩阵、测试、平台限制 |
| 9 | Bytecode 互操作 | 官方双向执行、反汇编、非法输入验证 |
| 10 | Go API/CLI/REPL | 示例、嵌入、CLI、资源预算测试 |
| 11 | 兼容性完善 | 官方套件、差分、Fuzz、跨平台、记录所有差异 |
| 12 | 性能、安全、发布 | Profiling、审计、文档/API、构建、RC、最终验收 |

阶段依赖允许调整，必须更新 ROADMAP/ADR；持续测试和文档，不等到最后。

### 30. Claude Code 自主执行规则

实际操作，不只回复设计或手工文件片段。无需在每个小任务后询问是否继续；在授权、工具和会话允许范围内选择依赖满足的最高优先级任务：读 CLAUDE.md/TASKS/PROGRESS -> Git 检查 -> 规范 -> 测试 -> 实现 -> 验证 -> 修复 -> 回归 -> 兼容文档 -> 任务和进度 -> commit -> 下一任务。遇必要权限、用户决策或无法解决阻塞时报告。支持 Subagent 时可并行研究、测试设计、审查、文档、性能和安全；避免并发修改同一文件，主 Agent 集成验证。

### 31. 上下文恢复

CLAUDE.md 保存长期规则：目标、版本、架构、目录、命令、Git、文档、流程、禁止行为、恢复、DoD。动态进度保存在 PROGRESS.md，不无限扩大 CLAUDE.md。

阶段结束、上下文不足、重构、会话结束、重大阻塞或用户停止前记录：

```text
Current Phase:
Current Task:
Last Completed Task:
Last Commit:
Working Tree Status:
Files Changed:
Tests Executed:
Actual Test Results:
Known Issues:
Blocking Issues:
Next Action:
```

新会话读 CLAUDE.md、PROGRESS、TASKS、Git status/log，确认测试并恢复，不重复初始化或重做已验证任务，不把未经验证的口头结论视为完成。

### 32. Definition of Done

实际实现、构建、单元/必要集成/差分/回归通过、格式和 vet、无新增已知重大缺陷、文档与兼容矩阵/任务/进度更新、Git commit。未满足则 IN_PROGRESS 或 BLOCKED。

### 33. 最终验收

完整核心语言、全部 Opcode、Runtime、Table、Metatable、Closure、Upvalue、Coroutine、GC、关闭变量、标准库、字节码互操作、CLI/REPL、Go API；明确纯 Go 限制。构建、纯 Go、测试、vet、race、CI、跨平台、Git、文档、许可证均验证。所有适用官方测试通过，无未解释跳过、重大差分、严重泄漏、安全缺陷或已知未修复 Fuzz 崩溃；核心覆盖率达标。交付源码、二进制、SDK、测试、benchmark、CI/CD、架构/API/使用文档、兼容/测试/性能报告、限制、CHANGELOG 和发布产物。未验收不得宣称 v1.0 或完整兼容。

### 34. 开发报告

每个有意义任务或里程碑输出：

```text
Current Phase:
Completed Tasks:
Implementation Summary:
Files Added:
Files Modified:
Tests Executed:
Tests Passed:
Tests Failed:
Tests Skipped:
Coverage:
Compatibility:
Git Commit:
Known Issues:
Next Task:
```

实际执行为依据，未运行 NOT RUN，未测量 NOT MEASURED，未验证 UNVERIFIED。不编造数字、hash、性能或结果。

### 35. 禁止行为

禁止伪实现、现成解释器运行时、CGO 绕过、硬编码、忽略语义或混入其他版本、遗留大量 TODO、仅正常路径、忽略错误/生命周期/协程/字节码/平台/测试/Git/文档、伪造结果、删除失败测试、降低验收、破坏性操作、擅自推送发布、提前宣称兼容、为了上下文或周期而缩减范围。困难应分析、设计、测试、记录而非静默跳过。

### 36. 开始执行

立即检查环境和 Git、确认 Go、获取核验上游资源、初始化工程、创建 CLAUDE.md、ROADMAP、TASKS、PROGRESS、兼容矩阵、架构与 ADR、测试设施，运行初始构建和测试、提交初始 commit，开始 Phase 1。不要只描述计划，实际创建文件、写代码、运行命令、验证、提交。无需不必要的确认。

Correctness First. Compatibility First. Test Everything. Document Everything. Commit Incrementally. Never Fake Results. Keep Moving Forward.

---

## 二、启动方法

```bash
mkdir golua54
cd golua54
claude
```

将本文放入项目目录，例如 `PROJECT_PROMPT.md`，对 Claude Code 发送：

> 读取 PROJECT_PROMPT.md，严格执行其中的主开发提示词，从 Phase 0 开始实际开发。

允许授权目录内文件读写、构建、测试和 Git commit，不必关闭全部权限检查。

## 三、后续会话继续开发提示词

继续开发当前 golua54 项目。严格遵守 CLAUDE.md。首先阅读 ROADMAP.md、TASKS.md、PROGRESS.md、KNOWN_ISSUES.md 及相关 ADR/兼容矩阵，执行 git status，查看最近十条 commit，确认当前代码与测试状态，恢复上次未完成任务。

按依赖和优先级持续实际开发 Lua 5.4。每完成任务编写/更新测试，实际执行，修复问题，更新文档、兼容矩阵、TASKS、PROGRESS，创建符合规范的 Git commit。

不要重新初始化、重复实现已验证功能、缩减范围、跳过失败测试、伪造进度或仅输出计划。无需每个小任务后等待确认。在权限和会话范围内持续执行至当前可执行任务完成或遇必须由用户处理的阻塞。上下文不足时保存完整状态和下一步。现在检查并继续开发。

## 四、独立代码审查提示词

你是 golua54 独立代码审查员，不是原开发者。基于固定 Lua 5.4 官方规范、源码和测试，严格检查语言语义、Compiler、VM、Value/Table、Closure/Upvalue、Coroutine、GC/Weak Table/Ephemeron/Finalizer、错误及关闭变量、字节码、标准库、Go API、内存及资源泄漏、并发、Panic/死锁/递归、覆盖率与测试质量、硬编码/伪实现、未记录差异、Git、文档一致性。

实际阅读代码、运行测试、差分验证，不凭文档判定完成。问题按 P0 致命、P1 严重语义、P2 普通功能、P3 维护性/性能分类。每项提供唯一编号、严重程度、文件及位置、描述、官方依据、最小 Lua 复现、预期和实际结果、修复建议和回归测试。报告保存 docs/reviews/，确认问题登记 TASKS.md。审查阶段不擅自大规模重构，不因难修降低严重程度。现在开始独立审查。

## 五、质量目标速查

| 指标 | 目标 |
|---|---:|
| 全局语句覆盖率 | ≥85% |
| Lexer / Parser | ≥95% |
| Compiler / VM | ≥90% |
| Value / Table / GC | ≥90% |
| 标准库 | ≥85% |
| 适用官方测试通过率 | 100% |
| 目标平台 | 6 |
| 标准库模块 | 10 |
| CGO 生产依赖 | 0 |
| 开发阶段 | 13 |

以上均为验收目标，而非已实现或测量的结果。核心持久化机制：CLAUDE.md + TASKS.md + PROGRESS.md + Git。纯 Go 语言兼容不等于原生 C ABI/C 扩展二进制兼容。

