# golua54（中文说明）

用**纯 Go** 从零实现的 **Lua 5.4**：无 CGO、无内嵌 C、运行时不依赖任何现存
Lua 解释器。

> **状态：早期开发（Phase 0/1）。** 工程骨架、工程规范与上游核验已完成，
> Lexer 正在开发。尚无可用于生产的版本。真实、有证据的状态请见
> [docs/ROADMAP.md](docs/ROADMAP.md) 与 [docs/PROGRESS.md](docs/PROGRESS.md)。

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

## 快速开始（规划中的 API，尚不可用）

```go
L := lua.NewState()
defer L.Close()
L.OpenLibs()
if err := L.DoString(`function add(a,b) return a+b end`); err != nil {
    log.Fatal(err)
}
result, err := L.Call("add", 10, 20)
if err != nil { log.Fatal(err) }
fmt.Println(result) // 30
```

CLI（规划中）：`lua script.lua`、`lua -e 'print(1+1)'`、`lua -i` 进入 REPL；
`luac -l -l script.lua` 编译并反汇编。

## 测试

```bash
go test ./...                                  # 单元/集成/回归
go test -race ./...                            # race（工具链允许 CGO）
go test -coverprofile=coverage.out ./...       # 覆盖率（目标见 CLAUDE.md §7）
make test-conformance test-differential        # 官方套件 + 差分测试
```

差分与一致性测试使用在仓库外构建的官方 Lua 5.4.9 参考实现（仅开发测试用）：
`./scripts/setup-reference.sh`。

## 性能

NOT MEASURED（尚未测量）。Benchmark 随 VM 阶段落地；结果将记录 Go 版本、
OS、CPU 与脚本，不会在未经验证的情况下承诺官方 C 的性能水平。

## 当前限制

- 早期阶段：语言大部分尚未实现。未实现功能会明确报错，并在
  [docs/TASKS.md](docs/TASKS.md) 中登记。
- 不支持 C 扩展加载（设计边界）。见 [docs/KNOWN_ISSUES.md](docs/KNOWN_ISSUES.md)。

## 许可证

MIT — 见 [LICENSE](LICENSE)。上游 Lua 参考资料 (C) 1994-2026 Lua.org,
PUC-Rio，Lua 许可证；见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。