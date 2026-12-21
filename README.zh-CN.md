# golua54（中文说明）
```
本项目全部AI写代码，仅为了测试模型能力，and just fun：

环境：WINDOWS11 + RTX 5090 D v2显卡 + WSL2 Claude Code

模型：
    Strata  :  Qwen4-35B-A3B-Balanced      
    Basalt  :  Qwen4-35B-A3B-STQ-3.000bpw-16GB.basalt
上下文都设置为256K，中途切换过模型和运行框架，Basalt是速度更快（~420tok/s)。
中间中断过开发，仅输入提示词：继续开发，直到全部完成。或者 claude --continue

提示词是用ChatGPT 6.3 Astra生成，具体可参见 [主提示词claude_go_lua5.4.md](./claude_go_lua5.4.md)

提供给ChatGPT的提示词：`给我一份完整提示词： 用Go完成lua 5.4复刻实现。包含工程开发的所必须要求： git, 测试用例，文档等。`
```

用**纯 Go** 从零实现的 **Lua 5.4**：无 CGO、无内嵌 C、运行时不依赖任何现存
Lua 解释器。

> **状态：功能完整；最终验收进行中（Phase 12）。** Phase 0–11（词法 →
> 语法 → VM → GC → 标准库 → API/CLI → 字节码互操作 → 兼容性）全 DONE
> 并签核；发布批（profiling、验收审计、文档/API 终审、构建验证、RC、
> 最终验收）进行中。验收完成前不宣称发布、不宣称可用于生产。真实、
> 有证据的状态请见 [docs/ROADMAP.md](docs/ROADMAP.md) 与
> [docs/PROGRESS.md](docs/PROGRESS.md)。
> 实现手册（参照官方 Lua 5.4 文档结构整理）：
> [docs/manual/](docs/manual/)。

## 目标

- 可运行、可维护、可扩展、可嵌入的 Lua 5.4 完整实现：Lexer、Parser、AST、
  语义分析、Compiler、Lua 5.4 字节码、寄存器 VM、Runtime、
  Value/Table/Metatable/Closure/Upvalue/Coroutine/GC、全部标准库、
  Go 嵌入 SDK、`lua`/`luac` CLI、REPL、调试能力、测试、文档与自动化发布。
- 兼容目标：源码、语言语义、标准库、字节码、CLI 与调试语义。
  基准版本：**Lua 5.4.9**（已在 lua.org 核实，见
  [docs/compatibility/upstream.md](docs/compatibility/upstream.md)）。
- 纯 Go、`CGO_ENABLED=0`、不使用 `unsafe`（除非经 ADR 评估批准）。
  六个目标平台：Linux/macOS/Windows × amd64/arm64。

## 明确边界

- **不追求 Lua C ABI 二进制兼容。** 原生 C 动态扩展加载是明确边界：
  返回明确错误，绝不伪造成功。
- Go 原生嵌入不要求 C ABI；提供高层 Go API + 低层 Stack API。
- 「禁用几个库」不等于完整沙箱；可选的资源限制与能力裁剪模式
  （SEC-001/002/003，含 CLI `--sandbox` 选项）单独文档化
  （[SECURITY.md](SECURITY.md)、
  [docs/adr/ADR-0010](docs/adr/ADR-0010-security-resource-limits.md)）。

## 安装

需要 Go ≥ 1.25（见 `go.mod`）。

```bash
git clone <this repo> && cd lua-go
CGO_ENABLED=0 go build ./cmd/lua ./cmd/luac
```

## 快速开始

嵌入 API 已实现（GoDoc 总览：`lua/doc.go`；指南：[docs/api/](docs/api/)）。
下方代码已在当前树上实测可运行：

```go
L := lua.NewState()
defer L.Close()
if err := L.OpenLibs(); err != nil {
    log.Fatal(err)
}
if err := L.DoString(`function add(a,b) return a+b end`); err != nil {
    log.Fatal(err)
}
result, err := L.Call("add", lua.Int(10), lua.Int(20))
if err != nil { log.Fatal(err) }
fmt.Println(result[0].Int()) // 30
```

