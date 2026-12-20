# 嵌入解释器

> 前提：[getting-started.md](getting-started.md)（构建与第一个程序）。

## State 生命周期

`lua.NewState(opts...)` 构造一个独立的解释器状态；`Close()` 释放资源且
**幂等**。Close 之后，变更类操作一律返回 `lua.ErrStateClosed` 错误
（登记契约，见 `lua/doc.go` 与 examples/embedding 的 post-close 探针）。

构造选项（全部经 `lua.WithXxx` 传入）：

| 选项 | 用途 | 默认 |
|---|---|---|
| `WithStdin(io.Reader)` | 标准输入（io.read 等） | 进程标准输入 |
| `WithStdout(io.Writer)` | 标准输出（print 等） | 进程标准输出 |
| `WithStderr(io.Writer)` | 标准错误（warn、错误输出） | 进程标准错误 |
| `WithContext(ctx)` | 取消/截止通道（见 [safety.md](safety.md)） | 无 |
| `WithLimits(Limits)` | 资源预算（见 [safety.md](safety.md)） | 全关 |
| `WithCapabilities(Capabilities)` | 能力裁剪（见 [safety.md](safety.md)） | 全开 |

## 打开标准库

```go
L.OpenLibs()                    // 全部十个标准库
L.OpenLibs("base", "table")     // 按名开子集
L.OpenBaseLibs()                // 仅 base 库（_G 集；等价 OpenLibs("_G")）
```

需要 string/table/math 等的脚本必须走选择性（或全量）形式——
`OpenBaseLibs` 单独使用时只有 base 函数。十库函数表见
[manual §6](../../manual/06-standard-libraries.md)。

## 执行代码

三层入口（高 → 低）：

```go
// 1. 直接跑源码串/文件（只报 error，无返回值）
err := L.DoString(`print("hello")`)
err  = L.DoFile("script.lua")

// 2. 调用命名全局函数，拿全部返回值
result, err := L.Call("add", lua.Int(10), lua.Int(20)) // result = 全部返回值

// 3. 保护调用：Lua error 不以 panic 泄漏，转成 error 交还
chunk, err := L.LoadString(`error("boom")`)
result, err = L.PCall(chunk) // err 携带 Lua 错误值
```

加载（编译为可调用 Value，暂不执行）：

```go
chunk, err := L.LoadString(src)               // 源码串
chunk, err = L.LoadFile("script.lua")         // 文件
chunk, err = L.LoadReader(r, "chunkname", "b") // reader；mode："b"=字节码 /
                                               // "t"=文本 / "bt"=两者；
                                               // ModeDefault 常量=官方默认
```

## 并发模型

- **一个 goroutine 一个 State**：单个 `*State` 非并发安全；跨 goroutine
  共享需要自行同步。
- **多 State 相互独立**：不同 State 可并行运行（examples/embedding
  并行探针）。
- **取消通道**：`WithContext` 使 ctx 取消/截止中止运行中的求值
  （见 [safety.md](safety.md)）。

## 深入阅读

- 可运行示例：`go run ./examples/embedding`（自验证探针：生命周期、
  执行入口、栈 API、错误边界、并行多 State、post-close 契约）。
- GoDoc：`lua/doc.go`（包总览）与 `lua/` 各文件注释。
- 中文 API 详解：[docs/api/](../../api/README.md)
  （state/values/calling/limits/errors 五文档）。
- 实现手册：[docs/manual/04-api.md](../../manual/04-api.md)
  （官方 API 章 ↔ Go 镜像）。