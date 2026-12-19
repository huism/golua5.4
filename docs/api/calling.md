# Go ↔ Lua 双向调用

> 嵌入 API 指南之三。口径基准：ADR-0006 R2（执行面/元方法口径/load-phase
> 金板/errfunc 口径）与 R3（协程/引用/Userdata/Hook）。可运行示例：
> `examples/native_function`、`examples/userdata`、`examples/coroutine`。

## Go → Lua：执行入口

```go
s.DoString(src)                  // 编译+运行，丢弃结果（登记偏差 R2 第 6 条）
s.DoFile(name)                   // 文件入口（errfile 官方词表，R2 第 8 条）
chunk, err := s.LoadString(src)  // 仅编译；chunk 为函数 Value
s.LoadFile(name) / s.LoadReader(r, chunkname, mode)
vals, err := s.Call(name, args...)          // 按全局名调用
vals, err := s.PCall(fnValue, args...)      // 保护调用（结果入 []Value）
```

- **多返回值**：`Call/PCall` 的结果为 `[]Value`（LUA_MULTRET 口径收集
  全部）；`DoString` 丢弃结果（官方留 MULTRET 区于栈——Go 宿主脚本
  运行入口无 stray 栈之用，登记偏差）。
- **chunkname 约定**（R2 第 5 条金板）："=name" 渲染裸名、"@file" 渲染
  裸路径、plain source 渲染 `[string ...]` 形；LUA_IDSIZE 45 字符截断；
  mode 失配词表无装饰；执行期装饰携帧链快照，load-phase Traceback 为空。
- **宿主边界 errfunc 口径**（R2 第 4 条）：protectedCall 为 ef=0 形——
  保护区间内"无 handler"、其后恢复；嵌套宿主 PCall 内的 raise 不触发
  外层 xpcall handler。

## 全局交换（元方法感知口径，R2 第 1 条）

```go
s.Sets("name", lua.Str("v"))   // 未命中写触发 __newindex；命中写为 raw 覆盖
v, err := s.Gets("name")       // 命中读为 raw（__index 不触发）；未命中读触发 __index
```

路由元方法感知的 GetIndexed/SetIndexed seam（auxgetstr lapi.c:639-653 /
auxsetstr lapi.c:829-844）。每个宿主操作受保护：__index/__newindex
raise 以 *Error 原样返回且帧状态恢复。

## Lua → Go：GoFunc 契约

```go
type GoFunc func(s *State, args ...Value) ([]Value, error)
s.Register("name", fn)          // 注册为全局函数
v, err := s.NewFunction(fn)     // 独立函数值（同一 wrapper，R3 第 10 条）
```

`args` 为帧相对参数计数（vararg 友好）；结果成为调用的返回值。错误
通道（library.go GoFunc 文档逐条）：

| GoFunc 返回 | Lua 侧效果 |
|---|---|
| `nil` error | 成功，len(results) 个返回值 |
| `s.Yield(...)` 返回的挂起信号 | **原样转发**——Resume 边界分类为挂起（吞掉会把挂起变成正常返回） |
| error 链携带 runtime Lua error（含嵌套边界返回的 `*Error`——Unwrap 暴露对象） | Lua error **对象原样传播**（table error 值往返不变） |
| 其余 error | Lua error 值 `Str(err.Error())`——脚本可捕获（pcall/xpcall），与 panic 路径同通道 |

**Go panic 永不穿透**：外层保护边界 recover 并转换为 Lua error（携
panic 摘要，渲染形 `internal error: <summary>`，ADR-0008 (b)），traceback
快照在展开点捕获。

## 低层栈交换

`Push/Pop/Top/Get/Set/Insert/Remove/SetTop` + `Type/Is*` + `Check*`
族——索引口径与 close-aware 语义见 [state.md](state.md)。Get 为 peek；
组合 `Get(i)` + `Push(v)` 达成官方 lua_get 副本模式。

## Userdata

```go
ud, err := s.NewUserdata(payload any)   // 官方 lua_newuserdatauv 口径（nuvalue=0）
p, ok := ud.Userdata()                  // payload 往返；light userdata = (nil, false)
s.SetMetatable(ud, mtTableValue)        // 官方 lua_setmetatable 口径
mt := s.GetMetatable(ud)                // Nil 表示无
```

- payload 为 **Go 所有**：GC 不追踪其内部（官方 udata 仅携不透明块）。
- 对象创建即链入组（官方分配口径）——未引用即可回收，`__gc` 经
  metatable 注册（checkfinalizer 臂）；触发归收集器（无公开 GC 步进；
  Close 不运行 __gc——官方 lua_close 同）。
- Lua 侧 `setmetatable` builtin 仅收 table（官方口径）；userdata 的
  metatable 走 C API 面（此处 SetMetatable）。
- 登记拒绝（大声，不伪造）：非 table metatable → `*TypeError`
  "table expected"；table/userdata/string 之外的目标 kind → 明确
  "type-global metatables are unimplemented" 报告（官方 G->mt[ttype]
  槽位除 string 外未实现，R3 第 8 条）。

## Registry / Reference（R3 第 7 条，lauxlib.c:663-713 逐字）

```go
ref, err := s.Ref(v)     // nil → RefNil(-1)；其余空闲链/新槽口径
back := s.GetRef(ref)    // RAW：已释放引用读回 Unref 留下的 stale 值（官方不置 nil）
s.Unref(ref)             // 槽回空闲链；sentinel（ref<0）无操作
```

`Registry()` 交回 registry 表 Value——公开面交 Reference 而非裸槽位。
**Close 后使用 → `ErrStateClosed`**（Decision「Close 后 Ref 失效并明确
报错」）。锚定纪律：Go 句柄对 Lua 层收集器不可见——宿主持有协程/对象
须用 Reference 或栈锚（examples/coroutine 的 Ref/GetRef 探针）。

## 协程句柄（R3 第 1-4 条）

```go
co, err := s.CreateThread(bodyFunctionValue)  // 官方 lua_newthread 栈锚：thread 值压入创建者栈，用毕弹出
vals, st, err := s.Resume(co, args...)        // st ∈ StatusOK/StatusYield/StatusErrRun/...
err = co.Yield(args...)                       // 协程体内（native 视图）挂起；返回挂起信号原样转发
s.CloseThread(co)                             // 官方状态开关：dead/suspended → nil；running → 官方拒绝词表
```

- Resume 参数直落 co.L 栈（fresh：body 之下；yield 后：空参数区之上——
  与官方 xmove 落点等价）。GoFunc 挂起后下一次 Resume 的参数**完成该
  帧**（c-resume2 形，examples/coroutine 钉板）。
- 状态词汇 = 官方枚举值（StatusOK=0 … StatusErrErr=5）。
- Go 级失败在 resumed body 内**原样透传、不做 dead marking**（官方
  longjmp 通道无 Go-error 形态——诊断不得杀死线程）。
- 死亡协程再 Resume：`StatusErrRun` + `*Error` 携官方
  "cannot resume dead coroutine" 对象。
- 空闲句柄 Yield：显式 Go 错误（官方 UB，登记防 base 哨兵损坏）；
  主线程 Yield：官方 "attempt to yield from outside a coroutine" 词表。

## Hook

```go
s.SetHook(func(st *State, ar *Debug) error { ... }, lua.MaskLine, 0)
```

事件/掩码常量 = 官方枚举值（EventCall/Return/Line/Count/TailCall、
MaskCall/Return/Line/Count）；nil 函数 = 关闭 hook；hook 错误经 GoFunc
契约；State 参数 = 运行中线程视图；hook 内自关可用（R3 第 9 条）。