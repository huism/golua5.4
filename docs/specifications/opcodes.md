# Opcode 清单 — Lua 5.4.9 指令集（golua54）

> **状态**：编码/解码（internal/bytecode）与反汇编（CMP-002）已实现并核验；
> **Phase 4 核心执行已实现**（VM-001..005，internal/vm，docs/TASKS.md，截至
> 2026-12-14；逐 opcode 见 §3「执行」列，执行模型见 §9）。**函数元方法调用
> 已实现**（VM-007，2026-12-14：callTMres/callTM 经官方 push 协议执行，
> __call 链经 runtime.ResolveCallChain，KI-023 已解决）。**`<close>` codegen
> 已实现**（CMP-008，2026-12-14：localStat toclose 簿记 + checktoclose 的
> OP_TBC 发射，lparser.c:1719-1767；needclose → RETURN k=1、`<close>` 作用域
> 内尾调用抑制 lparser.c:1826、块退出 CLOSE）。**`<close>`/TBC 运行时执行
> 已实现**（VM-008，2026-12-14：internal/runtime/tbc.go——tbclist 索引列表、
> NewTbcUpvalue（ordering panic/l_isfalse skip/checkclosemth + namer geometry
> fallback）、luaF_close tbc 部分 LIFO __close 链（CloseUpvalues 先行）、
> prepcallclosemth 放置（CloseTop errobj 恒 nil / 错误路径 errobj = 边界对象）、
> luaD_closeprotected 替换重试（pcall.go 错误路径重排）、OP_TBC/OP_CLOSE/
> RETURN k=1/TFORPREP/TAILCALL guard 接线；KI-025 已解决）。goto/label
> codegen 已实现（CMP-007，2026-12-14）。
> **基准**：Lua 5.4.9 固定官方源码（~/code/lua-ref/lua-5.4.9-src/lua-5.4.9/src/）。
> **来源**：`lopcodes.h`（枚举/格式/字段/语义注释/Notes）、`lopcodes.c`（luaP_opmodes 表）、
> `lvm.c`（执行语义、k 位角色、EXTRAARG 读取）、`luac.c`（列表格式）、
> `ltm.h`/`ltm.c`（元方法事件名）、`ldebug.c`（行号解析）、`lparser.c`/`lcode.c`（发射上下文）。
> **核验日期**：2026-12-13。
> **证据**：见 §7（单元 golden、差分逐字节对照、提取交叉核对、覆盖率实测）。
> 本清单从官方源码建立，**不移植代码**（主提示词 §3/§11；ADR-0001/ADR-0007）。

---

## 1. 指令字编码

32 位无符号字（官方 `Instruction`，lopcodes.h:26）。位编号为官方编号（低位在右）：

```text
 bit:  31        25 24       16 15      8 7      0
       ┌───────────┬──────────┬──────────┬────────┐
 iABC: │    C      │    B     │k│   A    │  op    │
 iABx: │         Bx (17)      │    A     │  op    │
 iAsBx:│        sBx (17)      │    A     │  op    │
 iAx:  │           Ax (25)          │  op          │  ← Ax 从 bit 7 起
 isJ:  │           sJ (25)          │  op          │  ← sJ 从 bit 7 起
       └───────────┴──────────┴──────────┴────────┘
```

| 字段 | 位 | 宽度 | 说明 |
|---|---|---|---|
| op | 0..6 | 7 | opcode 枚举值（0..82） |
| A | 7..14 | 8 | 主寄存器/目标 |
| k | 15 | 1 | 标志位（角色随 opcode 而异，见 §2.3） |
| B | 16..23 | 8 | 第二操作数（可为 sB，偏移 127） |
| C | 24..31 | 8 | 第三操作数（可为 sC，偏移 127；可为 RK 键） |
| Bx | 15..31 | 17 | 无符号大操作数（iABx） |
| sBx | 15..31 | 17 | 有符号（iAsBx，偏置存储） |
| Ax | 7..31 | 25 | 无符号超大操作数（iAx） |
| sJ | 7..31 | 25 | 有符号跳转偏移（isJ，偏置存储） |

### 1.1 格式（官方 enum OpMode，lopcodes.h:32）

`iABC=0`、`iABx=1`、`iAsBx=2`、`iAx=3`、`isJ=4` →
golua54 `bytecode.ModeABC..ModeSJ`（数值一致）。
分布（luaP_opmodes 表逐项核对，lopcodes.c:18）：**72 iABC、7 iABx**
（LOADK/LOADKX/FORLOOP/FORPREP/TFORPREP/TFORLOOP/CLOSURE）、
**2 iAsBx**（LOADI/LOADF）、**1 iAx**（EXTRAARG）、**1 isJ**（JMP）。
注意 **LOADKX 是 iABx（Bx=0）**，不是 iAx：其大索引存放在*下一条*
OP_EXTRAARG 字的 Ax 中（lvm.c:1213-1219 `rb = k + GETARG_Ax(*pc); pc++`）。

### 1.2 限值与偏移（lopcodes.h:60-101）

| 常量 | 值 | 备注 |
|---|---|---|
| MAXARG_A / MAXARG_B / MAXARG_C | 255 | NO_REG = MAXARG_A（lopcodes.h:180） |
| MAXARG_Bx | 131071 | 2^17 − 1 |
| OFFSET_sBx | 65535 | = MAXARG_Bx >> 1（**下取整**）；sBx ∈ [−65535, 65536] |
| MAXARG_Ax / MAXARG_sJ | 33554431 | 2^25 − 1 |
| OFFSET_sJ | 16777215 | = MAXARG_sJ >> 1；sJ ∈ [−16777215, 16777216] |
| OFFSET_sC | 127 | = MAXARG_C >> 1；sB/sC ∈ [−127, 128] |

有符号字段**偏置存储**：`sBx = raw − OFFSET_sBx`、`sJ = raw − OFFSET_sJ`、
`sB/sC = raw − OFFSET_sC`。sB 与 sC 共用 OFFSET_sC：官方
`GETARG_sB(i) = sC2int(GETARG_B(i))`（lopcodes.h:129）。
JMP 的 k 位恒 0（isJ 格式中 bit 15 属于 sJ 字段；`luaK_jump` 传 k=0，lcode.c:200-202）。

## 2. 编解码（golua54 ↔ 官方宏）

### 2.1 存取映射（internal/bytecode/instruction.go）

