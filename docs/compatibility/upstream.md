# 上游资源核验记录（Lua 5.4.9 基准）

本记录满足主提示词 §2 要求：下载固定版本源码和测试资源，核验校验值，
记录 URL、SHA256、许可证及构建参数。**所有数值均为本机实际下载后计算，
未从任何外部页面转抄；lua.org 官方 FTP 列表页未发布 tarball 校验值，
故 SHA256 为下载时本地计算值，供后续会话比对完整性。**

## 核验日期与方式

- 核验日期：2026-12-12（本机，WSL2 x86_64，Ubuntu 用户空间）。
- 方式：`curl` 直接访问 lua.org 官方 FTP 列表与文件；`sha256sum` 计算；
  解压后检查源码树完整性；构建并运行 `lua -v` / `luac -v` 验证。
- lua.org FTP 列表确认存在 `lua-5.4.0.tar.gz` … `lua-5.4.9.tar.gz`，
  即 **Lua 5.4.9 真实存在且可获取**，无需降级到其他补丁版本。

## 源码 tarball

| 项目 | 值 |
|---|---|
| URL | https://www.lua.org/ftp/lua-5.4.9.tar.gz |
| SHA256 | `2335b6c582a52654f94612bf10d2f4672805d05329aa6568b1d8cd9e5c6fb8e6` |
| 大小 | 373,429 bytes |
| 许可证 | MIT-style（Lua License），Copyright (C) 1994-2026 Lua.org, PUC-Rio（见源码文件头 `lua.h` 等） |
| 本地位置 | `~/code/lua-ref/lua-5.4.9-src/lua-5.4.9/`（仓库外） |

## 测试套件 tarball

| 项目 | 值 |
|---|---|
| URL | https://www.lua.org/tests/lua-5.4.9-tests.tar.gz |
| SHA256 | `7d971845f545ffc09fbb3128a86b2c6524161c70d0fdf0154a16e8c00c343fca` |
| 大小 | 137,260 bytes |
| 许可证 | 同上（Lua License） |
| 本地位置 | `~/code/lua-ref/lua-5.4.9-tests/lua-5.4.9-tests/`（仓库外） |

测试套件入口为 `all.lua`（`#!../lua` shebang，需以官方 lua 解释器运行，
或以 `_U` 变量注入用户测试）；包含 `libs/`、`ltests/` 子目录与 C 辅助模块
（如 `ltests/api.c` 等）。依赖 C 辅助模块的测试按主提示词 §22 单独分析、
记录并建立等价测试，不计入通过数。

## 参考实现构建参数

- 构建命令：`make linux -j8`（在解压后的源码目录，Makefile 默认参数）。
- 工具链：gcc (Ubuntu 13.3.0-6ubuntu2~24.04.1) 13.3.0，GNU Make 4.3，
  目标 `linux`（默认 `MYCFLAGS= -O2` 等 Makefile 内置参数，未修改）。
- 构建产物：`src/lua`、`src/luac`。
- 版本验证输出（实际执行结果）：
  - `./src/lua -v` → `Lua 5.4.9  Copyright (C) 1994-2026 Lua.org, PUC-Rio`
  - `./src/luac -v` → 同上。
- 构建日期：2026-12-12。构建日志：`/tmp/lua-build.log`（临时，不入库）。

## Windows 参考构建（MSVC 工具链，2026-12-21）

- 动因：lua.org 分发页无官方 Windows 二进制（下载页仅指向第三方
  LuaBinaries）——官方 Windows 分支（LUA_USE_WINDOWS，_WIN32 自动
  启用，luaconf.h v5.4.9:50-51）此前无实证捕获源（KI-053/KI-054 的
  「无官方 Windows 二进制」前提）。MSVC 即官方 Windows 工具链——
  以之构建固定版本官方源码即得权威 Windows 参考（参考层级 #1：
  官方实现 + 官方工具链）。
- 构建脚本：`scripts/build-reference-msvc.ps1`（setup-reference.sh
  在 Windows 宿主上下载/解压后调用；GOLUA54_REF_DIR 环境变量覆盖
  基目录，默认 `$HOME/code/lua-ref`）。
- 工具链：MSVC cl.exe（经 vcvars64.bat 环境导入；Visual Studio
  Build Tools）；镜像官方 src/Makefile 默认 CFLAGS（-O2
  -DLUA_COMPAT_5_3）；/MT 静态 CRT（参考二进制无 VCRUNTIME DLL
  依赖，可在任意探针/CI 上下文运行；标准库行为与 /MD 相同）。
- 源列表：官方 src/Makefile 的 BASE_O（l*.c 除 lua.c/luac.c）+
  lua.c → lua.exe；+ luac.c → luac.exe。
- 产物位置：`%REF_DIR%/lua-5.4.9-src/lua-5.4.9/src/lua.exe`
  （本机实证：`C:/Users/hui/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src/lua.exe`）。
- 版本验证：构建脚本内置 `lua -v` → `Lua 5.4.9  Copyright (C)
  1994-2026 Lua.org, PUC-Rio`。
- 构建日期：2026-12-21（commit 260a6da 落地脚本）。
- 用途：Windows 差分/金板电池的参考腿（tests/differential hostadapt
  参考解析的 Windows 臂）；本轮全部 Windows 口径探针（ps1-ps10 /
  bound* / EST5EDT / tmpnam 采样等，2026-12-21）绑定此构建实证。
  WSL glibc 参考（上文 linux 构建）仍为 linux 臂参考；macOS 参考
  构建见 PRJ-021 记录（make macosx）。

## 用途边界（符合主提示词 §3）

- 官方 Lua/luac **仅用于**：开发测试、差分对比、生成测试数据（如官方
  字节码样本）。不进入 golua54 生产代码路径；生产代码纯 Go、CGO_ENABLED=0。
- 允许参考官方源码理解语义；遵守 Lua License；不复制大量第三方实现。
- 参考实现位置在仓库外，通过 `scripts/setup-reference.sh` 重建。

## 兼容性矩阵入口

- 语言特性矩阵：[language.md](language.md)（随开发持续更新）
- Opcode 矩阵：`docs/specifications/`（Phase 4 起，从固定官方源码
  `lopcodes.h`/`lvm.h` 建立完整清单）
- 标准库函数级矩阵：`docs/compatibility/stdlib.md`（Phase 8 起）
- 官方测试矩阵：`docs/compatibility/official-tests.md`（Phase 8 起）