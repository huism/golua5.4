# 官方 Lua 5.4.9 二进制 chunk golden 语料

这些 `.luac` 文件是官方参考实现（Lua 5.4.9，按 `scripts/setup-reference.sh`
从 lua.org 源码构建）的 `luac -o` 输出，捕获于 2026-12-18。对应 `.lua`
文件为输入源 chunk。它们是**官方产物**（golden）——golua54 的 dump 输出
必须与这些捕获字节一致（TASKS «Phase 9» BC-002 验收），undump 必须能加载
它们（BC-004 验收）。**不要编辑**。如需再生：重建参考实现、重新捕获、
在本 README 记录新的 md5 与捕获日期。

| 文件 | 源 chunk | 大小（字节） | md5 |
|---|---|---|---|
| t1.luac | `return 1` | 81 | e91fb3e36934a9cf48ad5130cedb0229 |
| t2.luac | `return 1.5, "hello", 42, nil, true, false, string.rep("x", 45)` | 163 | 7087e36a779a93a48b845852a6ea36ef |
| t3.luac | `return 2147483648, 1.5, "hello", "<45 × x>"` | 168 | 2d8b5a4ca0ee5f7cf878b1577827b4e5 |
| t4.luac | `local function f(a) return a+1 end; return f(41)` | 138 | 4722339f0d56c96a7177895399e24ea8 |

格式实证记录（2026-12-18）：四份捕获均被镜像解码器逐字节解析吻合
（header 常量、dumpSize base-128、常量 tag 0x03/0x13/0x04/0x14、子 proto
source 继承 NULL、loadDebug upvalue-names quirk）；t3 钉长字符串 tag
（LNGSTR 0x14，45 字符 > LUAI_MAXSHORTLEN 40）；t4 钉嵌套函数形态
（linedefined/lastlinedefined/locvars/lineinfo delta）。