| 官方（lopcodes.h） | golua54 |
|---|---|
| `GET_OPCODE` / `SET_OPCODE` | `Instruction.Opcode()` / 构造器 |
| `GETARG_A` / `GETARG_B` / `GETARG_C` | `A()` / `B()` / `C()` |
| `GETARG_k` / `TESTARG_k` | `K()` |
| `GETARG_Bx` | `Bx()` |
| `GETARG_sBx` / `SETARG_sBx` | `SBx()` / `NewAsBx` |
| `GETARG_sB` / `GETARG_sC` | `SB()` / `SC()` |
| `GETARG_Ax` | `Ax()` / `NewAx` |
| `GETARG_sJ` / `SETARG_sJ` | `SJ()` / `NewSJ` |
| `CREATE_ABCk/ABx/Ax/sJ` | `NewABC/NewABx/NewAsBx/NewAx/NewSJ` |

官方 `GETARG_B/C/k` 带 `check_exp(checkopm(i, iABC))`（release 编译掉断言，
仍按位读取）；golua54 存取器为纯位运算 + 字段掩码，与官方 release 行为一致，
格式合法性由校验器（BC 任务族）负责拒绝畸形字。

### 2.2 RK 键约定（RKC，lvm.c:1079）

```c
#define RKC(i)  ((TESTARG_k(i)) ? k + GETARG_C(i) : s2v(base + GETARG_C(i)))
```

即 **k 位本身**选择 C 字段语义：k=1 → `K[C]`（常量池索引）；k=0 → `R[C]`（寄存器）。
适用 SETTABUP/SETTABLE/SETI/SETFIELD/SELF 的 C 字段（lopcodes.h 写作 RK(C)）。

### 2.3 k 位的五种角色（lvm.c 逐 case 核对）

| 角色 | opcode | 官方出处 |
|---|---|---|
| 条件跳转取反（`if (cond ~= k) pc++`） | EQ/LT/LE/EQK/EQI/LTI/LEI/GTI/GEI/TEST/TESTSET | docondjump（lvm.c:1107）、比较融合路径（lvm.c:845-853，含 CIST_LEQ 以 `<` 实现 `<=` 的技巧） |
| RKC 键选择（K[C] vs R[C]） | SETTABUP/SETTABLE/SETI/SETFIELD/SELF | lvm.c:1079 |
| 元方法操作数交换（flip） | MMBINI/MMBINK | lvm.c:1533/1543 |
| EXTRAARG 参与 | NEWTABLE（k=1 ⟺ Ax≠0，lvm.c:1376 断言）、SETLIST | lvm.c:1376-1381、1863-1865 |
| 存在打开的 upvalue → 调用/返回前关闭 | TAILCALL（`luaF_closeupval`）、RETURN（`luaF_close`） | lvm.c:1710、1731 |

其余 iABC opcode 的 k 恒 0（官方 `CREATE_ABCk` 调用方传 0）。
条件跳转集合与 golua54 `bytecode.condJumpOps`（`IsCondJump()`）一致，
golden 核对（opcodes_test.go TestCondJumpOps）。

## 3. Opcode 全集清单（83 条）

执行状态图例（截至 2026-12-14，VM-006 签核）：
- 下方「执行」列是**实现该 opcode 的任务标注**（排期标注，不是完成声明；
  执行模型详见 §9）。已实现：分派循环 + 帧准备（PrecallLua）+
  OP_RETURN/RETURN0/RETURN1 帧恢复（VM-001）；算术/比较/跳转/表/CONCAT
  全家族 + MMBIN* 查找与错误路径（VM-002）；调用/循环/closure/vararg/
  upvalue/SETLIST 家族 + GETUPVAL/SETUPVAL/CLOSE + RETURN/TAILCALL k=1
  打开 upvalue 关闭（VM-003）；错误展开与装饰（VM-004）；端到端程序语料
  （VM-005）。编码/解码（CMP-001）与反汇编显示（CMP-002，golden 覆盖
  全部 83 条分支）已实现核验。
- VM-008（2026-12-14）起官方 opcode 枚举**全部有处理器**（83/83 经脚本
  交叉核实）：枚举外的 code word 属 malformed 代码，报 *ErrIllegalInstruction
  （dispatch default 分支）。`<close>`/TBC 运行时执行已实现（KI-025 已解决）；
  `P5` = Phase 5 边界标注（历史）。未实现执行在 VM 中必须明确报错
  （CLAUDE.md §6/§10），不伪装成功。`<close>` codegen 已实现（CMP-008，2026-12-14）：opcode #55 由
  localStat checktoclose 发射（lparser.c:1719-1725/1767，reglevel(toclose) =
  变量自身寄存器），generic for 的 tbc 槽簿记（marktobeclosed，lparser.c:
  1615）自 CMP-005 起已在。
  函数元方法调用已实现（VM-007，2026-12-14）：元方法操作数族经
  callTMres/callTM（官方 push 协议 + savestate/ProtectNT 位点对齐），
  __call 链经 runtime.ResolveCallChain（tryfuncTM 镜像，KI-023 已解决），
  死路报 "attempt to call a X value" + funcnamefromcode 镜像后缀（callerr.go）。
  goto/label codegen
  已实现（CMP-007，2026-12-14）：前向跳转记为 pending goto、由
  createlabel 解析；后向跳转立即 patch，离开变量作用域时先发 CLOSE。

语义列为官方 lopcodes.h 注释的直译/转写（寄存器记号原样保留）。

