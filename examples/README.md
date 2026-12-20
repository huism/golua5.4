# examples — 可独立运行的示例族

每个子目录是一个独立的 `main` 包，可单独 `go run` 验证（CI test job 的
examples 步逐族独立运行——任何一族非零退出即 CI 失败）。

## 自验证契约（API-004 模式）

所有示例族共享同一自验证 harness 形态：

- 每个探针（probe）携带**登记的预期结果**——官方口径（Lua 5.4.9 手册/
  上游源码）或本仓库登记口径（ADR、limits/hook/load 等包的注册语义与
  测试基准），不是任意的演示输出；
- 每探针打印 `[ok]` 或 `[FAIL]`（含失配细节；**sandbox 例外**：其
  harness 打印 ALLOWED/blocked 判定行——退出码契约与
  `All probes matched` 尾行同共享，仅输出形态不同）；
- 任一探针失配 → 进程退出码非零（CI 失败），全部匹配 → 打印
  `All probes matched their registered outcomes.` 并以 0 退出。

示例即文档：新增断言必须对应已登记语义；探针失配时先核对登记口径
（错误消息、持续性、豁免、装饰规则），不得放宽断言迁就实现。

## 示例族索引（9 族）

| 族 | 覆盖内容 | 运行 |
|---|---|---|
| embedding | 生命周期/执行/栈 API/错误边界/并行多 State/关闭后契约 | `go run ./examples/embedding` |
| native_function | Register/NewFunction/多返回/vararg/错误通道 | `go run ./examples/native_function` |
| userdata | payload 往返/metatable/身份/登记拒绝 | `go run ./examples/userdata` |
| coroutine | Lua 侧管线 + Go 句柄/yield 契约/CloseThread | `go run ./examples/coroutine` |
| sandbox | 能力裁剪全类探针 + 预算（SEC-003） | `go run ./examples/sandbox` |
| limits | 资源预算全类探针 + 持续性/豁免口径（SEC-001/002，API-005） | `go run ./examples/limits` |
| context | WithContext 取消语义/轮询口径/协程挂起（API-003，API-005） | `go run ./examples/context` |
| hook | SetHook 事件词表/Debug 视图/错误通道/协程继承（API-005） | `go run ./examples/hook` |
| loading | LoadString·LoadFile·LoadReader/PCall/错误对象/dump 往返（API-005） | `go run ./examples/loading` |

## 运行方式

```bash
CGO_ENABLED=0 go run ./examples/<family>   # 纯 Go 构建（与 CI 一致）
go run ./examples/<family>                 # 各族均可独立运行
```

新族必须：遵循自验证 harness 形态（`check` + 非零退出）；接入
`.github/workflows/ci.yml` 的 examples 步与 `scripts/ci-local.sh` 的
`job_test` examples 链；在本索引与 `docs/api/README.md` 示例清单登记。