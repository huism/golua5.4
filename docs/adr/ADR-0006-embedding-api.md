# ADR-0006: Go 嵌入 API——高层习惯化 API + 低层 Stack API 双层设计

- **Status**: Accepted（签名细节随 Phase 10 实现修订）
- **Date**: 2026-12-12

## Context

主提示词 §18：提供符合 Go 习惯且稳定的公开 API；示例形态
`lua.NewState()/Close/OpenLibs/DoString/Call`；支持选择性库加载、
LoadString/File/Reader、ProtectedCall、Global Get/Set、Stack Push/Pop、
Value Conversion、Go Function/Module、Userdata、Registry、Reference Handle、
Coroutine、Context Cancellation、指令/内存预算、Debug Hook；
Go 与 Lua 双向调用；多独立 State；Host 生命周期与错误边界；
明确并发安全、所有权、Value 生命周期、Root、Close 后行为、取消、
错误类型及转换规则。不要求 C ABI。

候选方案：

1. 仅低层 C 风格 Stack API 的 Go 直译：嵌入体验差，Go 用户需要
   手动管理索引栈。
2. 仅高层反射式 API：无法表达多返回、vararg、userdata 等 Lua 语义。
3. **双层**：低层 Stack API（忠实但 Go 化）+ 高层便捷 API（Call/DoString
   /类型转换），高层构建在低层之上。

## Decision

采用**方案 3：双层 API**：

- **低层**（`lua` 包）：`State` 对象暴露栈操作
  （`Push`/`Pop`/`Top`/`Get`/`Set`/`Insert`/`Remove`、类型检查
  `IsNil/IsNumber/...`、`Check*` 参数校验族），语义对应 C API 但
  以 Go 值（`lua.Value` 公开包装）交换，索引从 1 起兼容习惯。
- **高层**：`NewState/Close/OpenLibs/OpenBaseLibs/DoString/DoFile/
  LoadString/LoadFile/LoadReader/Call/PCall/Gets/Sets/Register/
  CreateRegistry...`；`Call(name, args...) ([]lua.Value, error)`
  风格；Go 函数注册为 Lua function（`L.Register("f", func(...)`)），
  支持多返回值与 error 传播。
- **Userdata**：`L.NewUserdata(goValue)` + metatable/`__gc` 注册；
  Go 值生命周期由 Lua GC（ADR-0004）管理，host 持有引用须用
  Reference（显式 Ref/Unref，Close 后 Ref 失效并明确报错）。
- **Registry / Reference**：`RegistryRef` 句柄类型；Close 后使用
  返回明确错误（不 panic）。
- **并发安全**：一个 `State` **不**支持多 goroutine 并发使用
  （文档明确：同一 State 的并发策略 = 单 goroutine 所有权，
  跨 goroutine 传递须显式 handoff）；多 State 可并行（每 State
  独立 GC/栈）。race 测试覆盖并行多 State。
- **Context Cancellation**：`WithContext(ctx)`；ctx 取消映射为
  VM 错误（指令预算/时间预算触发，ADR-0010），不强行杀 goroutine。
- **错误模型**：所有可失败 API 返回 `error`；Lua error 值
  （string/table/thread）包装为 `*lua.Error`（保留原值与 traceback）；
  Go panic 在保护边界被捕获并转换（ADR-0008），不穿透 API。
- **Close 后行为**：所有操作返回 `ErrStateClosed` 类明确错误；
  `defer L.Close()` 幂等。
- **Debug Hook**：`L.SetHook(...)` 对应 `debug.sethook` 语义
  （line/call/return/count hook），Phase 10 实现。

## Alternatives

- 单层 Stack API：拒绝（嵌入体验）。
- 反射自动绑定（struct 映射 table）：拒绝为默认（语义丢失：
  多返回、nil 歧义）；可作为 examples 中的可选模式记录。
- goroutine 隔离每个 State：不需要（State 本身非并发安全，
  由调用方保证）。

## Consequences

- 正面：Go 用户低门槛（高层）+ 精确控制（低层）；错误/所有权/
  生命周期规则书面化，可测试。
- 负面：双层维护成本；API 稳定性承诺需要文档与兼容矩阵
  （docs/compatibility/embedding.md）。
- 风险：高层 API 签名一旦发布难以变更 → Phase 10 前以 examples +
  文档评审收敛签名（本 ADR 为基准，签名修订须更新 ADR）。

## Validation

