# tests/conformance — 官方一致性测试（空目录说明）

本目录当前**有意为空**，是 CLAUDE.md §3 目录约定中的 conformance 锚点：

- 官方一致性电池经 `scripts/test-conformance.sh` 驱动参考实现
  （`~/code/lua-ref/`，由 `scripts/setup-reference.sh` 构建）中的官方
  5.4.9 测试套件执行，结果区分 PASS/FAIL/SKIP/UNSUPPORTED/INFRA ERROR，
  记录于 `docs/compatibility/official-tests.md`。
- 按零篡改原则（CLAUDE.md §6/§10），官方测试用例不复制入本仓库，
  故本目录不含 Go 测试文件。
- 未来若需 Go 侧的一致性分类/分析代码，落于本目录。