# TASKS — golua54

任务唯一 ID 规则：`<域>-<三位序号>`，域示例：PRJ（工程）、LEX、PAR、SEM、
VAL、TBL、CMP、VM、FUN、COR、GC、LIB、BC、API、CLI、SEC、TEST、DOC、CI。
状态：TODO / IN_PROGRESS / BLOCKED / DONE。DONE 必须有证据（测试输出/commit）。
优先级：P0 阻塞后续、P1 高、P2 中、P3 低。

## Phase 0 — 工程初始化

| ID | 描述 | 优先级 | 依赖 | 状态 | 验收 | 测试 | Commit |
|---|---|---|---|---|---|---|---|
| PRJ-001 | 环境检查（Go/Git/OS/网络/工具链） | P0 | — | DONE | 记录于 PROGRESS.md | — | （随 PRJ-006） |
| PRJ-002 | 上游 Lua 5.4.9 源码+测试套件下载与 SHA256 核验 | P0 | PRJ-001 | DONE | docs/compatibility/upstream.md | 构建并运行 `lua -v` 验证 | （随 PRJ-006） |
| PRJ-003 | 目录骨架、go.mod、LICENSE、.gitignore、.editorconfig | P0 | PRJ-001 | DONE | `go build ./...` 通过 | — | （随 PRJ-006） |
| PRJ-004 | CLAUDE.md、ROADMAP、TASKS、PROGRESS、KNOWN_ISSUES | P0 | PRJ-001 | DONE | 文档齐全 | — | （随 PRJ-006） |
| PRJ-005 | 10 项架构 ADR（VM/Value/Table/GC/Coroutine/API/Bytecode/错误/平台/安全） | P0 | PRJ-003 | DONE | docs/adr/ADR-0001..0010 | — | （随 PRJ-006） |
| PRJ-006 | CI/benchmark/release workflow、Makefile、scripts、初始 commit | P0 | PRJ-003..005 | DONE | 初始提交可构建可测试 | `go build ./...`、`go vet ./...`、`go test ./...`、CLI 冒烟（明确报错退出 1）均通过（2026-12-12） | chore: initialize golua54 project（本提交） |
| PRJ-007 | README 中英双版、CHANGELOG、CONTRIBUTING、SECURITY、CoC、THIRD_PARTY | P1 | PRJ-004 | DONE | 文件齐全 | — | （随 PRJ-006） |
| PRJ-008 | cmd/lua、cmd/luac 占位入口（明确报错，不伪造） | P1 | PRJ-003 | DONE | 构建通过，运行输出明确未实现错误 | 冒烟 | （随 PRJ-006） |

## Phase 1 — Lexer

| ID | 描述 | 优先级 | 依赖 | 状态 | 验收 | 测试 | Commit |
|---|---|---|---|---|---|---|---|
| LEX-001 | Token 定义全集（关键字/运算符/界符/EOF），与官方 lopcodes 无关但枚举须覆盖手册全部符号 | P0 | PRJ-006 | TODO | 单元 | token_test.go | — |
| LEX-002 | Lexer 核心：位置跟踪（行/列）、各类换行（\n、\r\n、\r）、EOF、非法字符拒绝 | P0 | LEX-001 | TODO | 单元+差分 | lexer_test.go | — |
| LEX-003 | 标识符与关键字（含 `<const>`/`<close>` 属性标记的语法入口在 Parser 处理，Lexer 只产 token） | P0 | LEX-002 | TODO | 单元 | lexer_test.go | — |
| LEX-004 | 数字：十进制/十六进制整数与浮点、科学计数法、十六进制浮点、\x、溢出/inf 语义、malformed number | P0 | LEX-002 | TODO | 单元+差分+边界 | number_test.go | — |
| LEX-005 | 字符串：单/双引号、全部转义（\a\b\f\n\r\t\v\\ \" \' \xXX \ddd \u{XXX} \z）、NUL、未闭合拒绝 | P0 | LEX-002 | TODO | 单元+差分 | string_test.go | — |
| LEX-006 | 长字符串/长注释 `[=*[ ... ]=*=]`、嵌套级别、未闭合拒绝 | P0 | LEX-002 | TODO | 单元+差分 | longstring_test.go | — |
| LEX-007 | 注释：单行 `--`、长注释、`#!` shebang 行跳过 | P1 | LEX-002 | TODO | 单元 | lexer_test.go | — |
| LEX-008 | 错误消息与官方格式对齐（unexpected symbol near、malformed number near、unfinished string 等），记录差异 | P1 | LEX-002..007 | TODO | 差分 | error_msg_test.go | — |
| LEX-009 | Lexer Fuzz 目标 + 回归语料 | P1 | LEX-002..007 | TODO | `go test -fuzz` 短跑无崩溃 | fuzz_test.go | — |
| LEX-010 | Lexer 差分测试框架（vs 官方 5.4.9 luac/lua） | P1 | PRJ-002 | TODO | 差分脚本可运行 | tests/differential/ | — |
| LEX-011 | Lexer 覆盖率 ≥95% | P2 | LEX-001..010 | TODO | coverage 报告 | — | — |

