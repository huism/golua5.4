# Value 类型与 Go 转换规则

> 嵌入 API 指南之二。口径基准：ADR-0006 R1 第 2/7 条（Value 精选包装 +
> Is*/to* 族官方口径），全部转换链经 Lua 5.4.9 参考构建探针钉板
> （2026-12-18）。可运行示例：`examples/native_function`。

## Value 是精选包装，不是内嵌类型（R1 第 2 条）

`lua.Value` 不暴露 internal 类型；引用类型（table/function/userdata/
thread）在公开层保持不透明——仅类型检查与 Check* 校验参与，宿主侧
句柄随 API-002/003 落地（userdata payload 访问器、Registry Reference、
协程句柄）。

## Type 枚举 = 官方 LUA_T* 编号

```go
TypeNone = -1  // LUA_TNONE：缺失/无效槽位的类型
TypeNil, TypeBoolean, TypeLightUserData, TypeNumber,
TypeString, TypeTable, TypeFunction, TypeUserData, TypeThread
```

- **整数与浮点内部两 kind，公开层同为 `TypeNumber`**（官方 5.4 的
  integer/float 子类型区分保留在 runtime；`Value.Int()`/`Value.Float()`
  按官方链转换）。
- `TypeName()` = 官方 lua_typename 词表：int/float 均渲染 `"number"`；
  两种 userdata 标签同渲染 `"userdata"`（ltm.h:69——"light userdata"
  拼写仅存在于错误通道 lauxlib.c:199-201）；`TypeNone` 渲染
  `"no value"`。

## 构造函数

```go
lua.Nil() / lua.Bool(b) / lua.Int(int64) / lua.Float(float64) / lua.Str(string)
```

## 访问器 = 官方 lua_to* 链（R1 第 7 条，含官方失败默认值）

| 访问器 | 官方对照 | 规则 |
|---|---|---|
| `Int() int64` | lua_tointeger（lvm.h:62-65） | 整数直通；浮点**恰为整值**才转换（F2Ieq，LUA_FLOORN2I 默认）；字符串先经 l_strton 强转；其余（含无整数表示的浮点、超 int64 范围）= **0** |
| `Float() float64` | lua_tonumber（lvm.h:48-50） | 浮点直通（NaN/Inf 原样保留）；整数转浮点；数字字符串强转；其余 = **0** |
| `Str() string` | lua_tostring（cvt2str=ttisnumber，lvm.h:17） | 字符串直通；数字经官方 tostringbuff 规则（整数十进制、浮点 `%.14g` + ".0" 后缀规则）；其余 = **""**（官方 NULL 臂） |
| `Bool() bool` | lua_toboolean（!l_isfalse） | 仅 nil 与 false 为假——**0、""、NaN 均为真** |
| `Userdata() (any, bool)` | lua_touserdata/getudatamem 口径 | 交回 NewUserdata 存储的 Go payload；非 userdata 或 light userdata = `(nil, false)` |

## Is* 族保持逐函数官方口径（R1 第 7 条）

- `IsNumber()`：**计数字字符串**（tonumber 宏的 l_strton 臂，
  lapi.c:309-313——`"42"` 为真）；
- `IsString()`：计字符串**与数字**（cvt2str = ttisnumber）；
- `IsUserData()`：计 full + light（lapi.c:322-325）；
- 其余 = 标签相等（lua.h:384-391）。

## 边界值口径

- **大整数**：`Int` 为 int64——超出范围的浮点/字符串经 F2Ieq 失败为 0
  （官方 lua_tointegerx 同口径：转换失败有独立错误通道，公开访问器
  镜像官方**默认值**而非错误）。
- **NUL 字符串**：Go string 长度自带——内嵌 NUL 字节原样保留（纯 Go
  值层无 C 字符串终止符概念；官方 lua_pushstring 的长度口径同）。
- **NaN/Inf**：`Float` 原样往返；`Int` 对 NaN 为 0（F2Ieq 失败）；
  比较语义随 VM（NaN ~= NaN 官方不变量）。
- **error 值类型**：Lua error 对象可为 string/table/thread——包装为
  `*lua.Error` 保留原值（`Error.Value`）；`Error()` 渲染 string 对象
  逐字、其余对象报类型名（"error object of type table"）；详见
  [errors.md](errors.md)。

## Check* 校验族（TypeError 宿主形态，R1 第 3 条）

`CheckInteger/CheckNumber/CheckString(i)` 校验栈位并转换；失败返回
`*TypeError{Index, Msg}`——Msg 为官方消息体逐字（lauxlib.c 词表），以
`"lua: index N: "` 前缀替代官方 "bad argument #N to 'func'" 包装
（宿主级调用无 C 函数上下文可名）。