# Specifications — 规范与清单文档

本目录存放从**固定官方基准（Lua 5.4.9）**建立的规范清单与内部规格：

- `opcodes.md`（Phase 4 起）：完整 Opcode 清单——每条指令的定义、
  参数编码、编解码、执行语义、边界检查、测试与兼容记录。
  来源：官方 `src/lopcodes.h`、`src/lvm.c`、手册 §6.8.1（luac 列表）、
  官方缺陷记录。**从官方源码建立清单，不移植代码**（主提示词 §3/§11）。
- `bytecode-format.md`（Phase 9 起）：Binary chunk 字段级规格
  （header、原型、常量、调试信息），以官方 ldump/lundump 行为为基准
  差分确立，见 ADR-0007。
- `error-messages.md`（Phase 2 起）：错误消息对照表
  （golua54 消息 vs 官方 5.4.9 消息，差异登记），见 ADR-0008。
- `numerics.md`（Phase 3 起）：数值语义规格（整数回绕、整除/模、
  位运算、移位、浮点转换、比较、特殊值），差分基准记录。

规则：清单文档必须标注来源与核验日期；状态「已核验」须附证据
（测试/差分输出位置）。