| # | 助记符 | 格式 | 操作数 | 语义 | 边界与要点 | 执行 |
|---|---|---|---|---|---|---|
| 0 | MOVE | iABC | A B | R[A] := R[B] | A/B 寄存器范围 | VM-002 |
| 1 | LOADI | iAsBx | A sBx | R[A] := sBx | sBx 编码范围；无运行期边界 | VM-002 |
| 2 | LOADF | iAsBx | A sBx | R[A] := (float)sBx | 同上 | VM-002 |
| 3 | LOADK | iABx | A Bx | R[A] := K[Bx] | Bx < sizek（编译器保证；校验器核查） | VM-002 |
| 4 | LOADKX | iABx | A（Bx=0） | R[A] := K[Ax(下一条 EXTRAARG)] | 下一条**必为** OP_EXTRAARG（lopcodes.h Notes）；Ax < sizek | VM-002 |
| 5 | LOADFALSE | iABC | A | R[A] := false | — | VM-002 |
| 6 | LFALSESKIP | iABC | A | R[A] := false; pc++ | 条件→布尔转换：跳过下一条 LOADTRUE（Notes (*)） | VM-002 |
| 7 | LOADTRUE | iABC | A | R[A] := true | — | VM-002 |
| 8 | LOADNIL | iABC | A B | R[A]..R[A+B] := nil | A+B 寄存器范围 | VM-002 |
| 9 | GETUPVAL | iABC | A B | R[A] := UpValue[B] | B < sizeupvalues | VM-003 |
| 10 | SETUPVAL | iABC | A B | UpValue[B] := R[A] | B < sizeupvalues | VM-003 |
| 11 | GETTABUP | iABC | A B C | R[A] := UpValue[B][K[C]] | B < sizeupvalues；__index 元方法执行（VM-007，finishget 函数分支） | VM-002（调用→VM-007） |
| 12 | GETTABLE | iABC | A B C | R[A] := R[B][R[C]] | 寄存器范围；__index 元方法执行（VM-007） | VM-002（调用→VM-007） |
| 13 | GETI | iABC | A B C | R[A] := R[B][C] | 整数键快路径（luaV_fastgeti） | VM-002 |
| 14 | GETFIELD | iABC | A B C | R[A] := R[B][K[C]] | K[C] 范围；__index 元方法执行（VM-007） | VM-002（调用→VM-007） |
| 15 | SETTABUP | iABC | A B C k | UpValue[A][K[B]] := RK(C) | k 选 RKC（§2.2）；__newindex 元方法执行（VM-007，finishset 函数分支，返回值忽略） | VM-002（调用→VM-007） |
| 16 | SETTABLE | iABC | A B C k | R[A][R[B]] := RK(C) | 整数键快路径；__newindex 元方法执行（VM-007） | VM-002（调用→VM-007） |
| 17 | SETI | iABC | A B C k | R[A][B] := RK(C) | 整数键 | VM-002 |
| 18 | SETFIELD | iABC | A B C k | R[A][K[B]] := RK(C) | __newindex 元方法执行（VM-007） | VM-002（调用→VM-007） |
| 19 | NEWTABLE | iABC | A B C k | R[A] := {}（B: log2(哈希)+1；C: 数组大小） | k=1 → 数组 += Ax(EXTRAARG)*256；下一条必为 EXTRAARG（Notes）；k=1 ⟺ Ax≠0（lvm.c:1376）；容量上限 → 内存错误；golua54 忽略尺寸提示（table 包按需增长，capacity-hint 近似，不可观测）但 EXTRAARG 字仍消费并校验（官方无条件读 *pc，pc++） | VM-002 |
| 20 | SELF | iABC | A B C k | R[A+1] := R[B]; R[A] := R[B][RK(C)] | 方法调用基址（self 拷贝先于查找，lvm.c:1390-1396）；__index 元方法执行（VM-007） | VM-002（调用→VM-007） |
| 21 | ADDI | iABC | A B sC | R[A] := R[B] + sC | 数值语义见 specifications/numerics.md | VM-002 |
| 22 | ADDK | iABC | A B C | R[A] := R[B] + K[C] | 同上 | VM-002 |
| 23 | SUBK | iABC | A B C | R[A] := R[B] − K[C] | 同上 | VM-002 |
| 24 | MULK | iABC | A B C | R[A] := R[B] * K[C] | 同上 | VM-002 |
| 25 | MODK | iABC | A B C | R[A] := R[B] % K[C] | 整除/模语义 numerics.md | VM-002 |
| 26 | POWK | iABC | A B C | R[A] := R[B] ^ K[C] | 幂（浮点） | VM-002 |
| 27 | DIVK | iABC | A B C | R[A] := R[B] / K[C] | 浮点除 | VM-002 |
| 28 | IDIVK | iABC | A B C | R[A] := R[B] // K[C] | 地板整除；除零 → 错误消息对齐官方 | VM-002 |
| 29 | BANDK | iABC | A B C | R[A] := R[B] & K[C] | 位运算（整数强制转换） | VM-002 |
| 30 | BORK | iABC | A B C | R[A] := R[B] \| K[C] | 同上 | VM-002 |
| 31 | BXORK | iABC | A B C | R[A] := R[B] ~ K[C] | 同上 | VM-002 |
| 32 | SHRI | iABC | A B sC | R[A] := R[B] >> sC | sC 右移 | VM-002 |
| 33 | SHLI | iABC | A B sC | R[A] := sC << R[B] | sC 左移 | VM-002 |
| 34 | ADD | iABC | A B C | R[A] := R[B] + R[C] | 快路径失败 → 落入下一条 MMBIN（Notes） | VM-002 |
| 35 | SUB | iABC | A B C | R[A] := R[B] − R[C] | 同上 | VM-002 |
| 36 | MUL | iABC | A B C | R[A] := R[B] * R[C] | 同上 | VM-002 |
| 37 | MOD | iABC | A B C | R[A] := R[B] % R[C] | 同上 | VM-002 |
| 38 | POW | iABC | A B C | R[A] := R[B] ^ R[C] | 同上 | VM-002 |
| 39 | DIV | iABC | A B C | R[A] := R[B] / R[C] | 同上 | VM-002 |
| 40 | IDIV | iABC | A B C | R[A] := R[B] // R[C] | 同上 | VM-002 |
| 41 | BAND | iABC | A B C | R[A] := R[B] & R[C] | 同上 | VM-002 |
| 42 | BOR | iABC | A B C | R[A] := R[B] \| R[C] | 同上 | VM-002 |
| 43 | BXOR | iABC | A B C | R[A] := R[B] ~ R[C] | 同上 | VM-002 |
| 44 | SHL | iABC | A B C | R[A] := R[B] << R[C] | 同上 | VM-002 |
| 45 | SHR | iABC | A B C | R[A] := R[B] >> R[C] | 同上 | VM-002 |
| 46 | MMBIN | iABC | A B C | 对 R[A]、R[B] 调用第 C 号元方法 | 事件名见 §4；VM-002 实现查找/链跟随/错误路径（callerror 事件名当前指令，探针核实）；函数元方法调用执行（VM-007，tryBinTM → callTMres，结果写 RA(pi)） | VM-002（调用→VM-007） |
| 47 | MMBINI | iABC | A sB C k | 对 R[A]、sB 调用第 C 号元方法 | k=1 → flip（交换操作数）；同上（调用执行 VM-007，tryBinITM） | VM-002（调用→VM-007） |
| 48 | MMBINK | iABC | A B C k | 对 R[A]、K[B] 调用第 C 号元方法 | k=1 → flip；同上（调用执行 VM-007，tryBinAssocTM） | VM-002（调用→VM-007） |
| 49 | UNM | iABC | A B | R[A] := −R[B] | 类型错误消息对齐官方；__unm 回退执行（VM-007，tryBinTM(rb, rb)，lvm.c:1560） | VM-002（调用→VM-007） |
| 50 | BNOT | iABC | A B | R[A] := ~R[B] | __bnot 回退执行（VM-007，lvm.c:1571） | VM-002（调用→VM-007） |
| 51 | NOT | iABC | A B | R[A] := not R[B] | 无元方法 | VM-002 |
| 52 | LEN | iABC | A B | R[A] := #R[B] | __len 执行（VM-007，objlen：TM 收同一对象两次，lvm.c:704-706） | VM-002（调用→VM-007） |
| 53 | CONCAT | iABC | A B | R[A] := R[A]..…..R[A+B−1] | B≥2 拼接；__concat 执行（VM-007，tryconcatTM：ProtectNT 位点无 savestate，结果替换首操作数槽后 fall-through 续行，lvm.c:651-692）；消息对齐官方 concat 家族 | VM-002（调用→VM-007） |
| 54 | CLOSE | iABC | A | 关闭所有 ≥ R[A] 的 upvalue | 作用域结束/open upvalue；CMP-006 发射点；执行 = 完整链：CloseUpvalues 先行（lfunc.c:228）+ tbc 部分 LIFO __close（VM-008，tbc.go Close——重读表头再入安全、pop 先于 call） | VM-003（tbc→VM-008） |
| 55 | TBC | iABC | A | 标记变量 A「待关闭」（<close>） | codegen 已发射（CMP-008：localStat checktoclose，lparser.c:1719-1725/1767 — reglevel(toclose) = 变量自身寄存器；marktobeclosed → needclose → RETURN k=1；重复 `<close>` 检查 backstop lparser.c:1741-1743）；运行时已实现（VM-008：execTbc → NewTbcUpvalue——ordering violation level ≤ head → panic（lfunc.c:170 lua_assert 严格，ADR-0008 case (a)）、l_isfalse skip、checkclosemth __close 校验 + namer geometry fallback "(temporary)"/"(C temporary)"/"?"（luaG_findlocal 镜像）；tbclist 索引列表，官方 delta 链 = C union overlay 伪象 lobject.h:151-157） | VM-008 |
| 56 | JMP | isJ | sJ | pc += sJ | 目标 ∈ [0, sizecode)；sJ ±16M；k 位恒 0（§1.2） | VM-002 |
| 57 | EQ | iABC | A B k | if ((R[A] == R[B]) ~= k) then pc++ | k 取反；__eq 执行（VM-007，equalobj：恒等先行 → t1 → t2，!isfalse 结果，lvm.c:577-626） | VM-002（调用→VM-007） |
| 58 | LT | iABC | A B k | if ((R[A] < R[B]) ~= k) then pc++ | 比较语义 numerics.md；__lt 执行（VM-007，callOrderTM）；CIST_LEQ yield 续行 = Phase 6 | VM-002（调用→VM-007） |
| 59 | LE | iABC | A B k | if ((R[A] <= R[B]) ~= k) then pc++ | 官方以 LT + CIST_LEQ 实现（lvm.c:845-853）；__le 执行（VM-007，含 LE→LT 回退 '!(p2 < p1)'，ltm.c:211）；CIST_LEQ yield 续行 = Phase 6 | VM-002（调用→VM-007） |
| 60 | EQK | iABC | A B k | if ((R[A] == K[B]) ~= k) then pc++ | K[B] 范围；**raw 比较，无元方法**（luaV_rawequalobj，lvm.c:1627-1633；funcnamefromcode 亦无 EQK 臂，ldebug.c:649） | VM-002 |
| 61 | EQI | iABC | A sB k | if ((R[A] == sB) ~= k) then pc++ | sB 立即数比较 | VM-002 |
| 62 | LTI | iABC | A sB k | if ((R[A] < sB) ~= k) then pc++ | 同上；__lt 执行（VM-007，callOrderITM，isfloat → float 包装） | VM-002（调用→VM-007） |
| 63 | LEI | iABC | A sB k | if ((R[A] <= sB) ~= k) then pc++ | 同上；__le 执行（VM-007，含 LE→LT 回退） | VM-002（调用→VM-007） |
| 64 | GTI | iABC | A sB k | if ((R[A] > sB) ~= k) then pc++ | 同上；__lt 执行（VM-007，flip 交换操作数） | VM-002（调用→VM-007） |
| 65 | GEI | iABC | A sB k | if ((R[A] >= sB) ~= k) then pc++ | 同上；__le 执行（VM-007，flip + LE→LT 回退） | VM-002（调用→VM-007） |
| 66 | TEST | iABC | A k | if (not R[A] == k) then pc++ | 真值测试（nil/false 为假） | VM-002 |
| 67 | TESTSET | iABC | A B k | if (not R[B] == k) then pc++ else R[A] := R[B] | 短路且产值（a = b or c，Notes） | VM-002 |
| 68 | CALL | iABC | A B C | R[A],...,R[A+C−2] := R[A](R[A+1],...,R[A+B−1]) | B==0 → B = top−A；C==0 → 全部结果并置 top（Notes）；栈布局 ldo.c precall；非函数 → __call 链（VM-007，ResolveCallChain：原值上移为首参数，ldo.c:438-450） | VM-003（链→VM-007） |
| 69 | TAILCALL | iABC | A B C k | return R[A](R[A+1],...,R[A+B−1]) | C = nparams1（vararg 帧 func 恢复，lvm.c:1702）；k=1 → 先关 upvalue + pending tbc guard（TbcHead ≥ base → illegal "pending to-be-closed variable at or above the tail-call base"，lvm.c:1710-1715 lua_assert 镜像；compiler codegen 抑制 lparser.c:1826；VM-008）；KI-015 复核（VM-003）；非函数 → __call 链 + narg1 重推导（VM-007，ldo.c:596-601） | VM-003（链→VM-007） |
| 70 | RETURN | iABC | A B C k | return R[A],...,R[A+B−2] | B==0 → 返回至 top（Notes）；C = nparams1（lvm.c:1739）；k=1 → top lift 至 ci.Top + 完整关闭链（CloseUpvalues 先行 + tbc 部分 LIFO __close，CLOSEKTOP 放置 errobj 恒 nil；lvm.c:1724-1744 + lfunc.c:147-150；VM-008；失败 __close 经保护边界替换重试）；帧恢复机制 VM-001；k=1 标记（needclose → luaK_finish 全函数 RETURN/TAILCALL 置 k，lcode.c:1847-1885）与 RETURN0/1 提升已实现（CMP-008） | VM-001（k=1 open-upvalue close→VM-003；tbc close→VM-008 已实现） |
| 71 | RETURN0 | iABC | — | return | 无操作数（反汇编行尾随 tab）；luaK_ret 发 B=nret+1=1 填充（lcode.c:215）；官方内联快路径（lvm.c:1746-1762）= pop + top=base−1 + nil 补齐 nresults ≡ moveResults/Poscall；luaK_finish 对 vararg/needclose 提升为 RETURN（lcode.c:1854-1859） | VM-002 |
| 72 | RETURN1 | iABC | A | return R[A] | luaK_ret 发 B=2 填充；官方内联快路径（lvm.c:1763-1783）= R[A]→func 槽 + nil 补齐 ≡ moveResults/Poscall；luaK_finish 对 vararg/needclose 提升为 RETURN | VM-002 |
| 73 | FORLOOP | iABx | A Bx | 更新计数器；若循环继续则 pc −= Bx | 状态寄存器 A..A+3（idx/limit/step/内部计数）；整数/浮点循环区分（lvm.c:210-276） | VM-003 |
| 74 | FORPREP | iABx | A Bx | 检查值并准备计数器；若不运行则 pc += Bx+1 | 类型检查（initial/limit/step 数值化）→ 错误消息对齐官方 | VM-003 |
| 75 | TFORPREP | iABx | A Bx | 为 R[A+3] 创建 upvalue；pc += Bx | 通用 for 状态 A..A+3（迭代器/state/控制变量/tbc）；R[A+3] 非 false/nil → luaF_newtbcupval 注册（VM-008 已实现：execTforprep → NewTbcUpvalue(ra+3)——第 4 值在 prep 时已在 R[A+3]，r04 反汇编 "CALL 2 1 5; 0 in 4 out" 后接 TFORPREP；不可关闭 → "variable '(for state)' got a non-closable value" 逐字 golden；TFORPREP 每循环入口仅执行一次），false/nil 为 no-op；下一条必为 TFORCALL（lvm.c:1824 断言） | VM-003 |
| 76 | TFORCALL | iABC | A C | R[A+4],...,R[A+3+C] := R[A](R[A+1], R[A+2]) | C = 可见控制变量数 nvars（lparser.c:1561 luaK_codeABC(..., nvars)），luaD_call 请求 C 个结果（lvm.c:1838）；调用区 R[A+4..] 先 memcpy 迭代器/state/控制变量 3 槽、top = R[A]+7（lvm.c:1836-1837）；下一条必为 TFORLOOP（lvm.c:1841 断言）；非函数迭代器 → __call 链（VM-007，经 runtime.Call） | VM-003（链→VM-007） |
| 77 | TFORLOOP | iABx | A Bx | if R[A+4] ~= nil then { R[A+2] := R[A+4]; pc −= Bx } | 官方 lopcodes.h:299 注释陈旧（"R[A+2]/R[A]" 为旧布局残留）；以 lvm.c:1847-1849 为准：检查**首个结果** R[A+4]，非 nil 则写入**控制变量** R[A+2] 并回跳 | VM-003 |
| 78 | SETLIST | iABC | A B C k | R[A][C+i] := R[A+i], 1 ≤ i ≤ B | 仅写**数组部分**（lvm.c:1869-1873）；B==0 → B = top−A−1（Notes）；k=1 → 末索引 += Ax(EXTRAARG)*256 且**必消费**下一条（lvm.c:1863-1865）；必要时 luaH_resizearray 预分配 | VM-003 |
| 79 | CLOSURE | iABx | A Bx | R[A] := closure(KPROTO[Bx]) | Bx < sizep；捕获当前帧 upvalue（pushclosure） | VM-003 |
| 80 | VARARG | iABC | A C | R[A],...,R[A+C−2] := vararg | C==0 → 实际个数并置 top（Notes）；vararg 栈区布局 ldo.c | VM-003 |
| 81 | VARARGPREP | iABC | A | 调整 vararg 参数 | 补齐缺失/截断多余（vararg 函数入口，lparser.c:955 is_vararg=1） | VM-003 |
| 82 | EXTRAARG | iAx | Ax | 为前一条指令提供超大操作数 | **从不单独分派**（lvm.c 对其 lua_assert(0)）；跟随 LOADKX/NEWTABLE/SETLIST(k=1) | —（辅助字） |

