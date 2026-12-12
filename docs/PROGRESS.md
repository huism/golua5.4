# PROGRESS — golua54

动态进度文件。每个阶段结束、上下文不足、重大阻塞前必须按 §31 格式更新。

## 当前状态（会话快照）

```text
Current Phase: Phase 2 DONE（Parser / AST / 语义全部 8 任务完成）→ 进入 Phase 3
Current Task: Phase 3（Value / Table / Runtime 基础）待启动；v0.1 范围
               （Phase 0–2）工程上已齐备（打 tag 须用户授权，未打）
Last Completed Task: PAR-007（FuzzParser + TestParserDifferential，175dfd5）、
               PAR-008（覆盖率签核：parser 96.7%、ast 100%、semantic 94.2%）；
               此前 PAR-006/004（e7289fb/7244ad2）、PAR-001..005
Last Commit: 175dfd5 test(parser): add fuzz target and differential harness
               (PAR-007)（本快照的文档更新随下一次 docs 提交）
Working Tree Status: docs 更新待提交（代码与测试已全部提交）
Files Changed: tests/fuzz/parser_fuzz_test.go、tests/differential/
               parser_diff_test.go、testdata/scripts/parser_diff/（28 例）、
               docs/TASKS.md、docs/ROADMAP.md、docs/PROGRESS.md、CHANGELOG.md
Tests Executed: go build ./...；go vet ./...；gofmt -l .（clean）；
               go test -count=1 ./...（全绿）；go test -fuzz=FuzzParser
               -fuzztime=15s（1,239,542 execs、538 interesting inputs、0 崩溃）；
               TestParserDifferential 28/28 PASS（官方 luac 5.4.9 逐例比对
               Msg/Near/Line）；go test -cover（parser 96.7%、semantic 94.2%）；
               语法错误探针 14 例（luac -o /dev/null，逐例核实消息）
Actual Test Results: 全部通过（2026-12-12 实测）：go test -count=1 ./... 全绿；
               28 差分用例（9 语义错误 + MAXVARS near + 13 语法错误探针 +
               6 合法程序）与官方 5.4.9 完全一致；FuzzParser 无崩溃且确定性；
               build/vet/gofmt 通过
Known Issues: 见 docs/KNOWN_ISSUES.md（KI-001..009、TD-001..002；KI-008/KI-009
               为 Phase 2 已登记偏差）
Blocking Issues: 无
Next Action: Phase 3（Value / Table / Runtime 基础，按 ROADMAP：类型与数值
               语义差分、Table 差分）。建议起点：internal/value（ADR-0002
               tagged 结构，无 unsafe）+ internal/table（ADR-0003 array+hash
               混合），先写数值/字符串语义单测与官方探针差分，再 Table。
```

## 环境事实（2026-12-12 实测）

- Go 1.25.6 linux/amd64；Git 2.43.0（身份 huism 已配置）；
  gcc 13.3.0 / GNU Make 4.3；WSL2 x86_64，16 核；无系统 lua/luac。
- 官方参考实现 Lua 5.4.9 已构建于 `~/code/lua-ref/`（仓库外），
  `lua -v` 输出 `Lua 5.4.9  Copyright (C) 1994-2026 Lua.org, PUC-Rio`。
- 上游 SHA256 与构建参数：docs/compatibility/upstream.md。
- 模块路径：`golua54`（本地模块，未配置远程；远程推送须授权）。
- go.mod 最低 Go：1.25。

## 最近完成

- Phase 2 Parser 语法（PAR-002/003/005，PAR-004 语法侧）：
  internal/parser 递归下降 Parser，镜像官方 lparser.c 结构——全部语句
  （if/while/repeat/for/local/function/label/goto/break/return/表达式语句）、
  表达式（官方优先级表、`^`/`..` 右结合、后缀链、构造器、函数表达式、
  vararg 门控）、官方错误纪律（sticky 首错、check_match 双形式、
  semerror 无 near 家族）；三处递归深度站点保持官方结构，
  "C stack overflow" 阈值与官方实测一致（KI-006 记录基线偏差）。
  internal/ast 补 Pos 约定文档（算子节点记算子 token，其余记引入 token）。
  提交：56d49ba（核心）、57177aa（语法 + 测试）。
- Phase 1 全部任务（LEX-001..011）：internal/token（token 全集，100% 覆盖）、
  internal/lexer（Lua 5.4.9 词法分析器：位置跟踪、名称/关键字、数字
  （十进制/十六进制/浮点/十六进制浮点 + 指数饱和策略 KI-005）、字符串全转义、
  长字符串/长注释、注释、12 条官方词法错误与 txtToken near 渲染）、
  FuzzLexer + 15 种子语料（20s 2.43M execs 无崩溃）、差分框架
  （26 用例 vs 官方 5.4.9 luac，Msg/Near/Line 精确匹配，含 luaO_chunkid
  截断处理）。提交：3100f1c、6e27f5d、0f443f6。
- Phase 0 全部任务（PRJ-001..008）：工程骨架、上游核验（Lua 5.4.9，
  SHA256 记录于 docs/compatibility/upstream.md）、官方参考实现构建、
  CLAUDE.md/ROADMAP/TASKS/PROGRESS/KNOWN_ISSUES、10 项 ADR、
  README 双语、CI/benchmark/release workflow、Makefile、scripts、
  cmd/lua 与 cmd/luac 占位入口。

