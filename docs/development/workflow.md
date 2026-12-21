# 开发指南（Development Workflow）

> 长期规则见 CLAUDE.md；本文件补充日常操作细节。

## 1. 任务循环（每个任务必须完整走过）

```text
查规范（手册/官方源码/缺陷记录）
→ 验证官方行为（差分或官方测试，记录输出）
→ 编写可暴露缺陷的测试（先失败）
→ 实现
→ 运行测试
→ 修复
→ 重构（不改变行为）
→ 文档（兼容矩阵/TASKS/PROGRESS/KNOWN_ISSUES）
→ Git commit（Conventional Commits，可构建可测试）
```

## 2. 本地命令速查

```bash
make help                 # 全部目标
make check                # fmt-check + vet + test（提交前门禁）
make build                # CGO_ENABLED=0 构建 + bin/lua[.exe] bin/luac[.exe]（GOEXE 感知命名）
make test-unit            # go test -count=1 ./...
make test-race            # go test -race ./...
make coverage             # 覆盖率 + 函数摘要
make bench                # benchmark
make fuzz FUZZTARGET=FuzzLexer FUZZTIME=30s
make test-conformance     # 官方测试套件（需参考实现；缺失时明确 SKIP）
make test-differential    # 差分测试（同上）
make ci-local             # GitHub CI 流程本地重放（scripts/ci-local.sh；详见 ci-local.md）
```

## 3. 官方参考实现（差分/一致性）

- 位置：仓库外 `~/code/lua-ref/`（重建：`./scripts/setup-reference.sh`）。
- 核验记录：`docs/compatibility/upstream.md`（URL/SHA256/构建参数）。
- 用途边界：仅开发测试、差分、生成测试数据；不进入生产代码路径。
- 参考二进制路径可通过环境变量覆盖：
  `GOLUA54_REF_LUA=/path/to/lua GOLUA54_REF_LUAC=/path/to/luac`。
- Windows 原生 conformance 形态：登记宿主依赖族（`EXIT 1` 且
  `unexpected FAIL: 0` 为健康判据；helper 单元需 gcc/make——CI 独有，
  WSL/Linux 侧承载全保真核验 EXIT 0）——环境/使用/差异：
  `docs/compatibility/official-tests.md` §8 + guide tools-debugging。
- 差分脚本约定：同一脚本分别喂给官方与 golua54，比较
  stdout/stderr/exit code/错误类别；仅规范化地址、未定义顺序、
  时间、平台信息、非固定随机数。harness = Go 差分电池
  `tests/differential/`（输入语料 `testdata/scripts/<family>/`；
  参考缺失时逐测试诚实 SKIP）；`scripts/test-differential.sh`
  为其入口。失败工件留测试日志，最小复现钉为回归用例
  （cases/ shell runner 未落地，2026-12-19 评估弃用——CI-001）。

## 4. 测试数据与 golden

- `testdata/lexer/`：词法 fuzz 种子语料（`tests/fuzz` 引用，小体积入库）。
- `testdata/bytecode/`：字节码 golden——`official/` 为官方 5.4.9 luac
  生成的字节码样本（标注生成命令与官方版本，见其 README），由
  `internal/bytecode` dump 互操作测试引用。
- parser/compiler 阶段期望值内联于测试用例（无独立 testdata 目录）。
- `testdata/scripts/`：差分用 Lua 脚本（标注期望来源；按标准库分族，
  io_lib 含 adir 空目录夹具——语料脚本以相对路径引用，.gitkeep 保留）。
- golden 更新必须经人工确认差异原因，不得静默刷新。

## 5. Fuzz 约定

- 目标命名：`Fuzz<Component>`；现行十靶（tests/fuzz/，FZ-001
  对齐完毕——SECURITY.md 声称逐项一致）：FuzzLexer（词法，含
  源码数字字面量）、FuzzParser（语法）、FuzzNumeric（字符串→
  数字转换，tonumber 机械）、FuzzCompiler（源→字节码管线）、
  FuzzChunkLoad（字节码解码/校验）、FuzzPattern（模式引擎
  find/match/gmatch/gsub，带步数预算）、FuzzPack（pack/unpack）、
  FuzzUTF8（utf8 库）、FuzzTable（表）、FuzzBudget（VM +
  资源预算）。
- 本地短扫：`make fuzz FUZZTARGET=FuzzLexer FUZZTIME=30s`；
  定时全靶扫：`.github/workflows/fuzz.yml`（每周，crasher 失败
  job，CI-001）。
- 种子语料入库（小体积）；崩溃语料转回归用例（tests/regression +
  TASKS 登记），fuzz 缓存（$GOCACHE/fuzz）不入库（.gitignore 已排除）。
- VM fuzz 必须带资源预算（指令数/内存），防止无界运行。

## 6. 提交规范

- Conventional Commits：`feat|fix|test|docs|refactor|perf|chore|build|ci`，
  scope 用包/模块名（lexer、parser、vm、table、stdlib-string...）。
- 小粒度、可构建、可测试；修复必附回归测试。
- 提交前：`make check`；涉及语言行为：跑相关差分。
- 不提交：构建产物、临时文件、密钥、官方参考实现本体、fuzz 缓存。

## 7. 文档维护点

| 文档 | 更新时机 |
|---|---|
| docs/TASKS.md | 任务状态变化时（TODO→IN_PROGRESS→DONE/BLOCKED） |
| docs/PROGRESS.md | 阶段结束/上下文不足/阻塞前（§31 格式） |
| docs/KNOWN_ISSUES.md | 发现缺陷/差异/技术债时 |
| docs/compatibility/*.md | 每特性完成/差异确认时 |
| CHANGELOG.md | 每个面向用户的变化 |
| docs/adr/ | 设计决策变化（新增或修订，不改写历史） |
| docs/manual/*.md | 实现面变化（API/CLI/标准库函数面/语法），或官方 TOC 对应章节需新增时 |
| docs/guide/** | 用户指南内容变化——中英双版必须同步更新（zh-CN/ 与 en/ 话题结构一致）；API/CLI 签名变化同步实现面 |
| docs/manual/en/ + docs/api/en/ | 实现面变化时英文译本随中文版同步更新（DOC-005）；结构同构（标题/表格/代码块计数一致） |