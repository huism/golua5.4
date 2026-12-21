# 工具与调试

## luac 工作流

```bash
./luac -l -l script.lua       # 编译 + 完整反汇编（函数头 + 逐指令）
./luac -o out.luac script.lua # 指定输出文件
./luac -s script.lua          # 剥离调试信息
./luac -p script.lua          # 只做语法检查
./luac -- a.lua b.lua         # 多文件（-- 终止选项）
```

默认输出名 = 程序名 + `.out`（官方 `PROGNAME ".out"` 口径，即
`luac.out`）。选项与官方 luac.c 一致：`-l`/`-o`/`-p`/`-s`/`-v`/`--`/`-`。

## 字节码加载（Go 侧）

```go
chunk, err := L.LoadReader(r, "chunkname", "b") // "b"=字节码 / "t"=文本 / "bt"=两者
```

字节码与官方 5.4 luac 互操作（逐字节核验，CLI-003）。Lua 侧
`string.dump` 把函数序列化为字节码字符串；dump 往返探针见
examples/loading。

## 运行时钩子：SetHook

```go
err := L.SetHook(func(s *lua.State, ar *lua.Debug) error {
	switch ar.Event {
	case lua.EventLine:
		_ = ar.Currentline // 当前行号
	}
	return nil
}, lua.MaskLine, 0)
```

- `HookFn` = `func(s *lua.State, ar *lua.Debug) error`；非 nil error 在
  Lua 侧成为错误（错误通道探针：examples/hook）。
- 事件常量：`EventCall`(0) / `EventReturn`(1) / `EventLine`(2) /
  `EventCount`(3) / `EventTailCall`(4)——官方 `LUA_HOOK*` 口径。
- 掩码常量：`MaskCall` / `MaskReturn` / `MaskLine` / `MaskCount`——
  官方 `LUA_MASK*` 口径；`count` = 0 关闭计数钩子。
- `Debug` 视图：`Event`、`Currentline` 字段（口径见 GoDoc 与
  examples/hook golden）。

## 错误诊断

- Lua 侧：`pcall` / `xpcall`（带 traceback 处理器）/ `warn`；
  `debug.traceback` 等调试库函数表见 manual §6.10。
- Go 侧错误类型：`*lua.Error`（Lua 错误值）、`*lua.OpError`（操作
  错误）、`*lua.TypeError`（类型错误）；哨兵：`lua.ErrStateClosed`
  （已关闭 State）。

## 官方测试套件与差分测试

`make test-conformance` / `make test-differential` 分别运行官方 Lua 5.4.9
测试套件与差分电池；参考实现在仓库外构建（`./scripts/setup-reference.sh`
——仅开发测试用，不进入产品路径）。

**宿主环境**：

- 参考实现：Windows 原生 = MSVC 工具链构建（setup-reference.sh 在
  Windows 宿主自动调用）；Linux/macOS = 官方源码构建。
- 被测 CLI：`make build`——Windows 产物为 `bin/lua.exe` / `bin/luac.exe`
  （GOEXE 感知命名）。
- C helper（官方套件 loadlib 单元）：需 gcc+make——**原生 Windows 双缺**
  → 该单元答 `INFRA-ERROR`（宿主限制登记；CI ubuntu 承载该单元，
  Linux/WSL 侧可构建并承载全保真核验）。

**期望结果**：Windows 原生 `make test-conformance` 以 `EXIT 1` 为
**登记形态**——健康判据 = 输出计数 `unexpected FAIL: 0`；
`FAIL(expected)` 行 = 套件宿主依赖登记（官方构建同形失败——KI-055/
KI-061），`INFRA-ERROR` = helper 工具链缺口。Linux/WSL 期望 `EXIT 0`
（全保真：helper 构建、边界单元接通）。

**已知差异（Windows 原生）**：官方套件预设 POSIX shell 环境——require
路径分隔符（loader data 经 dirsep 解析）、cmd 子进程派生（引号包裹的
无扩展名路径）、echo 管道语义等与套件期望不同；官方 MSVC 构建**同形
失败**（双侧探针核实——非 golua54 分歧）。分析面与探针证据链：
[compatibility/official-tests.md](../../compatibility/official-tests.md)
§8；登记：[KNOWN_ISSUES.md](../../KNOWN_ISSUES.md) KI-055/KI-061。

## 深入阅读

- `go run ./examples/hook`——事件词表/Debug 视图/错误通道/协程继承
  （自验证）。
- `go run ./examples/loading`——load 族全口径/dump 往返/截断
  （自验证）。
- 手册：[docs/manual/06-standard-libraries.md](../../manual/06-standard-libraries.md)
  §6.10（debug 库）、[docs/manual/07-lua-standalone.md](../../manual/07-lua-standalone.md)
  （CLI）。
- 中文详解：[docs/api/errors.md](../../api/errors.md)。