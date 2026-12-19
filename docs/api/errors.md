# 错误模型：类型、traceback、panic 边界

> 嵌入 API 指南之五。口径基准：ADR-0008（错误处理）、ADR-0006 R1 第 1/3
> 条与 R2 第 3-8 条。所有可失败 API 返回 error——官方 longjmp 通道成为
> Go error；**panic 不作为全部错误语义**。

## 宿主错误类型族（lua 包）

| 类型 | 来源 | 形态 |
|---|---|---|
| `ErrStateClosed` | 关闭后使用（变更类操作/Ref/Resume 等） | 哨兵 error；`errors.Is` 判定 |
| `OpError` | 栈操作参数越界（索引 0/越界、无效新栈顶等） | 结构体（官方 api_check 臂的宿主报告形） |
| `TypeError` | Check* 族与入口类型校验 | `{Index, Msg}`——Msg 为官方消息体逐字（"X expected, got Y" 词表），`"lua: index N: "` 前缀替代官方 "bad argument #N to 'func'" 包装（R1 第 3 条：宿主级调用无 C 函数上下文可名） |
| `*Error` | 求值中 surfacing 的 **Lua error 值** | `{Value, Traceback}` + `Unwrap` |

## *Error：Lua 错误对象

```go
err := s.DoString(`error({code = 42})`)
var le *lua.Error
if errors.As(err, &le) {
    le.Value        // 原对象（string/table/thread 任意值——table 往返不变）
    le.Error()      // string 对象逐字渲染；其余报类型名 "error object of type X"
    le.Traceback    // 错误点帧链快照（debug.traceback 口径，level 0，无消息前缀）
}
```

- **装饰口径**（官方规则）：执行期错误消息携 chunk:line 装饰（addInfo
  经帧状态）；load-phase 错误 Traceback 为空（R2 第 5/7 条）。
- **Traceback 捕获时机**（R2 第 7 条）：error-return 路径（帧完整）或
  Go panic 展开期间；被失败 `__close` 替换的对象不再匹配捕获的 raise →
  Traceback 留空（官方替换规则，ldo.c:954-972）。
- **展示是宿主策略**：官方 CLI 的 msghandler（lua.c:161-170）把
  traceback 与消息并排渲染——`Error()` 本身不附 traceback。
- **Unwrap 链**：暴露底层 runtime error，`errors.As`/`errors.Is` 可经链
  分类（nil 守卫防 typed-nil 陷阱）。

## GoFunc / 边界的错误通道映射（R2 第 3 条）

注册函数经官方 lua_error 口径 raise（luaG_errormsg——errfunc 机制在
raise site 运行，xpcall handler 收到其单结果替代对象）：

- GoFunc 返回的**普通 error** → Lua error 值 `Str(err.Error())`——脚本
  可捕获（pcall/xpcall），与 panic 路径同通道；
- error 链携带 runtime Lua error（含嵌套 `*Error`）→ **对象原样传播**；
- 挂起信号（Yield）→ 原样转发，Resume 边界分类；
- **Go panic** → 保护边界 recover，转换为携 panic 摘要的 Lua error
  （渲染形 `internal error: <summary>`，ADR-0008 (b)），traceback 快照
  于展开点捕获——**永不穿透 API 面**。

## 取消与预算的 cause 通道（ADR-0010）

- `WithContext` 取消：运行错误经 `Unwrap` 使 `errors.Is(err,
  context.Canceled)` 贯穿公开边界（组共享中断单元，R3 第 6 条）。
- 预算耗尽：类型化 `*runtime.BudgetError{Kind, Limit}` 经 cause 通道
  （errors.As 达 kind 与上限值）；**表增长通道仅消息**（登记偏差——
  rawSet 边界丢类型化 cause）。
- 能力裁剪：类型化 `*runtime.CapabilityError{Kind, Name}` 同通道；
  Lua 可见消息按官方装饰分支（native C 帧取调用方 Lua 帧行，
  luaL_where(1) 口径；无帧状态裸形）。

## 协程错误口径（R3 第 2-4 条）

- Resume 内 Go 级失败：**原样透传、不做 dead marking**（官方无
  Go-error 通道——诊断不得杀死线程）；runtime error 恢复栈顶后以
  *Error 携带。
- 死亡协程再 Resume：`StatusErrRun` + `*Error` 携官方 "cannot resume
  dead coroutine" 对象。
- CloseThread 关闭通道失败：官方 false+xmove 臂映射为携对象的 *Error
  （runtime error 为 Go 级 cause，errors.Is/As 贯穿）；Go 级失败原样
  透传（登记偏差：官方无此通道）。

## 不变量

- 任何 API 路径不因 Lua 错误 panic（保护边界转换）；
- 关闭后操作返回确定值（ErrStateClosed / 空栈语义），不读过期数据；
- 未实现功能**明确报错**，不静默、不伪造成功（CLAUDE.md §6——
  SetMetatable 类型全局槽位、原生 C 扩展加载等登记项同此纪律）。