可运行走查见 [examples/](examples/)：embedding、native_function、
userdata、coroutine、sandbox、limits、context、hook、loading（每族
CI go run 验证）。

CLI（官方兼容）：`lua script.lua`、`lua -e 'print(1+1)'`、`lua -i` 进入
REPL（TTY 下裸 `lua` 同）；`luac -l -l script.lua` 编译并反汇编。
golua54 扩展 `--sandbox` 安装 curated 严格姿态
（[SECURITY.md](SECURITY.md)）。

## 文档

- **用户指南**（Go 文档风格，任务导向）：[中文](docs/guide/zh-CN/) ·
  [English](docs/guide/en/)——入门、嵌入解释器、Go ↔ Lua 交互、协程、
  资源限制与安全、工具与调试。
- **实现手册**（参照官方 Lua 5.4 文档结构整理，九章；英文译本
  [en/](docs/manual/en/)）：[docs/manual/](docs/manual/)
- **Go 嵌入 API 指南**（五文档；英文译本 [en/](docs/api/en/)）：
  [docs/api/](docs/api/)
- **可运行示例**（九族，CI 自验证）：[examples/](examples/)
- **兼容矩阵与已知问题**：[docs/compatibility/](docs/compatibility/README.md)、
  [docs/KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md)

## 测试

```bash
go test ./...                                  # 单元/集成/回归
go test -race ./...                            # race（工具链允许 CGO）
go test -coverprofile=coverage.out ./...       # 覆盖率（目标见 CLAUDE.md §7）
make test-conformance test-differential        # 官方套件 + 差分测试
```

差分与一致性测试使用在仓库外构建的官方 Lua 5.4.9 参考实现（仅开发测试用）：
`./scripts/setup-reference.sh`。

Windows 原生 conformance 为登记形态：`EXIT 1` 且 `unexpected FAIL: 0` 为
健康判据（套件宿主依赖登记 KI-055/KI-061——官方构建同形失败；helper 单元需
gcc/make，CI ubuntu 承载）——环境/使用/差异详见
[guide/tools-debugging.md](docs/guide/zh-CN/tools-debugging.md) «官方测试套件与差分测试»。

## 性能

已测量（每条记录注明 Go 版本、OS、CPU 与确切命令；不在未经验证的
情况下承诺官方 C 的性能水平）：

- 受限开销回归带 + 4×4 benchmark 矩阵（默认 / SEC-001 / SEC-002 /
  SEC-003 × fib/loop/table/strwork）：
  [docs/compatibility/security.md](docs/compatibility/security.md)
  «性能记录»（FIN-001，count=3）。
- 代表性负载 CPU/alloc 画像（pprof 归因）：
  [docs/development/profiling.md](docs/development/profiling.md)（FIN-002）。

运行：`go test ./tests/benchmark -bench . -benchmem`。

## 当前限制

- 语言、标准库、字节码互操作与 API/CLI 已完整；一致性/差分电池对照
  官方 Lua 5.4.9 运行。登记偏差见 [docs/KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md)
  与 [docs/compatibility/](docs/compatibility/)。
- 不支持 C 扩展加载（设计边界——明确登记错误，绝不伪造）。资源限制
  与能力裁剪是进程内防御，不是隔离（[SECURITY.md](SECURITY.md)）。
- 未闭合的工程门项（如覆盖率门缺口 VM-011）在
  [docs/TASKS.md](docs/TASKS.md) 追踪；最终验收（FIN-007）闭合或按
  登记偏差记录。

## 许可证

MIT — 见 [LICENSE](LICENSE)。上游 Lua 参考资料 (C) 1994-2026 Lua.org,
PUC-Rio，Lua 许可证；见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

英文文档见 [README.md](README.md)。