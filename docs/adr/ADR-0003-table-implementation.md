# ADR-0003: Table 实现——array part + hash part 混合结构

- **Status**: Accepted
- **Date**: 2026-12-12

## Context

Lua Table 是核心数据结构（主提示词 §9）：array part（整数键 1..n 连续段，
支持稀疏与边界 `#` 长度）、hash part（其余键）、扩容/收缩、删除、
对象身份键、整数键与等值浮点键统一（`t[1.0]` 与 `t[1]` 同槽）、
字符串键、nil/NaN 键拒绝、nil 值即删除、遍历期间修改规则、
循环引用、键生命周期（弱表）、metatable、`__mode`、Ephemeron。
规范明确：「Go map 仅作为组成部分，不直接替代 Lua Table」。

候选方案：

1. 纯 Go `map[any]any`：无法表达 array part 顺序/长度语义、
   稀疏边界、`next` 的遍历顺序契约（未定义但不得崩溃）、弱表节点结构。
2. 官方 C 结构复刻（rehash 策略逐行移植）：兼容度高但引入大量
   实现耦合，且 Go 内存模型下指针/分配策略需重设计。
3. **混合结构**：array part 为 `[]Value`（或 `[]entry`），hash part 为
   Go map（键为规范化后的 Value，值为槽位结构），配 rehash/resize 策略。

## Decision

采用**方案 3：混合结构**：

- `arrayPart []node`：索引 0 起对应键 1..n；元素可为 nil（空洞）。
- `hashPart map[key]node`：键规范化规则——整数值浮点键（`float64` 且
  无分数部分且在 int64 范围）归一为整数键；字符串键直存；
  其他类型（bool/number 非整数/float NaN 拒绝）按类型标签+值比较。
  NaN 作键必须报错（官方行为：`table index is NaN`）。
- 键插入决策：整数键 `1 <= k <= len(array)+阈值` 且 hash 槽足够时
  优先入 array（官方 rehash 策略的 Go 化近似，阈值参数可调，
  以官方 `luaH_newkey`/`rehash` 行为为差分基准）。
- 删除：array 尾部收缩；hash 槽置 tombstone/删除（Go map 原生 delete）。
- `next`/`pairs`：array 段顺序 + hash 段顺序（hash 顺序未定义，
  但迭代器必须稳定不崩溃、不重复不遗漏存活键；遍历期间修改按官方
  规则：新加键不保证访问，已删除键可提前终止——差分测试只断言
  官方保证的性质，不断言未定义顺序）。
- 长度运算符 `#`：官方边界语义（border）——实现为从尾部/头部探测的
  合法 border 算法，与官方 `luaH_getn` 差分对齐（不要求逐路径相同，
  要求结果都是合法 border）。
- 弱表：node 携带 weak 标记；GC（ADR-0004）遍历弱键/弱值决定清除。
- Ephemeron：`__mode = "k"` 且值为 userdata/thread 的弱键表语义，
  Phase 7 实现，结构预留。
- metatable 与 `__pairs`/`__len` 等元方法在 Table 操作入口统一分派
  （raw 访问绕过元方法，`rawget/rawset/rawlen/rawequal` 直达结构）。

## Alternatives

- 纯 map：拒绝（语义缺失）。
- 逐行移植官方 rehash：作为**行为基准**参考（差分验证），
  不作为代码移植对象（避免大量第三方实现复制，§3）。
- 持久化/不可变结构：拒绝（与 Lua 可变语义冲突）。

## Consequences

- 正面：array 段提供 O(1) 顺序访问与 `#` 语义基础；Go map 承担
  hash 细节；弱表/GC 集成点清晰。
- 负面：双结构一致性（键归一、迁移、扩容）是缺陷高发区，
  需要高密度属性测试与差分测试。
- 风险：扩容阈值与官方不同 → 遍历顺序/性能差异；记录为已知差异
  （顺序本身边界未定义），但不得产生可观察错误。

## Validation

- 单元测试：键归一（`t[1.0]==t[1]`）、NaN 键报错、nil 值删除、
  稀疏数组、`#` border 用例、扩容收缩、对象身份键（同一 table 作键）。
- 属性测试：随机操作序列后 `next` 完整遍历存活键集合。
- 差分测试：与官方 5.4.9 对脚本化 table 操作序列比对最终状态
  （键集合、值、`#`、错误消息）。
- 循环引用 + GC（Phase 7）：弱键/弱值清除行为测试。