## 4. 元方法事件与 MMBIN 家族

事件名表（TMS 枚举，ltm.h:18-44；`luaT_eventname`，ltm.c:39-47）与
golua54 `bytecode.EventNames`（golden 核对，disasm_test.go TestEventNamesGolden）：

| # | 事件 | # | 事件 | # | 事件 |
|---|---|---|---|---|---|
| 0 | `__index` | 9 | `__mod` | 18 | `__unm` |
| 1 | `__newindex` | 10 | `__pow` | 19 | `__bnot` |
| 2 | `__gc` | 11 | `__div` | 20 | `__lt` |
| 3 | `__mode` | 12 | `__idiv` | 21 | `__le` |
| 4 | `__len` | 13 | `__band` | 22 | `__concat` |
| 5 | `__eq` | 14 | `__bor` | 23 | `__call` |
| 6 | `__add` | 15 | `__bxor` | 24 | `__close` |
| 7 | `__sub` | 16 | `__shl` | | |
| 8 | `__mul` | 17 | `__shr` | | |

MMBIN 家族规则（lopcodes.h Notes）：**每条算术/位运算 opcode 后跟随 MMBIN**；
快路径成功则跳过下一条，失败则调用对应元方法。因此编译器对
`a op b`（寄存器-寄存器）发射 `[OP, MMBIN]` 对，对寄存器-常量发射
`[OPK/ADDI…, MMBINI/MMBINK]`（常量适配 sB 用 MMBINI，否则 MMBINK；k=1 flip）。
一元 UNM/BNOT/NOT/LEN/CONCAT 与比较 EQ/LT/LE 家族**不经 MMBIN**——
其元方法回退在各自 VM case 内直接分派（lvm.c），Phase 5 实现函数调用。
VM-002 已实现 MMBIN* 查找/链跟随/错误路径（callerror 事件名当前指令，
探针核实：LE 回落 __lt 报 'le'；非函数元方法 → "attempt to call a X value
(metamethod 'Y')"；函数元方法调用 = Phase 5 tmCallBoundary 显式报错）；
纯数值/字符串快路径不受影响。__call 链封顶分歧登记 KI-019。

