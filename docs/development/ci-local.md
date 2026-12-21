# 本地 CI 重放流程（CI-002）

- **日期**：2026-12-20（用户指示：「在本地搭建github CI流程，然后本地
  验证发布，打包等流程。」）
- **设施**：`scripts/ci-local.sh` + `make ci-local` + 本 runbook。
- **纪律**：release/tag/push/publish 对外动作维持暂缓（用户授权第 3 项；
  ROADMAP «版本策略记录»）——本流程只镜像 workflow 的本地可执行部分，
  对外步骤（tag 触发、softprops/action-gh-release 发布创建）**永不执行**。

## 目的与边界

在开发机上逐步等价重放 `.github/workflows/` 的四个 workflow（ci / fuzz /
benchmark / release），使 CI 门本地可复现、可检查，并在无远程/无 runner
的条件下完成发布与打包流程验证。

**诚实边界（本地不可重放项，照实记录）**：

- ci.yml test job 中需要其他平台的矩阵格（macOS/Windows OS 格）与第二
  Go 工具链（"stable" vs 宿主 1.25.x）——本地无法重放；cross job 覆盖
  OS/架构**编译**（workflow 自己的注记：绝不把交叉编译产物宣称为
  "tested"）。
- release.yml 对外动作（tag 触发语义、GitHub Release 创建）——不执行；
  release job 只镜像 build + checksums 步骤。
- 宿主工具差异照实报告：无 `zip` 二进制时 release.sh 的 windows 目标走
  其内建 fallback（二进制不归档 + note；ubuntu runner 预装 zip）。
- runner 环境模拟：`GITHUB_ENV` / `GITHUB_STEP_SUMMARY` 指向临时文件
  （setup-reference.sh --ci 写 GITHUB_ENV；benchmark 环境记录步骤写
  GITHUB_STEP_SUMMARY）。
- 本地重放工具：`act` 未安装、Docker 在本 WSL2 发行版不可用（integration
  off）——故采用「逐步等价重放」而非容器化 runner 模拟。
- **fuzz job 重放注意**（CI-002 实测；STD-013 已处置 2026-12-20）：
  修前 FuzzPack/FuzzBudget 在默认 16 workers（8 核宿主实测；
  GOMAXPROCS=4 → 4 workers）下可因聚合资源爆炸 worker 致死。
  处置（0b08389 + 768ebd2）：pack pad 单步精确扩容（峰值 ≈
  官方）+ rep 空串快路径 + FuzzPack 'c' 巨字段（≥100MB）输入类
  守卫——per-worker 最坏 ~200MB、16 workers ~3GB 确定性安全
  （宿主 24.6GB / runner 16GB 同安全）；全量 10×120s 重扫描
  10/10 干净。失败时仍先单独重放保存输入分诊（环境致死 vs
  真实崩溃）；受限宿主可 GOMAXPROCS 降低 workers（4 workers
  120s 实测干净）；周 CI fuzz.yml 安全性无需改动（守卫后 runner
  安全；CI-003 另行改为 matrix 并行——提速，见下条）。
- **fuzz job 并行重放**（CI-003，2026-12-20）：本 job 自串行改并行
  ——wall ≈ fuzztime+overhead（全量 120s 实测 10/10 干净 wall
  119s vs 串行 ~21min ≈ 10.6×）；CI_LOCAL_FUZZ_PARALLEL=1 回串行
  保真。worker 预算 = 总 ≈ 逻辑核数（公式实测：显式
  GOMAXPROCS=N → N workers）；无预算原型（160 workers/16 逻辑核）
  触发引擎 "context deadline exceeded" 停机竞态 ×2（环境性——无
  断言失败/无失效输入；教训在脚本注记）。per-target execs 降为
  串行 1/5-1/20——本地 = 行为门，覆盖深度 = 周 CI matrix 满吞吐
  单元。

## 用法

```bash
./scripts/ci-local.sh                        # 全部 job（fuzz job 自 CI-003 起
                                             # 并行重放——wall ≈ fuzztime+overhead
                                             # 而非 10×；各 job 实测见 «验证记录»）
./scripts/ci-local.sh test race              # 选定 job
make ci-local CI_LOCAL_JOBS="test cross"     # make 入口（job 透传）
FUZZTIME=10s ./scripts/ci-local.sh fuzz      # 缩短 fuzz 扫描
CI_LOCAL_FUZZ_PARALLEL=1 ./scripts/ci-local.sh fuzz   # 串行保真（每目标满
                                             # workers；wall = 10× fuzztime）
RELEASE_VERSION=v0.0.0-rc.1 ./scripts/ci-local.sh release   # 产物命名验证
CI_LOCAL_LOGDIR=/tmp/mylogs ./scripts/ci-local.sh           # 自定义日志目录
```

