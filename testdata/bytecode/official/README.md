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
| t5.luac | `for i=1,3 do print(i) end` + `local x = 7` + 捕获 x 的闭包 | 217 | 37ef85cc63ce7f5df60c6b45530386f3 |
| t6.luac | 150-local 大函数（abslineinfo 锚点 pc128→line130）+ vararg 子函数 | 2078 | 27442f21efd893bc6d995355e70162f1 |
| t1s.luac | t1 源 + `luac -s`（strip 形态：source NULL、debug 四计数全 0） | 65 | 70a5969be2037134cffe9e06b3673aff |

格式实证记录（2026-12-18）：全部捕获被镜像解码器逐字节解析吻合
（header 常量、dumpSize base-128、常量 tag 0x03/0x13/0x04/0x14、子 proto
source 继承 NULL、loadDebug upvalue-names quirk）；t3 钉长字符串 tag
（LNGSTR 0x14，45 字符 > LUAI_MAXSHORTLEN 40）；t4 钉嵌套函数形态
（linedefined/lastlinedefined/locvars/lineinfo delta）；t5 钉 numeric-for
隐藏 "(for state)"×3 locvar + upvalue 名继承（x）+ t2 钉 42 走 LOADI
立即数不入 k、nil/true/false 走专用 op 不入 k；t6 钉 abslineinfo 锚点
（pc 128 → line 130）与 vararg 子 proto；t1s 钉 strip 形态（source NULL
+ debug 四计数全 0，upvalue 描述符保留）。