# 协程

## Lua 侧

标准库 `coroutine` 提供八个函数（官方 lcorolib 口径）：
`create` / `resume` / `yield` / `status` / `running` / `wrap` /
`isyieldable` / `close`。概念见 manual §2.6，函数表见 §6.2。

## Go 侧

协程句柄同样是 `*State`——与主线程同一类型：

```go
co, err := L.CreateThread(body) // body = 函数 Value；返回协程句柄

vals, status, err := L.Resume(co, lua.Int(41)) // 驱动执行
// status 为 ThreadStatus（官方 lua.h 镜像）：
//   StatusOK(0)      跑完
//   StatusYield(1)   被 yield 挂起
//   StatusErrRun(2)  运行错误 / StatusErrSyntax(3) 语法错误 /
//   StatusErrMem(4)  内存错误 / StatusErrErr(5) 错误对象
// vals：跑完时 = 返回值；挂起时 = 协程 yield 出的值

err = L.CloseThread(co) // 关闭句柄（登记差异：官方 use-after-close
                        // 未定义，golua54 返回明确错误）
```

Yield（只在协程内合法）：

```go
ok := L.IsYieldable()      // 主线程 = false
err := L.Yield(lua.Int(1)) // 主线程上调用 → 官方 "attempt to yield
                           // from outside a coroutine" 错误（包装为 *Error）
```

**GoFunc yield 契约**：`Yield` 返回的 error 就是挂起信号本身——必须
从 GoFunc 原样返回（`return nil, err`），运行时的 yield 机制才能完成
挂起；吞掉它会把挂起变成普通返回。`Yield(args...)` yield 出的值成为
**resume 方的 Resume 结果**；下一次 Resume 的参数成为这次 yield 调用的
返回值（口径来源：`lua/coroutine.go` 注释与 examples/coroutine golden
探针）。

## 限制与取消

- `MaxCoroutines` 预算门控**创建**（不门控循环 resume）——见
  [safety.md](safety.md)。
- ctx 取消传播到协程（`WithContext` 组合口径，examples/context 探针）。
- 指令/内存预算按组共享（协程与主线程同组口径）。

## 深入阅读

- `go run ./examples/coroutine`——栈锚定、Reference 锚定、StatusYield
  口径、GoFunc yield 契约（自验证）。
- 中文详解：[docs/api/calling.md](../../api/calling.md)。
- 手册：[docs/manual/02-basic-concepts.md](../../manual/02-basic-concepts.md)
  §2.6、[docs/manual/06-standard-libraries.md](../../manual/06-standard-libraries.md)
  §6.2。