## 5. EXTRAARG 家族与特殊编码规则

1. **LOADKX**（iABx，Bx=0）：常量索引在下一条 OP_EXTRAARG 的 Ax 中；
   VM 读 `k + GETARG_Ax(*pc)` 后 `pc++`（lvm.c:1213-1219）。
2. **NEWTABLE**：k=1 ⟺ 跟随的 EXTRAARG Ax ≠ 0（lvm.c:1376 断言）；
   数组大小 += Ax*256；**无条件消费**下一条（lvm.c:1381 `pc++`）。
3. **SETLIST**（k=1）：末索引 += Ax*256，消费下一条（lvm.c:1863-1865）。
   B==0 时实际个数 = top − A − 1（Notes）。
4. **官方 Notes 全文要点**（lopcodes.h:316-345，逐条核对）：LFALSESKIP 的
   条件→布尔转换；MMBIN 跟随规则；TESTSET 短路产值；CALL 的 B==0/C==0；
   VARARG 的 C==0；RETURN 的 B==0；LOADKX/NEWTABLE 的「下一条必为 EXTRAARG」；
   SETLIST 的 B==0 与 k 位 C 拼接（EXTRAARG 位与 C 位concatenate）。
5. **JMP**：isJ 格式，k 位属于 sJ；`luaK_jump = codesJ(fs, OP_JMP, NO_JUMP, 0)`。

