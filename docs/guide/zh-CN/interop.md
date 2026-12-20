# Go ↔ Lua 交互

## Value 体系

Lua ↔ Go 边界传递 `lua.Value`——显式 tagged 值
（nil/bool/int64/float64/*Object，无 unsafe，见 ADR-0002）。

构造（Go → Lua）：

```go
lua.Nil()
lua.Bool(true)
lua.Int(42)      // int64
lua.Float(3.14)  // float64
lua.Str("text")  // string
```

读取与类型检查（Lua → Go）：

```go
v.Type()      // lua.Type 常量；v.TypeName() 为官方 type() 口径字符串
v.Int()       // int64（number→整数转换按 Lua 5.4 口径）
v.Float()     // float64
v.Str()       // string
v.Bool()
v.Userdata()  // (any, bool)——payload 取回
// 类型检查：v.IsNil() / IsBoolean() / IsInteger() / IsNumber() / IsString() /
//          IsTable() / IsFunction() / IsUserData() / IsThread() /
//          IsTrue() / IsFalse()
```

State 栈侧另有同口径检查（`L.IsString(i)` 等，官方 `lua_is*` 镜像）与
类型查询（`L.Type(i)`）；栈 API：`Push`/`Get`/`Set`/`Insert`/`Remove`/
`Pop`/`Top`/`SetTop`。

## 从 Lua 调 Go：原生函数

```go
err := L.Register("double", func(st *lua.State, args ...lua.Value) ([]lua.Value, error) {
	return []lua.Value{lua.Int(args[0].Int() * 2)}, nil
})
```

签名（`GoFunc`）：`func(s *lua.State, args ...lua.Value) ([]lua.Value, error)`
——参数以 `Value` 切片传入；返回切片即 Lua 返回值；非 nil error 在
Lua 侧成为 Lua error（可被 pcall 捕获，见 manual §2.3）。

`NewFunction(fn)` 把 `GoFunc` 包装为一等函数 Value（可存入表、作为
返回值传递）；`Register(name, fn)` 直接写入全局。

## 从 Go 调 Lua

```go
result, err := L.Call("add", lua.Int(1), lua.Int(2)) // 命名函数
result, err = L.PCall(chunk, lua.Int(1))              // 函数值（保护调用）
```

`Call`/`PCall` 返回 `[]Value`——**全部**返回值；Lua 侧需要调整个数时
用 `select("#", ...)` / `table.pack`（官方口径，manual §3.4.12）。

## 全局变量

```go
err := L.Sets("answer", lua.Int(42))
v, err := L.Gets("answer")
```

## Userdata：Go 结构进 Lua

```go
ud, err := L.NewUserdata(myStruct) // 任意 Go 值作 payload
err = L.SetMetatable(ud, mt)       // mt 为表或函数值
mt := L.GetMetatable(ud)
```

- payload 往返同一性：`v.Userdata()` 取回同一 Go 值（examples/userdata
  探针）。
- 元方法口径（`__index`/`__gc` 等）：manual §2.4；文件对象方法族：
  manual §6.9。
- 长期持有 Lua 值：`L.Registry()` / `L.Ref(v)` / `L.GetRef(ref)` /
  `L.Unref(ref)`（注册表口径，句柄类型 `RegistryRef`）。

## 表（登记边界）

公开导出面**不提供**表字段级读写方法（`GetIndexed`/`SetIndexed` 为
内部接缝）。登记口径：Lua 表由 Lua 侧代码操作；宿主需要传递结构化
数据时用 userdata 包装 Go 结构。表面登记明细见
[docs/compatibility/embedding.md](../../compatibility/embedding.md)。

## 深入阅读

- `go run ./examples/native_function`——Register/NewFunction/多返回值/
  变参/错误通道（自验证）。
- `go run ./examples/userdata`——payload 往返/元表/同一性/登记拒绝
  （自验证）。
- 中文详解：[docs/api/values.md](../../api/values.md)、
  [docs/api/calling.md](../../api/calling.md)。
- 手册：[docs/manual/02-basic-concepts.md](../../manual/02-basic-concepts.md)
  （Value/Table/元表）。