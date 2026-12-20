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

## 深入阅读

- `go run ./examples/hook`——事件词表/Debug 视图/错误通道/协程继承
  （自验证）。
- `go run ./examples/loading`——load 族全口径/dump 往返/截断
  （自验证）。
- 手册：[docs/manual/06-standard-libraries.md](../../manual/06-standard-libraries.md)
  §6.10（debug 库）、[docs/manual/07-lua-standalone.md](../../manual/07-lua-standalone.md)
  （CLI）。
- 中文详解：[docs/api/errors.md](../../api/errors.md)。