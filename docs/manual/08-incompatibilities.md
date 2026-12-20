# 08 — Incompatibilities（与官方实现的差异与注册偏差）

> 对应官方 Lua 5.4 手册第八部分 "8 – Incompatibilities with the
> Previous Version"。**适配说明**：官方该章意图 = 列出现行版本
> 相对前一版本的差异（8.1 Language / 8.2 Libraries / 8.3 API）；
> golua54 的对应面 = **列出 golua54 相对官方参考实现（Lua 5.4.9）
> 的差异**。纪律：不提前宣称兼容（CLAUDE.md §10/§1）；差异登记
> 唯一权威 = [KNOWN_ISSUES.md](../KNOWN_ISSUES.md)。
> 依据（提取 2026-12-20）：KNOWN_ISSUES.md（52 条 KI，五节）、
> [compatibility/README.md](../compatibility/README.md) 归属表
> （FIN-003(B)/(C) 审计：52↔52 双向 comm 零悬挂零多余）、十二
> 矩阵、[official-tests.md](../compatibility/official-tests.md)。

## 8.1 语言版本差异说明

golua54 的语言基准即 **Lua 5.4.9 本身**（非子集、非混版）：官方
"5.3→5.4 差异"对 golua54 不构成差异面——to-be-closed 变量、
`warn`、goto/标签、整数/浮点区分、位运算、整除 `//` 等 5.4 语义
直接实现（第 03 章；[language.md](../compatibility/language.md)
特性表，DOC-002 逐行复核附证据）。从 5.1/5.2/5.3 迁移的读者：
版本间差异以官方手册 Part 8 为准；golua54 全程按 5.4 口径。

## 8.2 设计边界（非缺陷，但必须记录）

KNOWN_ISSUES «设计边界» 节的边界族（每条有全文 + 探针证据；
本章只指向）：

- **无 C ABI / C 动态扩展加载**：`package.loadlib` 的 C 共享对象
  路径返回明确、有文档的错误，绝不伪造成功（第 01 章 §1.3、
  第 06 章 §6.3；[package.md](../compatibility/package.md)）。
- **Go 嵌入模型**：GoFunc 而非 C 闭包；Close 后行为二分（官方
  use-after-close 未定义，golua54 定义为 ErrStateClosed/空态值，
  永不 panic）——第 04 章 §4.8、
  [embedding.md](../compatibility/embedding.md)。
- **资源限制与能力裁剪为 golua54 特有**（官方无对应物）：
  [ADR-0010](../adr/ADR-0010-security-resource-limits.md)、
  [SECURITY.md](../../SECURITY.md)、CLI `--sandbox`（第 07 章
  §7.1）。
- **CLI 身份行**：版本横幅/交互横幅为 golua54 身份行，不打印上游
  LUA_COPYRIGHT（CLI-001 登记；第 07 章 §7.1）。

## 8.3 注册差异总览（52 条，五节）

[KNOWN_ISSUES.md](../KNOWN_ISSUES.md) 节结构（2026-12-20 提取）：

| 节 | 内容 |
|---|---|
| 设计边界 | 非缺陷的边界记录（§8.2 各族） |
| 缺陷 | 已知行为缺陷（含修复状态与探针证据） |
| 平台差异记录 | 平台相关行为差异 |
| 性能问题 | 性能已知项 |
| 临时实现 / 技术债 | 待展开项（TD 族） |

归属纪律（FIN-003(B)/(C) 审计记录）：全文档 KI 引用 52 = 登记
52；归属列 52/52 非空；双向 comm 零悬挂零多余——每条 KI 有
编号、全文、探针证据与矩阵归宿。

## 8.4 高频差异族（指向示例）

- **浮点保真族**：libm 超越函数分歧（KI-010/KI-029，经
  language.md 索引）——语料约定避开超越函数与浮点 `^`
  （CLI-003 测试文件头部登记；第 06 章 §6.7）。
- **GC count 计费口径**：TD-005/KI-017 →
  [gc-memory.md](../compatibility/gc-memory.md) 矩阵（口径面；
  ADR-0012）。
- **平台差异**：数据模型/宿主形态族 →
  [platform.md](../compatibility/platform.md)。
- **未公开表面**：官方 C API 未公开/异名表面 →
  [embedding.md](../compatibility/embedding.md) «未公开表面登记»。
- **CLI 差异矩阵**：KI-044/KI-045 归宿确认（DOC-001 审计记录）。
- **安全/资源限制**：SEC-001..003 预算与能力面 →
  [security.md](../compatibility/security.md)。

## 8.5 兼容承诺与验证机制

- **差分测试**：对官方 5.4.9 参考构建（仓库外 `~/code/lua-ref/`，
  构建与核验记录见
  [upstream.md](../compatibility/upstream.md)）的 stdout/stderr/
  exit code/产物字节级比较——tests/differential/（programs 语料
  + 命令效果电池 + CMP 探针族）。
- **官方测试套件一致性**：保留上游原始测试，区分
  PASS/FAIL/SKIP/UNSUPPORTED/INFRA ERROR——
  [official-tests.md](../compatibility/official-tests.md)
  （CONF-001 记录：运行约定/最新结果/逐文件分析/已知预期登记
  索引）。
- **不提前宣称兼容**：v1.0 «未验收不得宣称»（ROADMAP «版本策略
  记录»；FIN-003(E) 审计）。