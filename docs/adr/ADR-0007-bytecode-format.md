# ADR-0007: 字节码——Lua 5.4 兼容 Binary Chunk 读写/验证/反汇编，双向互操作

- **Status**: Accepted
- **Date**: 2026-12-12

## Context

主提示词 §11：实现 Binary Chunk Reader/Writer、Header 校验、
Disassembler、Validator、`string.dump`、`load` 二进制模式、`luac` 输出；
**双向验证**：官方 luac 字节码在本项目执行、本项目字节码在官方 Lua 执行；
无需逐指令完全相同，不假设跨平台/数值配置/版本无条件兼容；
非法 Chunk 不得导致 Go panic、越界、非法跳转、寄存器访问或无界分配；
安全验证不等于允许任意不可信代码安全运行。

Lua 5.4 chunk 格式要点（以官方 `src/ldump.c`/`lundump.c` 为行为基准，
不移植代码）：header（`\x1BLua` + 版本 0x54 + 格式号 +  endian +
int size + size_t size + Instruction size + luai_numsize + integer 对齐
等校验字段）、函数原型树（指令、常量、upvalue 描述、调试信息、
行号映射）、整数/浮点/字符串序列化。

## Decision

- **格式**：与官方 5.4.9 binary chunk **字节级兼容**（同版本、同端序、
  同整数宽度前提下）。实现独立 Reader/Writer（纯 Go，不读官方代码行，
  以手册 + 官方行为差分确立格式）。
- **Header 校验**：签名、版本（仅接受 5.4 系列且格式号/指令大小/
  数值宽度匹配当前构建配置）、端序、整数宽度、`luac` 的
  `-s/-l` 无关字段；不匹配 → 明确错误（"bad binary chunk prefix/version/..."
  类消息与官方对齐并记录差异）。
- **Validator**：加载前完整校验——每原型的指令数、常量索引范围、
  upvalue 引用、跳转目标在指令范围内、寄存器索引不越界、
  参数/栈使用声明、字符串长度上限、原型深度上限（防递归栈溢出）、
  无界分配防护（常量/原型数量上限可配置，SEC 预算）。
  校验失败一律返回错误，**绝不** panic/越界/非法跳转。
- **Disassembler**：`luac -l [-l]` 风格反汇编，指令清单与操作数字段
  名称与官方一致（从官方 lopcodes.h 建立清单文档，不移植代码）。
- **Writer**：`string.dump(f, strip)`、`luac -o out`、`load(data, "b")`。
  strip 模式去除调试信息（行号/局部变量名）语义与官方对齐。
- **双向互操作测试**（Phase 9 验收核心）：
  1. 官方 `luac` 生成的 chunk → golua54 `load`/VM 执行，输出与官方一致；
  2. golua54 生成的 chunk → 官方 `lua` 执行，输出一致；
  3. 矩阵覆盖：整数/浮点常量、字符串（含 NUL/二进制）、多原型、
     upvalue、vararg、尾调用、调试信息有无。
- **平台边界**：跨平台/跨数值配置（int 宽度、float 表示）不保证兼容；
  header 校验字段负责拒绝不匹配 chunk 并给出明确错误。文档记录
  「无需逐指令完全相同」——同一源码两次编译的指令序列允许差异
  （只要语义一致），但 header/原型结构必须合规。
- **非法输入安全**：fuzz 目标 `FuzzBytecode`（解码器 + 验证器），
  语料入库；崩溃 → 回归语料 + TASKS。

## Alternatives

- 自定义字节码格式：拒绝（失去官方互操作与调试语义兼容目标）。
- 直接移植官方 C 序列化代码：拒绝（§3 禁止复制大量第三方实现；
  以行为差分确立格式等价）。

## Consequences

- 正面：Phase 9 双向互操作可验证；调试工具链（行号、局部变量）
  与官方生态对齐。
- 负面：格式字段繁多，校验器复杂度高；需要官方 luac 样本库
  （testdata/bytecode/upstream/）。
- 风险：官方未来补丁版本格式微调 → 以固定 5.4.9 为基准，
  其他 5.4.x 差异记录于兼容矩阵。

## Validation

- 单元测试：header 各字段篡改 → 明确拒绝；原型/常量/指令边界 fuzz。
- 差分：官方 luac 样本集执行结果一致；golua54 dump → 官方 lua 执行一致。
- 反汇编 golden 测试（指令助记符与操作数字段）。
- 非法 chunk 语料库无 panic（fuzz + 回归）。