- 退出码：0 = 所选步骤全 ok；1 = 存在 FAIL（逐条列出）；2 = 参数错误。
- 日志：`$LOG_DIR/<job>.log`（每步完整输出）+ `$LOG_DIR/summary.txt`
  （ok/FAIL 汇总）。失败不中断后续 job（镜像 workflow 的
  `fail-fast: false`）。

## Job ↔ workflow 映射

| job | 来源 | 镜像步骤 |
|---|---|---|
| test | ci.yml test job（ubuntu 格） | gofmt 检查 / vet / CGO=0 构建（bin/lua·bin/luac——GOEXE 感知命名，Windows 宿主 .exe）/ CGO=0 `test -count=1 ./...` / examples 九族独立运行 |
| race | ci.yml race job | `go test -race -count=1 ./...`（CGO 默认允许——工具链用途） |
| cross | ci.yml cross-compile job | 6 目标 CGO=0 GOOS/GOARCH 构建；本地保留 per-cell 产物为证据（与 CI 的 /tmp/lua 路径的偏离——见脚本注记） |
| coverage | ci.yml coverage job | CGO=0 `-coverprofile -covermode=atomic` + `cover -func \| tail -1`（**self 口径**——§7 门槛判定 = TD-004 union 纪律，另行测量；本 job 是 CI 回归信号） |
| reference | ci.yml reference-tests job | setup-reference.sh --ci（GITHUB_ENV 模拟 + source）+ build bin/lua[.exe]（conformance 闸门前提——缺它时脚本 SKIP exit 0 空转）+ test-conformance.sh + test-differential.sh |
| fuzz | fuzz.yml（CI-003：matrix 10 单元并行） | 10 目标 × FUZZTIME（默认 120s）CGO=0——本地并行重放：CI_LOCAL_FUZZ_PARALLEL 10 默认全并发 / 4 分波 / 1 串行保真；GOMAXPROCS worker 预算 = 总 ≈ 逻辑核数（公式实测：显式 N → N workers）；全量 120s 实测 10/10 干净 wall 119s vs 串行 ~21min |
| benchmark | benchmark.yml | CGO=0 `set -o pipefail; -bench=. -benchmem -count=1 \| tee bench.txt` + 环境记录（STEP_SUMMARY 模拟） |
| release | release.yml build job + publish checksums 步骤 | 6 目标 × release.sh（VERSION 覆盖）+ checksums 镜像（376e5b2 修正后形式）+ tar.gz 完整性列表 + 宿主 smoke（lua 跑脚本 / luac 列表） |

## 本验证发现的已知缺陷（已修复）

- **release.yml publish checksums 步骤**（修复提交 376e5b2）：原
  `sha256sum *` 在 merge-multiple 下载后的 dist/ 含目标子目录
  （`golua54_<ver>_<os>_<arch>/`）时对目录报 "Is a directory"（RC=1）→
  `bash -e` 使 job 必失败。workflow 从未实跑（无 tag/远程——发布动作
  暂缓），属潜在缺陷。本地复现（模拟合并树 → RC=1 + 部分
  SHA256SUMS.txt）→ 修复（`find . -type f ! -name SHA256SUMS.txt
  -printf '%P\n' | sort | xargs -d '\n' sha256sum`——仅文件、相对名、
  确定性排序、自排除）→ 验证（RC=0，六条目含子目录内二进制）。

## 验证记录（2026-12-20 实测）

详见 PROGRESS «验证记录» 验收后验证（CI-002）条目。摘要：

- ci.yml 五 job + benchmark + release：全步 ok——release 13 步
  （六目标构建 / checksums 镜像 16 条目抽查一致 / tar.gz 结构 ×4 /
  zip fallback 照实 / 宿主 smoke / 二进制格式抽查）；test 5 步
  （28 包 0 FAIL）；cross 6 格（12 产物留存）；coverage self 口径
  82.5%（§7 门槛 = union 93.02% 另记）；reference（conformance
  EXIT=0——PASS 23 / SKIP 2 / known-expected 7 / unexpected 0——与
  FIN-007 一致；differential ok 15.5s）；benchmark 16 条；race
  28 包 0 报告。
- **fuzz job**：10×120s 保真扫描 8/10 干净；FuzzPack/FuzzBudget
  worker 资源致死（静置复现；保存输入单独重放干净；机制与实测
  → STD-013 + PROGRESS 记录；已处置 2026-12-20：0b08389 +
  768ebd2，全量重扫描 10/10 干净；CI-003 提速：并行重放 wall
  119s ≈ 10.6×——见 PROGRESS 验证记录）。
- 缺陷修复（376e5b2）：复现 RC=1 → 修正 → 验证 RC=0 在案。