## Phase 2 — Parser / AST / 语义

| ID | 描述 | 优先级 | 依赖 | 状态 |
|---|---|---|---|---|
| PAR-001 | AST 节点定义（全部语句/表达式）、位置、遍历、稳定序列化 | P0 | LEX-010 | TODO |
| PAR-002 | 递归下降 Parser：块/语句/表达式、优先级与结合性全集 | P0 | PAR-001 | TODO |
| PAR-003 | 函数定义/调用/方法调用、多重赋值、多返回、vararg、table 构造 | P0 | PAR-002 | TODO |
| PAR-004 | goto/label 限制、`<const>`、`<close>`、return/break 位置限制 | P0 | PAR-002 | TODO |
| PAR-005 | 数值 for / 泛型 for 解析 | P0 | PAR-002 | TODO |
| PAR-006 | 语义分析：词法作用域、遮蔽、生命周期、左值/右值、常量与关闭变量限制 | P1 | PAR-002..005 | TODO |
| PAR-007 | Parser Fuzz + 差分（非法输入拒绝与官方一致） | P1 | PAR-002..006 | TODO |
| PAR-008 | Parser 覆盖率 ≥95% | P2 | PAR-001..007 | TODO |

## Phase 3+（占位，随开发展开）

| ID | 描述 | 状态 |
|---|---|---|
| VAL-001..00n | Value 类型系统：int64/float64 区分、溢出回绕、混合运算、比较、Raw Equality、边界差分 | TODO |
| TBL-001..00n | Table：array/hash、扩容、稀疏、键归一、next/pairs/ipairs、长度、metatable、弱表、Ephemeron | TODO |
| CMP-001..00n | Compiler：寄存器分配、常量池、upvalue 解析、跳转回填、尾调用、调试信息 | TODO |
| VM-001..00n | VM：分派、帧、保护调用、错误展开、traceback、hook、协程挂起恢复 | TODO |
| COR-001..00n | Coroutine 完整 API 与语义 | TODO |
| GC-001..00n | GC：Root、写屏障、弱表、finalizer、增量/分代、collectgarbage | TODO |
| LIB-001..00n | 标准库十模块（函数级矩阵） | TODO |
| BC-001..00n | 字节码：Binary chunk 读写、Header、Disassembler、Validator、双向互操作 | TODO |
| API-001..00n | Go 嵌入 API | TODO |
| CLI-001..00n | lua/luac CLI 与 REPL | TODO |
| SEC-001..00n | 资源限制模式 | TODO |
| CI-001..00n | CI 完善：跨平台矩阵、race、coverage、fuzz 定时、官方测试、差分 | TODO |
| DOC-001..00n | 文档持续维护 | TODO |

## BLOCKED 记录

（暂无。出现阻塞时在此登记：ID、原因、需要的决策/授权。）