- examples/embedding、native_function、userdata、coroutine、sandbox
  全部可编译可运行（CI 验证）。
- API 行为测试：Close 后操作、Ref 失效、多 State 并行 race、
  ctx 取消、Go panic 穿透保护边界。
- 文档：docs/api/ 完整 GoDoc + 使用指南（中英）。
## 修订记录

### R1 — API-001 落地签名钉板（2026-12-18，commit c55e940）

按本 ADR「签名修订须更新 ADR」条款，记录 API-001（lua/ 包低层）
落地时的修订与细化。全部语义先经 Lua 5.4.9 参考构建探针核验
（2026-12-18，/tmp/apiconf：probe.c 索引口径 / settop.c settop 口径 /
checkprobe.c Check* 词表），再钉入测试：

1. **Close 后行为二分**（细化 Decision「所有操作返回 ErrStateClosed」）：
   变更类操作（Push/Pop/Set/SetTop/Insert/Remove/Check* 族）返回
   `ErrStateClosed`；查询类操作（无 error 通道：Top/Get/Type/Is* 族）
   返回确定的空栈语义值（Top()=0、Get→Nil、Type→TypeNone、
   IsNone→true、其余 Is*→false），任何情况下不 panic、不读过期数据。
2. **Value 为精选包装而非内嵌**：`lua.Value` 不暴露 internal 类型。
   API-001 中引用类型（table/function/userdata/thread）保持不透明
   （仅类型检查与 Check* 校验参与），host 侧句柄随 API-002/003 落地。
   Type 枚举 = 官方 LUA_T* 编号（TypeNone=-1 … TypeThread=8）；
   TypeName = 官方 lua_typename 词表（两种 userdata 标签同渲染
   "userdata"——ltm.h:69；"light userdata" 拼写仅存在于错误通道
   lauxlib.c:199-201；TypeNone 渲染 "no value"）。
3. **TypeError 宿主形态**：`TypeError{Index, Msg}`——Msg 为官方消息体
   逐字（lauxlib.c 词表，探针钉板），以 "lua: index N: " 前缀替代官方
   "bad argument #N to 'func'" 包装：宿主级调用无 C 函数上下文可名。
4. **SetTop/Pop/Remove 共用 close-aware settop 口径**：官方
   lua_pop 即 lua_settop(-(n)-1)（lua.h:405）、lua_remove 即 rotate +
   lua_pop(1)（lua.h:403），故三者路由同一实现——截断先跑被弹出区间
   的 <close> 终结器（lapi.c:200-203：luaF_close(newtop, CLOSEKTOP, 0)，
   守卫 = tbc 表头达到新栈顶）；__close 失败在截断落地前传播（官方
   自 lua_settop longjmp 时 L->top.p 未动）。新增 runtime seam
   `State.CloseRaw`（裸 luaF_close + 失败时边界式帧状态恢复
   frames/ci/nCCalls/top——公开层之上无保护边界，对照 ldo.c:984-990）
   与 `State.Index2Stack`（官方 index2stack 为 lapi.c 文件内私有）。
5. **SetTop 索引口径**（初版委托缺陷，测试暴露后修正）：公开口径 =
   官方索引制而非 runtime 绝对槽数制——idx≥0 → 结果 size=idx（扩展填
   nil/截断丢弃）；idx<0 → size=gettop+idx+1，边界 -(idx+1)≤gettop
   （官方 "invalid new top" api_check 臂，越界报 OpError 而非官方
   release UB）。
6. **文档化偏差**（lua/doc.go 登记，embedding.md 随 API-004）：Push
   栈耗尽返回错误（官方裸 push 预留余量 + longjmp "stack overflow"）；
   Get 为 peek 不 push（官方 lua_get push 副本——组合 Get+Push 达成）；
   Set 原位写入（官方无裸原位写，最接近为 lua_replace）。
7. **Is*/to* 族官方口径精确**：Is* 保持逐函数口径（lua_isnumber 计
   数字字符串——tonumber 宏 l_strton 臂 lapi.c:309-313；lua_isstring
   计字符串与数字——cvt2str=ttisnumber lvm.h:17；lua_isuserdata 计
   full+light lapi.c:322-325；其余 = 标签相等 lua.h:384-391）；Value
   访问器实现官方 lua_tointeger/lua_tonumber/lua_tostring/
   lua_toboolean 链（含 l_strton 强转臂与官方失败默认值 0/""）。