## 6. 反汇编格式（luac -l -l 兼容，CMP-002）

`bytecode.Disassemble`/`DisassembleString`（internal/bytecode/disasm.go）复刻官方
`luac -l -l`（luac.c PrintFunction:716 / PrintHeader:668 / PrintCode:334 /
PrintDebug:688 / PrintString:220 / PrintType:265 / PrintConstant:294）：

- 每个 Proto：头部（`main`/`function` + 源名显示规则 + 指令数 + 参数/slot/upvalue/local/constant/function 统计，SS 复数规则）、
  指令行（`\t<pc+1>\t[<line>]|[-]\t` + 9 列助记符 + 操作数 + `\t; ` 语义注释）、
  调试段（constants/locals/upvalues，类型字符 N/B/F/I/S）。
- 助记符 = lopnames.h 名（无 `OP_` 前缀）；行号经 `Proto.LineAt`
  （luaG_getfuncline 等价，ldebug.c:63-98）。
- 常量数值 = 官方 `%.14g` + 全数字加 `.0` 规则（value.NumberToString，VAL-002 已核验）；
  字符串 = PrintString 转义集（`\" \\ \a \b \f \n \r \t \v`，可打印 ASCII 原样，其余 `\%03d` 十进制）。

**官方 luac 副作用记录**：`luac -l`/`-l -l` 在打印列表的同时**仍会向 CWD
写 `luac.out`**（`dumping` 默认 1、`output` 默认 "luac.out"，luac.c:35-38；
仅 `-p` 或无输入文件时 `dumping=0`，luac.c:111-114）。差分测试因此在临时
目录内运行官方 luac（cmd.Dir），避免污染包目录；.gitignore 收录该产物名。

**登记的偏差**（ADR-0007：列表允许差异，助记符/操作数字段名必须一致）：

| 偏差 | 官方行为 | golua54 |
|---|---|---|
| 主机地址 | 头部 ` at %p`、CLOSURE 注释 `%p`、调试段 `for %p` | 头部省略地址；CLOSURE/调试段用确定身份 `<源:linedefined,lastlinedefined>` |
| EXTRAARG 越界读 | `code[pc+1]` 无检查（编译器布局保证） | 越界读 0（不越数组） |
| 非法 opcode 字 | `opnames[o]` 越界（未定义） | 助记符位打印 `??<n>`，不 panic |
| 异常常量类型 | `?%d`（tag） | `?`（well-formed Proto 不可达） |
| 事件名越界 | `tmname[i]` 无检查（未定义） | `?<n>` |
| 空 upvalue 名 | NULL → `-` | 空字符串 → `-`（等价） |

## 7. 测试与核验记录（2026-12-13）

| 核验项 | 证据 | 结果 |
|---|---|---|
| 83 opcode 枚举序/名/格式/条件跳转集 | internal/bytecode/opcodes_test.go（opNames 对照 lopnames.h 提取；opModes 对照 luaP_opmodes 程序化提取，含 LOADKX=iABx 纠正） | PASS |
| 字段布局/限值/偏置/掩码/全 opcode round-trip | internal/bytecode/instruction_test.go（含官方 raw-word golden：`NewAsBx(OpLoadi,7,-1)` 位模式） | PASS |
| Proto/LineAt（luaG_getfuncline 等价） | internal/bytecode/proto_test.go（delta/anchor/密度 500 指令全走交叉核对/畸形安全） | PASS |
| 反汇编逐 opcode 显示分支 | internal/bytecode/disasm_test.go：d1 golden（官方逐字节对照）+ 97 指令全分支 golden（83 opcode + EXTRAARG/k 变体/边界值）+ 转义/常量格式/防御分支 | PASS，包覆盖率 **100.0%**（实测） |
| 与官方 luac 逐字节一致 | tests/differential/disasm_diff_test.go TestDisasmD1Parity：官方 `luac -l -l` 输出归一化 %p 后与 DisassembleString **完全相等** | PASS |
| 官方输出格式契约 | 同上 TestDisasmFormatParity：6 个语料脚本（loops/funcs/oops/tables/varargs/globals）行形状/pc 连续性/助记符集/事件名集/指令数一致性 | PASS（语料实测 12 个算术事件名：__add/__sub/__mul/__mod/__pow/__div/__idiv/__band/__bor/__bxor/__shl/__shr） |
| race | `go test -race ./internal/bytecode/ ./tests/differential/` | PASS |
| 全量套件 | `go test ./... -count=1` | 全绿 |

