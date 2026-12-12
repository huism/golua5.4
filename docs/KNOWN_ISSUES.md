# KNOWN_ISSUES — golua54

登记：缺陷、不兼容、平台限制、性能问题、临时实现、技术债。
格式：编号（KI-xxx）、类别、描述、影响、状态、关联任务。

## 设计边界（非缺陷，但必须记录）

| 编号 | 类别 | 描述 | 状态 |
|---|---|---|---|
| KI-001 | 边界 | 不支持 Lua C ABI / 原生 C 动态扩展加载（`package.loadlib` 将返回明确错误）。这是规范明确边界，不伪造成功。 | 设计决定（ADR-0010） |
| KI-002 | 边界 | 「禁用部分标准库」不构成完整沙箱；严格隔离需独立进程 + OS 级保护。Lua 管理内存 ≠ Go 进程硬内存限制。 | 设计决定（ADR-0010） |
| KI-003 | 限制 | 早期阶段：CLI 入口为明确报错的占位；语言功能按阶段实现（Phase 1 词法分析已完成，见 docs/TASKS.md LEX-001..011）。 | 进行中（Phase 2+） |
| KI-004 | 偏差（实践不可达） | 官方 llex.c save() 在词法缓冲达到 MAX_SIZE/2 时报 "lexical element too long"（token 0，无 near；64 位下 MAX_SIZE = LUA_MAXINTEGER = 2^63-1，故阈值 2^62-1 字节，llimits.h:44、llex.c:62）。golua54 未实现该上限：Go 切片分配限制先行生效，实际不可达。资源限制层（ADR-0010 / SEC 任务）将提供可配置的 chunk 大小上限。 | 已登记（Phase 1，2026-12-12） |
| KI-005 | 保真度说明（非缺陷） | 官方 lua_strx2number（lobject.c）解析十六进制浮点指数时 `exp1` 为 int32，溢出属 C 标准未定义行为。golua54 采用饱和策略：指数累加以 1<<62 封顶（satExp），缩放用 ldexpSat/floorLog2，与参考实现（gcc -O2 + glibc）实测行为一致，并由 number_test.go 固定（如 `0x1p2147483648` → +inf、`0x1p-2147483648` → 0）。这是对 UB 的文档化选择，不是对参考行为的偏差。 | 已登记（Phase 1，2026-12-12） |
| KI-006 | 偏差（仅嵌入 API 极端边界） | Parser 递归深度基线：官方 enterlevel 共享解释器 C 调用计数（luaE_incCstack），CLI（lua.c/luac.c）将编译包在 lua_pcall(pmain) 中 → 基线 1；直接调用 load API 的嵌入方官方基线为 0。golua54 的 parser.Parse 固定基线 1（与 CLI 一致；公开 load API 尚未实现）。影响：直接嵌入方在 199/200 层极端嵌套边界上比官方晚一层报错。若未来 load API 采用基线 0，需同步调整。 | 已登记（Phase 2，2026-12-12） |
| KI-007 | 偏差（实践不可达） | 官方 lparser.c:856/943 errorlimit "too many items in a constructor (limit is %d) in %s"：记录字段上限 MAX_INT、总项数上限 INT_MAX/2（luaX_syntaxerror，带 near 与行号）。golua54 未实现该上限：Go 切片增长限制先行生效，需 GB 级源码才可能触发，实践不可达。资源限制层（ADR-0010 / SEC 任务）将提供可配置的 chunk 大小上限。 | 已登记（Phase 2，2026-12-12） |
| KI-008 | 偏差（AST 观测等价，仅深度边界） | 官方 labelstat（lparser.c:1462-1463）贪心跳过后续 `;`/`::` 空语句（递归 statement，每层 enterlevel），随后 checkrepeated/createlabel。golua54 省略该跳过：这些语句在两种实现中都按源序进入 Stats（AST 观测等价）；唯一差异是 199+ 条连续 label 语句时官方递归深度增加、更早触发 "C stack overflow"。label 重复/可见性检查属 PAR-006。 | 已登记（Phase 2，2026-12-12） |

## 缺陷

（暂无。发现即登记：KI-xxx、最小复现、官方行为对比、关联 TASKS ID。）

## 平台差异记录

（暂无。随标准库/OS 模块开发记录，如 `os.execute`、文件锁、路径分隔符等。）

## 性能问题

（暂无。NOT MEASURED——尚无 benchmark。）

## 临时实现 / 技术债

| 编号 | 描述 | 关联 |
|---|---|---|
| TD-001 | Value 表示采用显式 tagged struct（32 字节级），非 NaN-boxing；性能优化留待 ADR 修订（需评估 unsafe 或 math.Float64bits 方案）。 | ADR-0002 |
| TD-002 | 协程采用显式 VM 状态机；native 函数重入 Lua 的调用栈语义需在 Phase 6 前细化验证。 | ADR-0005 |