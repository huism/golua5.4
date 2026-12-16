# 平台差异兼容记录（Lua 5.4.9 基准）

本文件登记 golua54 与官方 5.4.9 C 数据模型相关的平台依赖事实
（ADR-0009 文档化责任落地，2026-12-16，提交 D 0a48095）。
实现载体：`internal/platform/`（//go:build 标签隔离，公共路径无分支）；
实现证据：TASKS «Phase 8» STD-002 提交 D 行。

## 四项平台事实（string.pack 消费方）

| 常量 | C 来源 | string.pack 语义 |
|---|---|---|
| `SizeLong` | `sizeof(long)` | `'l'`/`'L'` 选项宽度（getoption `df = sizeof(long)`） |
| `SizeSizeT` | `sizeof(size_t)` | `'T'` 选项宽度与 `'s'` 无数字默认宽度（getsize default） |
| `MaxAlignDefault` | `offsetof(struct cD, u)`（LUAI_MAXALIGN，luaconf.h:782） | 裸 `'!'` 的默认值与上界——`getnumlimit(h, fmt, maxalign)`（lstrlib.c:1521-1522）；`initheader` 的 maxalign=1 不变 |
| `NativeLittleEndian` | `nativeendian.little` union 探针（lstrlib.c:1408-1411） | `'='` 选项与 initheader 端序默认 |

注：`'x'`（Kpadding）不读数字；`'X'`（Kpaddalign）消耗下一个选项
整体（含数字）作对齐来源，align 钳制到当前 maxalign
（lstrlib.c:1551-1552）——这些是格式引擎语义而非平台事实，但裸
`'!'` 的上界依赖 MaxAlignDefault。

## 数据模型矩阵（ADR-0009 已验证目标）

| GOOS/GOARCH | SizeLong | SizeSizeT | MaxAlignDefault | NativeLittleEndian |
|---|---|---|---|---|
| linux/amd64、linux/arm64 | 8 | 8 | 8 | true |
| darwin/amd64、darwin/arm64 | 8 | 8 | 8 | true |
| windows/amd64、windows/arm64 | **4**（LLP64） | 8 | 8 | true |

- 矩阵全 64 位：linux/darwin 为 LP64（`long`=8）；**Windows 为
  LLP64（`long`=4）**——官方 C 构建行为相同（MSVC 下 sizeof(long)=4），
  `'l'`/`'L'` 在 Windows 上宽 4 字节是忠实镜像而非偏差。
- LUAI_MAXALIGN union 成员（lua_Number/double/void*/lua_Integer/long）
  对齐均 ≤8 → `offsetof(struct cD, u)` = 8 于全部矩阵目标。
- 构建标签文件：`size_matrix64.go`（(linux||darwin)&&(amd64||arm64)）、
  `size_windows.go`（windows）、`size_other.go`（!windows && !矩阵）、
  `endian.go`（非大端四者）、`endian_big.go`（s390x/ppc64/mips/mips64）。

## 矩阵外目标（文档化 best-effort）

- 64 位 LE 外部目标（riscv64、loong64、mips64le、ppc64le、js/wasm、
  aix/ppc64 等）：落入 `size_other.go`/`endian.go`——LP64 风格假设
  （8/8/8、LE），注释承载假设本身。
- **32 位 GOARCH 分歧**（386、arm、mips、mipsle…）：
  `sizeof(long)=sizeof(size_t)=4`，且 `offsetof(struct cD, u)` 为
  ABI 特定（i386=4、arm EABI=8）；不属矩阵，若矩阵扩展须逐目标
  重导出常量（size_other.go 注释登记）。
- **windows/386** 不在矩阵：其 `sizeof(size_t)=4` 而非 8；
  size_windows.go 注释承载分歧注记。
- 大端四者（s390x、ppc64、mips、mips64）：`NativeLittleEndian=false`
  → `'='` 与 initheader 默认在任何可编译 Go 目标上跟随官方行为。

## golden e2e 平台绑定（t03h.out）

`tests/integration/std002_string_test.go` TestStringPackProgram 的
golden（t03.lua 231 行 md5 cd0618b98af975521d0d4ceb8272bbf8 →
t03h.out md5 132de330689e5ccae2b5e4ad00655710，6763 字节）在
**x86-64 LE LP64（linux/amd64）**捕获，烘焙了平台事实：

1. `'l'`/`'L'`/`'T'` 宽度与裸 `'!'` 上界（8）。
2. LE 字节序（裸与 `<` 形；golden 第 30 行 `-1025` 读数为 LE 原生
   特定 → 单元测试以显式 `"<"` 标记钉死）。
3. `0/0` NaN payload 位（golden 130-131：f "0000c0ff" = 0xFFC00000、
   n "000000000000f8ff" = 0xFFF8000000000000——x86 符号置位默认 NaN，
   来自变量除法 z/z）。

守卫策略：不满足宿主 `t.Skipf` 带原因（平台事实差异，skip 永不
fail、永不静默过；ADR-0009）；单元测试（pack_test.go）以
`nativeHex(leHex, beHex)`（`platform.NativeLittleEndian` 驱动）与
amd64 守卫处理 NaN 位断言，NaN-ness roundtrip 全宿主运行。

## 测试与 CI 策略

- **交叉编译**（全矩阵 + s390x/ppc64/mips/mips64/riscv64/386/arm/
  wasm/aix 等外部目标）：验证构建标签隔离可编译、公共路径无分支。
- **原生运行**：仅矩阵目标（当前开发/CI 宿主 = linux/amd64）；
  golden 字节对比仅在捕获宿主运行。
- `internal/platform` 无测试文件（纯常量包），经 string 包测试驱动；
  string 包总覆盖 92.4% ≥85%（§7 stdlib 门）。

## 变更纪律

- 扩展矩阵（新增 GOOS/GOARCH）必须逐目标重导出 `size_other.go`/
  `endian_big.go` 常量并更新本表。
- 新平台事实必须经本文件登记 + ADR-0009 交叉引用，禁止公共路径
  隐式假设。