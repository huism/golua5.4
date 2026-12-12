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