# CLAUDE.md — golua54 长期工程规则

本文件保存**长期规则**（目标、基准、架构、命令、流程、禁止行为）。
动态进度一律写入 `docs/PROGRESS.md`，任务状态一律写入 `docs/TASKS.md`，
不得在本文件中无限扩大内容。新会话恢复流程见下文「会话恢复」。

## 1. 项目目标与基准

- 目标：用**纯 Go**（CGO_ENABLED=0）从零实现可运行、可维护、可扩展、可嵌入的
  **Lua 5.4** 实现 `golua54`。不是教学解释器，不是语言子集。
- 语言基准：**Lua 5.4.9**（已核实存在于 lua.org 官方 FTP，核验记录见
  `docs/compatibility/upstream.md`）。参考优先级：官方手册 > 固定版本官方源码 >
  官方测试套件 > 官方缺陷记录。
- 禁止混入 Lua 5.1/5.2/5.3/5.5 或 LuaJIT 特性；逐特性维护兼容矩阵
  （`docs/compatibility/`）。
- 明确边界：不追求 Lua C ABI 二进制兼容；原生 C 动态扩展加载是明确边界，
  必须返回明确错误，不得伪造成功。
- 禁止：unsafe（除非经评估批准并记录 ADR）、依赖 Go runtime 私有接口、
  复制大量第三方实现、硬编码测试、伪实现、伪造结果。

## 2. 架构（概要，详见 docs/architecture/ 与 docs/adr/）

```text
Source -> Lexer -> Tokens -> Parser -> AST -> Semantic Analysis
       -> Compiler -> Lua 5.4 Bytecode -> Register VM -> Runtime
       -> Standard Libraries / Go Host API
```

- 寄存器 VM（非 tree-walking），显式 Call Frame，Lua 5.4 opcode 集。
- Value：显式 tagged 结构（nil/bool/int64/float64/*Object），无 unsafe。见 ADR-0002。
- Table：array+hash 混合；Go map 仅作组成部分。见 ADR-0003。
- 协程：显式 VM 状态挂起/恢复。见 ADR-0005。
- GC：Lua 层可达性追踪 + mark/sweep，Go GC 负责物理回收。见 ADR-0004。
- 错误：Lua error 值 + 保护调用边界；panic/recover 不作为全部错误语义。见 ADR-0008。

## 3. 目录约定

```text
cmd/{lua,luac}/        CLI 入口
lua/                   公开嵌入 API（state/api/options/errors）
internal/              实现细节（token/lexer/parser/ast/semantic/compiler/
                       bytecode/loader/vm/runtime/value/table/gc/pattern/
                       platform/stdlib/*）
tests/                 integration/conformance/differential/regression/
                       fuzz/benchmark/harness
testdata/              lexer/bytecode/scripts
examples/              embedding/native_function/userdata/coroutine/
                       sandbox/hook/limits/loading/context
docs/                  architecture/adr/specifications/development/api/
                       compatibility/guide/manual/reviews + ROADMAP/TASKS/
                       PROGRESS/KNOWN_ISSUES
scripts/               辅助脚本（含官方参考实现构建）
.github/workflows/     ci/benchmark/release
```

避免循环依赖、过度抽象、巨型对象、全局可变状态。

## 4. 常用命令

```bash
go build ./...                          # 构建
go test ./...                           # 全部测试
go test -race ./...                     # race（允许测试用 CGO）
go vet ./...                            # 静态检查
gofmt -l .                              # 格式检查（应为空）
CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac   # 纯 Go CLI 构建
go test -coverprofile=coverage.out ./... && go tool cover -func=coverage.out
make help                               # 全部 Make 目标
```

官方参考实现（差分/一致性测试用，位于仓库外 `~/code/lua-ref/`）：
见 `scripts/setup-reference.sh` 与 `docs/compatibility/upstream.md`。

## 5. Git 规则

- Conventional Commits：`feat|fix|test|docs|refactor|perf|chore|build|ci`，
  例：`feat(lexer): implement hexadecimal numerals`。
- 小粒度提交；每提交可构建可测试；每修复附回归测试。
- 不提交临时文件/构建产物/密钥；不伪造作者；不改全局配置。
- 未经授权不得：远程推送、force push、reset --hard、clean -fd、改历史、
  删除分支、丢弃用户改动。
- 分支：main 稳定；功能 feat/*、缺陷 fix/*、发布 release/*（按当前授权）。

## 6. 开发流程（每个任务）

查规范 -> 验证官方行为 -> 编写可暴露缺陷的测试 -> 实现 -> 运行 -> 修复 ->
重构 -> 文档 -> Git commit。

Definition of Done：实际实现、构建、单元/必要集成/差分/回归通过、格式和 vet、
无新增已知重大缺陷、文档与兼容矩阵/任务/进度更新、Git commit。
未满足则标记 IN_PROGRESS 或 BLOCKED，不得标记 DONE。

禁止：删除失败测试、放宽断言、篡改官方用例、按测试名称特殊判断、固定输出、
伪造覆盖率、把未实现功能标记完成。未实现功能必须明确报错并登记 TASKS。

## 7. 测试与覆盖率目标

- 单元（table-driven/subtest/golden/property/regression）、集成（端到端）、
  官方一致性（保留上游原始测试，区分 PASS/FAIL/SKIP/UNSUPPORTED/INFRA ERROR）、
  差分（与官方 5.4.9 比较 stdout/stderr/exit code/错误类别）、Fuzz、Race。
- 覆盖率目标：全局 ≥85%；Lexer/Parser ≥95%；Compiler/VM ≥90%；
  Value/Table/GC ≥90%；标准库 ≥85%。未达标登记任务。

## 8. 文档规则

- 代码标识符、GoDoc、代码注释用英文；README 中英双版；
  架构/进度/指南优先中文，保留英文术语。
- TASKS.md 任务唯一 ID（LEX-001、PAR-001、VM-001、GC-001…），
  状态 TODO/IN_PROGRESS/BLOCKED/DONE。
- ADR 覆盖至少：VM、Value、Table、GC、Coroutine、API、Bytecode、错误、
  平台、安全十项（docs/adr/）。
- 每个有意义任务/里程碑输出开发报告（见主提示词 §34 格式）；
  未运行 NOT RUN、未测量 NOT MEASURED、未验证 UNVERIFIED，不编造数字。

## 9. 会话恢复

新会话开始时：

1. 读本文件、`docs/ROADMAP.md`、`docs/TASKS.md`、`docs/PROGRESS.md`、
   `docs/KNOWN_ISSUES.md` 及相关 ADR/兼容矩阵。
2. `git status` + 最近十条 commit，确认代码与测试状态。
3. 运行 `go build ./... && go test ./...` 确认基线。
4. 恢复 PROGRESS.md 中 «Next Action»，不重复初始化、不重做已验证任务、
   不把未验证的口头结论视为完成。

阶段结束、上下文不足、重大阻塞前，必须按主提示词 §31 格式把完整状态
写入 `docs/PROGRESS.md`。

## 10. 禁止行为清单（摘要）

伪实现、现成解释器运行时、CGO 绕过、硬编码、忽略语义、混入其他版本、
大量遗留 TODO、仅正常路径、忽略错误/生命周期/协程/字节码/平台/测试/Git/文档、
伪造结果、删除失败测试、降低验收、破坏性操作、擅自推送发布、提前宣称兼容、
为上下文或周期缩减范围。困难应分析、设计、测试、记录而非静默跳过。