## 验证记录（均为 2026-12-12 实际执行）

Phase 2（语义 + fuzz/差分，PAR-006..008）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：全部 ok（ast/lexer/parser/semantic/token/
  differential/fuzz）。
- `go test -fuzz=FuzzParser -fuzztime=15s ./tests/fuzz/`：PASS；
  elapsed ~15s、execs 1,239,542、new interesting 538、0 崩溃。
- `TestParserDifferential`（tests/differential）：28/28 PASS——
  官方 `luac -o /dev/null` 输出与 golua54 Parse 首个错误 Msg/Near/Line
  逐例一致（9 语义错误、MAXVARS near "'='"、13 语法错误探针、6 合法程序）。
- 覆盖率（PAR-008 签核）：internal/parser 96.7%、internal/ast 100%
  （Lexer/Parser ≥95% 达标）；internal/semantic 94.2%。
- 语法错误探针（14 例，luac -o /dev/null）：`local`→`<name> expected
  near <eof>`、`if then end`→`unexpected symbol near 'then'`、
  `x = `→`unexpected symbol near <eof>`、`function f(`→`<name> or '...'
  expected near <eof>`、`for i = 1 do end`→`',' expected near 'do'`、
  `while do end`→`unexpected symbol near 'do'`、`end`→`<eof> expected
  near 'end'`、`)`→`unexpected symbol near ')'`、`f() = 1`/`(a) = 2`→
  `syntax error near '='`、`elseif x then end`→`<eof> expected near
  'elseif'`、`until true`→`<eof> expected near 'until'`、
  `function f() break end`→`break outside loop at line 1`；
  `local x <const>`（无初始化）官方 clean。

Phase 2（Parser 语法）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：internal/ast、internal/lexer、internal/parser、
  internal/token、tests/differential、tests/fuzz 全部 ok。
- internal/parser：17 个顶层测试全绿——TestParseGoldens（golden Dump，
  含全语法构型）、TestParseErrors（~50 条官方错误消息逐例固定：
  Msg/Near/Line 精确匹配）、TestParseAccepts、TestDepthThresholds
  （18 例深度阈值：do/not/括号/多目标/concat/嵌套表/嵌套函数/纯函数）、
  TestLeftAssocUnlimited（5000 项 `+` 链、`;`×500、300 条顺序 local）、
  TestBlockPos、TestFuncBodyWhereLines、TestParseBoolLiterals。
- 官方参考探针（luac -o /dev/null，~/code/lua-ref/ 已构建）：
  深度阈值（do^199 错 / do^198 过、not^197 错 / not^196 过、
  198 逗号目标、198 项 concat 链、199 层嵌套函数、`function f()^199 end^199`）、
  错误消息语料（~50 例）、限制消息（"too many local variables (limit is 200)
  in main function near <eof>"、"break outside loop at line 1"、
  "no visible label 'nolabel' for <goto> at line 1"）。
- 源码核对（lparser.c/llex.c/lcode.c/lstate.c/llimits.h）：subexpr 优先级表、
  restassign 递归、statement enterlevel、check_match 复杂形式、
  luaK_semerror 清 token、funcargs check_match 位置、parlist/body/constructor、
  MAXVARS=200、errorlimit 消息格式、labelstat 贪心跳过、undefgoto。

Phase 1（Lexer）：

- `go build ./...`、`go vet ./...`：通过；`gofmt -l .`：无输出。
- `go test -count=1 ./...`：internal/lexer、internal/token、
  tests/differential、tests/fuzz 全部 ok（cmd/lua、cmd/luac 无测试文件）。
- `go test -fuzz=FuzzLexer -fuzztime=20s ./tests/fuzz/`：PASS；
  elapsed 21s、execs 2,428,708、new interesting 391（total 416）、0 崩溃。
- 覆盖率（`go test -coverprofile` + `go tool cover -func`）：
  internal/lexer 98.6%、internal/token 100%（Lexer/Parser 目标 ≥95% 达成；
  未覆盖仅为防御性 EOF 守卫分支）。
- 差分（tests/differential，参考实现存在）：26 用例全部 PASS；
  词法错误用例要求 Msg/Near/Line 与官方 luac 输出精确一致。

Phase 0：

- `go build ./...`：通过。
- `go vet ./...`：通过。
- `gofmt -l .`：无输出（clean）。
- `go test -count=1 ./...`：通过（无测试文件，Phase 0 预期）。
- `CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac`：通过；冒烟运行输出
  明确未实现错误，退出码 1。
- 官方参考构建：成功；`lua -v` / `luac -v` 输出
  `Lua 5.4.9  Copyright (C) 1994-2026 Lua.org, PUC-Rio`。

## 阻塞与决策记录

- 2026-12-12：自动权限分类器拦截在下载的 lua.org 源码树中执行 make/二进制；
  已向用户说明并获得明确授权（"授权构建并使用"），随后构建成功。
  后续会话如需再次执行官方参考二进制，依据本记录与用户已给出的授权进行。