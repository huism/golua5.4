# State 生命周期与所有权

> 嵌入 API 指南之一（五文档见 [README](README.md)）。代码级 GoDoc 在
> `lua` 包（`lua/doc.go` 总览 + 各文件注释）；本指南面向宿主作者，
> 口径以 ADR-0006（含修订记录 R1-R3）与实现为准。
> 可运行示例：`examples/embedding`（`go run ./examples/embedding`）。

## NewState 与 Options

```go
s := lua.NewState(
    lua.WithStdout(os.Stdout),        // 默认即进程 os.Stdout/os.Stdin/os.Stderr
    lua.WithContext(ctx),             // 取消/超时绑定（见 limits.md）
    lua.WithLimits(lua.Limits{...}),  // 资源预算（见 limits.md）
    lua.WithCapabilities(lua.Capabilities{...}), // 能力裁剪（见 limits.md）
)
defer s.Close()
```

选项在 NewState 时一次性安装：预算与能力策略先于任何用户代码生效；
上下文绑定为组共享中断单元（协程继承创建者，ADR-0010/R3 第 6 条）。
选项面的程序员错误契约是 panic（带选项名的友好消息，无法返回错误）——
负预算字段、非法能力条目在 NewState 即拒绝。

## 所有权与并发

- **一个 State 不支持多 goroutine 并发使用**：官方 lua_State 无内部锁，
  golua54 镜像之——同一 State 的并发使用是数据竞争，不支持。跨
  goroutine 传递须显式 handoff。
- **多个独立 State 可并行**：每 State 自有 runtime 状态与 GC 组
  （中断单元、registry、GC 组均逐 State）。`examples/embedding` 的
  4-worker 探针钉了该契约（-race 覆盖见 `lua/context_test.go`
  TestMultiStateParallel）。

## 打开库

```go
s.OpenLibs()                      // 全量（官方兼容默认集）
s.OpenLibs("string", "table")     // 选择性加载
s.OpenBaseLibs()                  // 仅 base（requiref("_G") 逐字口径）
```

显式请求一个被能力策略禁用的库是 Go 错误（宿主按名索求）；全量打开
则静默安装 stub 表（SEC-003 口径，见 compatibility/security.md）。

## Close 后行为（R1 第 1 条：二分契约）

`Close` 幂等（官方 lua_close 镜像：帧展开、`<close>` 终结器保护运行、
全部对象释放）。关闭后**任何操作不 panic、不读过期数据**：

| 操作族 | 关闭后行为 |
|---|---|
| 变更类（Push/Pop/Set/SetTop/Insert/Remove/Check* 族） | 返回 `ErrStateClosed` |
| 查询类（无 error 通道：Top/Get/Type/Is* 族） | 确定的空栈语义值：`Top()==0`、Get→Nil、Type→TypeNone、IsNone→true、其余 Is*→false |

**主句柄 Close 拆全组**（官方口径）：组内协程句柄随之死亡，宿主不得
再使用（官方对 use-after-lua_close 未定义；runtime 丢弃死引用，物理
上无损坏，但运行已释放对象非定义行为）。**协程句柄 Close 仅标记自身**
（R3 第 5 条登记偏差：无句柄注册表，无法把 closed 标志传给兄弟句柄；
组拆除归主句柄职责，协程生命周期其余路径 = GC 或 CloseThread）。

## 索引口径（doc.go「Index caliber」）

栈索引遵循官方 C API 口径（index2stack，lapi.c:93-107）：正索引 = 帧
函数槽 + 索引——宿主层（base 帧）索引 1 是第一个压入值，native 函数帧
内索引 1 是第一个参数；负索引自顶计数（-1 = 栈顶）。索引 0 与越界为
非法（官方 api_check "invalid index" 臂；golua54 校验并报告，不依赖
官方 debug-build 断言）。

## SetTop/Pop/Remove 同口径

官方 lua_pop 即 lua_settop(-(n)-1)（lua.h:405）、lua_remove 即 rotate +
lua_pop(1)（lua.h:403）——三者路由同一 close-aware settop 实现：截断先
运行被弹出区间的 `<close>` 终结器（lapi.c:200-203），终结器失败在截断
落地前传播（栈状态保持干净）。

## 运行线程视图（viewOf）

GoFunc 与 HookFn 收到的 `*State` 是**运行中线程的视图**：协程体内触发
的 native/hook 作用于该协程自己的栈（Yield/Resume/IsYieldable 语义），
共享创建者的取消上下文（R3 第 10 条：Register/NewFunction 共享同一
wrapper，单点维护 raise 契约）。

## 文档化偏差（Push/Get/Set 三处，doc.go 登记）

- `Push` 栈耗尽返回错误（官方裸 push 预留余量 + longjmp "stack
  overflow"）；
- `Get` 为 peek 不 push（官方 lua_get 压副本——组合 Get+Push 达成）；
- `Set` 原位写入（官方无裸原位写，最接近为 lua_replace 的顶→索引移动）。