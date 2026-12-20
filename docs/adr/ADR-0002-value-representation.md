# ADR-0002: Value 表示——显式 tagged struct，禁用 unsafe

- **Status**: Accepted（TD-001 登记性能优化为后续修订项）
- **Date**: 2026-12-12

## Context

Lua 5.4 有 7 种基础类型：nil、boolean、number（int64/float64 双表示）、
string、function、userdata、thread、table。number 必须区分整数与浮点
（5.3+ 核心语义），且大整数比较不得因转 float64 丢失精度（主提示词 §8）。
规范禁止 unsafe（除非评估批准），禁止依赖 Go runtime 私有接口。

候选方案：

1. **`interface{}` 装箱**（gopher-lua 风格）：简单，但每次值入栈/传参
   可能触发堆分配；int/float 区分要靠具体类型；GC 压力与类型断言开销。
2. **NaN-boxing**（LuaJIT/其他实现风格）：16 字节单值。纯 Go 可用
   `math.Float64bits/Frombits` 实现位操作，无需 unsafe；但存在
   signaling NaN 规范化、架构差异（个别平台对 NaN 位模式的处理）、
   调试可读性差、指针嵌入浮点的对齐/写屏障问题等细微风险。
3. **显式 tagged struct**：`struct { tt T; i int64; f float64; o *Object }`
   级别的大小（约 32 字节），无 unsafe、无位技巧、语义直白。

## Decision

采用**方案 3：显式 tagged struct**：

```go
type T struct{ kind Kind; ... } // Value: 类型标签 + 联合存储
type Value struct {
    t   Kind          // nil/bool/int/float/string/function/userdata/thread/table
    i   int64         // 整数存储
    f   float64       // 浮点存储
    o   *Object       // 堆对象（string 也作为 Object 统一管理，便于 GC）
}
```

- `Kind` 区分全部基础类型；number 细分 `KindInt`/`KindFloat`。
- 字符串作为带长度与哈希缓存的堆对象（`Object`），支持 NUL 字节
  （字符串是字节序列而非 rune 序列，§6/§8）。
- 整数溢出回绕语义（`+ - * // % ^` 的整数运算 wrap）在运算原语中实现。
- 比较原语：整数-整数精确比较；整数-浮点转换比较时**不得**因转
  float64 丢精度（大整数 vs 浮点按官方规则处理：能精确表示才比较，
  否则按官方 lvm/lvm.h 的 int->float 转换语义）。
- 值在寄存器/栈中按值存储（切片元素），避免 interface 装箱分配。
- Raw Equality / 对象身份：指针比较 + 类型标签；nil/boolean/number/
  string 按值语义（string 内容相同即相等，与官方一致——Lua 字符串
  是值语义但实现上共享，身份比较用 interned 指针亦可，需测试确认——
  GC-012 评估（2026-12-20）：内容相等通道已验证忠实
  （value/compare.go:49 `a.o.s == b.o.s`）；指针身份需值表示变更，
  **维持暂缓**，理由与复评条件见 docs/compatibility/gc-memory.md
  «GC-012 Interning 评估» 节）。

## Alternatives

- `interface{}`：拒绝为主表示；保留为公开 API 边界的转换层
  （`L.ToGoValue` 等返回 `any`）。
- NaN-boxing：拒绝（风险/收益不成比例，违反无 unsafe 偏好）；
  若 Phase 12 性能分析证明必要，以新 ADR 评估 `math.Float64bits`
  方案（仍不用 unsafe），并做全量回归。

## Consequences

- 正面：正确性容易论证；调试友好；无 unsafe；GC 根清晰
  （`*Object` 指针可被 Go GC 追踪，Lua 层可达性另由 ADR-0004 管理）。
- 负面：单值较大（~32B），寄存器栈内存占用高于官方 16B；
  热点路径需 benchmark 验证（TD-001）。
- 字符串 intern：为比较与 table 键效率，字符串对象携带哈希缓存；
  是否全量 intern 留待实现期按差分结果决定（官方对字符串相等按内容）。
  **GC-012 评估处置（2026-12-20）：维持暂缓**——身份语义需值表示变更
  （Go string 内联无稳定地址，与本 ADR tagged struct + 无 unsafe 约束
  冲突）；收益面限于 %p 身份（KI-050，FAIL(expected) 登记）与 count
  口径（KI-046/TD-005(3)/(7) 登记）；波及面含 ADR-0012 触发器 3 联动
  与 golden 全族重验；复评触发条件见
  docs/compatibility/gc-memory.md «GC-012 Interning 评估» 节。

## Validation

- 单元测试：全部类型的构造/转换/比较/算术；整数回绕边界
  （`math.MinInt64`、`-1`、`0`、`MaxInt64`）；NaN/±Inf/±0；
  大整数（`2^62` 级）与浮点比较精度用例。
- 差分测试：与官方 5.4.9 对同一组数值脚本输出逐行比对。
- Benchmark：整数/浮点算术、字符串比较吞吐（Phase 12 记录）。