提取核对方法：官方表（opnames/opmodes/tmname）以脚本从固定参考源码提取后与
Go 表逐项 diff（捕获过 LOADKX 格式误判并纠正）；golden 期望值由人工对照
PrintCode 源码逐 case 推导，再以官方实际输出复核（d1.lua，cat -A 字节级）。

## 8. 兼容记录

- **基准**：Lua 5.4.9（官方 FTP 固定版本，核验记录 docs/compatibility/upstream.md）。
- **全集一致**：83 条 opcode、枚举值 0..82、五种格式、字段宽度/偏移与官方
  lopcodes.h 逐项一致；**无增删、无改名、无其他版本（5.1/5.2/5.3/5.5/LuaJIT）混入**。
- **执行状态**：截至 2026-12-14（VM-006 签核）Phase 4 核心执行已实现——
  VM-001（分派循环 + 帧准备 + RETURN 帧恢复）、VM-002（算术/比较/跳转/表/
  CONCAT 全家族 + RETURN0/RETURN1 + MMBIN* 查找与错误路径）、VM-003（调用/
  循环/closure/vararg/upvalue/SETLIST 家族 + RETURN/TAILCALL k=1 打开
  upvalue 关闭）、VM-004（错误展开与装饰）、VM-005（端到端程序语料）
  （internal/vm + tests，详见 §9 执行模型与 docs/TASKS.md）；本清单的
  「执行」列是**实现排期标注**。未实现执行在 VM 中必须明确报错
  （CLAUDE.md §6/§10）：TBC 运行时执行已实现（VM-008，2026-12-14），
  见 §3/§4；函数元方法调用已实现（VM-007）；goto·label codegen（CMP-007）
  与 `<close>` codegen（CMP-008）已实现（均 2026-12-14）；
  分歧登记 KI-019..026（docs/KNOWN_ISSUES.md）。
- **明确边界**（主提示词 §1）：不追求 Lua C ABI 二进制兼容；原生 C 扩展加载
  返回明确错误。本清单仅覆盖 VM 指令集，不涉 ABI。
- **核验记录**：VM-006 验收已以执行差分复核本清单语义列——VM-005 语料
  18 程序 vs 官方 5.4.9 stdout/exit code 逐字节一致（2026-12-14，
  tests/differential/vm_prog_diff_test.go + tests/integration/e2e_test.go）；
  BC 任务族（binary chunk）落地时补充校验器对 §5 EXTRAARG 不变量的核查记录。

## 9. 执行模型（VM-001..005，internal/vm）

- **帧布局（ADR-0001）**：寄存器文件是 runtime.State 栈上的连续区块；一帧的
  寄存器 = 栈窗口 `[base, ci.Top)`，`base = ci.Func+1`（官方 luaV_execute
  lvm.c:1174 `base = ci->func.p + 1`），帧间以 base 偏移隔离，无独立寄存器
  数组。帧准备 `vm.PrecallLua` 镜像官方 luaD_precall LUA_VLCL 分支
  （ldo.c:623-636）逐句：narg 计数（top−func−1）→ CheckStack(fsize)
  （checkstackp ldo.h:41；golua54 自 top 检查，与 precallC（ldo.c:545）同型，
  为保守超集——预算附近或比官方早扩至多 narg+1 槽，文档化近似，绝少分配）→
  prepCallInfo 帧（Func / Top=func+1+fsize / Nresults / Status 0=isLua，
  ldo.c:528-536）→ PushFrame → SavedPc=0（savedpc=p->code，ldo.c:631）→
  nil 补齐缺失固定参数（ldo.c:632-633）。vararg 栈布局核实记录于 frame.go
  注释：precall 不动额外参数（滞留固定参数之上，NextraArgs=0，可合法位于
  ci.Top 之上），VARARGPREP → luaT_adjustvarargs（ltm.c:238-255，lvm.c:1890）
  把 func+固定参数拷至新 func 槽+新 R[0..nfix-1]、ci.Func/ci.Top 平移
  actual+1（"virtual func"），OP_VARARG 经 luaT_getvarargs（ltm.c:258-271）
  从 `[func-nextra, func)` 读取——执行属 VM-003；官方对原位的 nil 化仅为
  C-GC 记账，Go GC 追踪整个栈切片，无需 nil 化。
- **分派循环**：`vm.Execute` 镜像官方 luaV_execute 骨架（lvm.c:1159-1183）：
  取指 → Go switch 分派。`SavedPc` 逐指令推进（官方 savepc 宏 lvm.c:1113
  保存 one-past 位置 + Protect/savestate（lvm.c:1120-1140）仅在易错点选择性
  保存，装饰经 getcurrentline=pcRel(savedpc)（ldebug.c:101-103、
  ldebug.h:14，savedpc−1 = 当前指令）；golua54 逐指令推进在装饰上观测等价
  且对 Go 更安全，政策记录于 vm.go 包注释）。官方 ccall 的 nCcalls/
  LUAI_MAXCCALLS 计数仅属 C 调用（VM-003 接线），VM 不触碰。
- **OP_RETURN 帧恢复**（lvm.c:1724-1744）：`ra = base+A`；`n = B-1`
  （B=0 → `n = top-ra`）；k=1 → 打开 upvalue 关闭已实现（VM-003，
  CloseUpvalues，lfunc.c:193-207 等价）+ top lift 至 ci.Top（lvm.c:1734-1738）
  + TBC 关闭已实现（VM-008：Close(base, CloseTop)——luaF_close tbc 部分，
  lvm.c:1731-1737 + lfunc.c:101-190，KI-025 已解决）；C≠0 → `ci.Func -= NextraArgs+C`
  （vararg 函数槽恢复，lvm.c:1739-1740，结果落回原函数位置）；raw top 置位
  `SetTopUnfilled(ra+n)`（lvm.c:1741 `L->top.p = ra+n`——结果位于 top 之上，
  nil-fill 的 SetTop 会灭结果）；`Poscall(n)`（luaD_poscall，ldo.c:511-519，
  LUAI_FUNC ldo.h:78）移结果并弹帧链。
