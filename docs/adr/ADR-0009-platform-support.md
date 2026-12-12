# ADR-0009: 平台支持——六目标矩阵，平台功能隔离

- **Status**: Accepted
- **Date**: 2026-12-12

## Context

主提示词 §3：支持 Linux、macOS、Windows 的 amd64/arm64 六种目标；
平台功能隔离。§17 OS 模块：记录平台差异；嵌入模式不无条件终止 Go
宿主，CLI 保持兼容。生产纯 Go（CGO_ENABLED=0），优先标准库。

## Decision

- **目标矩阵**（CI 交叉编译 + 实跑）：
  | OS | amd64 | arm64 |
  |---|---|---|
  | linux | ✓ | ✓ |
  | darwin | ✓ | ✓ |
  | windows | ✓ | ✓ |
- **构建标签隔离**：平台特有行为集中在 `internal/platform/`
  （及 stdlib/os、stdlib/io 的平台分支），以 `//go:build` 标签
  （`linux`/`darwin`/`windows` × `amd64`/`arm64`）隔离；
  公共路径不含平台分支。
- **纯 Go 约束**：`CGO_ENABLED=0` 下全部目标可构建；不使用
  build-ignored 的 C 文件；文件路径/行尾/权限等差异显式处理
  （`os.PathSeparator`、`\r\n` 文本模式差异记录）。
- **os 模块平台差异登记**：`os.execute`、`os.remove/rename`、
  `os.tmpname`、`os.date` 时区/本地化、`os.setlocale`、
  `io.popen`/管道语义、文件锁——每项在
  docs/compatibility/platform.md 记录差异与测试策略。
- **嵌入模式**：`os.exit` 在嵌入 API 中**不**调用 Go `os.Exit`
  无条件终止宿主——默认抛出可捕获错误（或按选项配置行为），
  CLI 模式保持兼容语义（退出码）。记录于 ADR-0006/compatibility。
- **CLI 发布产物**：六平台二进制 + 压缩包 + SHA256SUMS
  （release workflow；命名 `golua54_<ver>_<os>_<arch>`）。
- **交叉编译 vs 实跑**：CI 区分两者——交叉编译验证可构建性；
  实跑仅在 runner 原生平台执行（ubuntu/macos/windows × 各自 arch），
  不伪造跨平台「测试通过」。
- **字节序/数值**：字节码与数值序列化显式处理端序；
  int64/float64 宽度在 header 中自描述（ADR-0007）。

## Alternatives

- 仅支持 linux/amd64：拒绝（违反 §3）。
- 平台分支散落各包：拒绝（违反「平台功能隔离」，维护性差）。
- 引入第三方跨平台库：不需要（标准库 `os`/`syscall` 足够；
  避免 `golang.org/x/sys` 等依赖，除非后续证明必要并登记）。

## Consequences

- 正面：六目标可验证；平台差异集中登记；嵌入安全。
- 负面：windows 行为差异（路径、行尾、进程）需要专项测试；
  CI 矩阵成本上升。
- 风险：arm64 实跑依赖 runner 可用性（GitHub 提供
  ubuntu/arm64、macos/arm64 runner；windows/arm64 受限）——
  CI 中如实标注，不伪造。

## Validation

- CI 交叉编译矩阵全绿（`GOOS/GOARCH` × `CGO_ENABLED=0 go build ./...`）。
- 原生平台测试矩阵：ubuntu/amd64、macos/amd64+arm64、windows/amd64、
  ubuntu/arm64、macos/arm64（实跑）；windows/arm64 交叉编译 + 标注。
- 平台差异文档逐项有测试或明确说明。