- **VM-002 opcode 家族**（2026-12-14，exec_{load,arith,compare,table,concat}.go
  + tmmeta.go + objname.go）：load 家族（MOVE/LOADI/LOADF/LOADK/LOADKX/
  LOADFALSE/LFALSESKIP/LOADTRUE/LOADNIL）；算术/位运算全家族经
  internal/value 原语（VAL 层已差分核实），MMBIN* 配对语义 = 快路径成功
  跳过配对字（x.next=pc+2）、失败落入（x.next=pc+1，lvm.c:1518-1546）；
  MOD/IDIV 零除数直接报错（savestate，lvm.c:1481/1490），位运算无整数
  表示落入 MMBIN* 重新推导 tointerror（ltm.c:152-158）；比较/跳转家族
  （k 位极性 lvm.c:1096-1107；op_order/op_orderI 双路径 lvm.c:1021-1056，
  浮点立即数比较无 flip——inv 仅 TM 路径用）；表家族（raw 命中 fastget
  直写 = finishfastset，未命中落 luaV_finishget/finishset 链，lvm.c:289-375
  逐句；链封顶 = 官方 MAXTAGLOOP 2000，lvm.c:49）；CONCAT（luaV_concat
  lvm.c:651-692 逐句：tostring 数字原地转换、isemptystr 分支、右到左收集
  再 join、top 语义保持）；元方法查找 getTMByObj 镜像 luaT_gettmbyobj
  （仅表元表；字符串/函数默认元表 = Phase 8，KI-020）；错误消息族
  typeError/luaTypeError/callError/opIntError/toIntError/orderError/
  concatError/objTypeName 对照官方探针逐项核实；varinfo 机制 objname.go
  （ldebug.c 三级定位；Go 侧值定位分歧 KI-022）。
- **RETURN0/RETURN1**（lvm.c:1746-1783，经差分语料发现并随 VM-002 实现）：
  官方内联快路径与 moveResults/Poscall（ldo.c:459-504）逐分支等价——
  RETURN0：pop + top=base−1 + nil 补齐 nresults；RETURN1：R[A]→func 槽 +
  top=base + nil 补齐；nresults=0 → top=base−1 丢弃（不写 func 槽）。
  luaK_ret 发 B=nret+1 填充（lcode.c:215）→ execReturn 的 n=B−1 直接给出
  0/1/nret；luaK_finish 对 vararg/needclose 提升为 RETURN（lcode.c:1854-
  1859）保证编译代码 C=0/k=0/非 vararg——手工 proto 违反该不变量时获得
  OP_RETURN 处理（vararg 恢复/close 边界），文档化超集（官方忽略这两条
  opcode 的 C/k）。
- **VM-003 调用/循环/closure/vararg 家族**（exec_{call,for,closure,vararg,
  setlist}.go）：OP_CALL/OP_TAILCALL（precall → Lua 递归 Execute / native
  inline precallC；B=0 top 计数 / C=0 MultRet；TAILCALL Lua 帧复用不增帧 +
  vararg delta 还原 + k=1 先关 upvalue）；FORPREP/FORLOOP 整数+浮点双分支
  （forlimit/floatforloop，lvm.c:178-281）；TFORPREP/TFORCALL/TFORLOOP 通用
  for（lvm.c:1818-1852 布局）；CLOSURE/GETUPVAL/SETUPVAL/CLOSE（pushclosure
  instack/inherit 双分支，lvm.c:801-816）；VARARG/VARARGPREP（luaT_
  adjustvarargs/getvarargs ltm.c:238-271）；SETLIST（B=0 top 计数 / k=1
  EXTRAARG 拼接，lvm.c:1853-1876）；nCcalls 预算仅计 C 调用（官方
  luaE_incCstack 语义），Lua 递归深度受栈预算约束（"stack overflow"）。
- **VM-004 错误展开与装饰**（callerr.go + runtime error.go/pcall.go）：
  SavedPc → Proto.LineAt 真实帧行号 + raiseRunError isLua 规则（ldebug.c:
  848-860）装饰；callExtraNamer callError 后缀（C 帧裸 / OP_CALL·
  OP_TAILCALL → getObjName ldebug.c:575-611 / OP_TFORCALL → for iterator /
  无名 → varinfo fallback ldebug.c:776）；错误对象边界 seterrorobj（ldo.c:
  91-109）+ Pcall 完全回卷（frames/top/nCcalls，ldo.c:976-995）+
  CloseUpvalues + errfunc 真实帧（xpcall handler 收装饰后对象）。详见
  TASKS VM-004 与 internal/vm/exec_error_test.go。
- **边界政策**：pc 越出 `[0, len(Code))`、寄存器 A 出帧窗口 `[0, fsize)`、
  B=0 且 ra 高于 top（负结果数）→ `*vm.ErrIllegalInstruction{Pc, Reason}`
  （Go 级错误，不越界、不 panic——官方 release 构建无运行期检查，仅
  lua_assert；Phase 9 加载器将进一步 formalize 对官方字节码的校验）。
  契约违反（帧非当前帧 / 函数槽无 Lua closure / proto 非 *bytecode.Proto）
  → panic（ADR-0008 case (a)，Pcall 边界转 "internal error: ..."）。
  非 RETURN opcode 经 `runtime.ErrUnimplemented` 点名报告（VM-002/003
  以执行替换），不伪装成功。
- **核验记录**：VM-001 internal/vm/vm_test.go 30 测试节点（帧布局 5 /
  RETURN 8 / 边界 5 / 消息格式 1 / 入口不变量 3 / native 观测 1）全过；
  覆盖率 internal/vm 96.4%、internal/runtime 98.6%、全局 95.6%
  （2026-12-13 实测）。VM-002（2026-12-14）：internal/vm 包 395 RUN
  节点全过（exec_{arith,compare,table,table_set,concat,varinfo}_test.go
  189 子测试 + exec_test.go harness 10 + vm_test.go RETURN 家族含新增
  RETURN0/1 8 例及其余既有用例）；差分 TestVMExecDifferential（tests/
  differential/vm_exec_diff_test.go）value_diff 语料 150 值表达式经
  PrecallLua+Execute 执行与官方 print 输出逐行比对全 PASS（tonumber 48
  行/'!' 错误行 15 跳过并文档化）；覆盖率 internal/vm 91.0%、全局 94.7%
  （实测，≥90%/≥85% 目标达标——VM-002 新增实现使分母增大，仍高于目标线，
  同 CMP-003→004 先例）；go test -race ./internal/vm/ 绿。