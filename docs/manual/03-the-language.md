# 03 — The Language（语言）

> 对应官方 Lua 5.4 手册第三部分 "3 – The Language"（§3.1–3.5，小节
> 编号与官方 TOC 一致）。依据（提取 2026-12-20）：internal/lexer
> （lexer.go、number.go）、internal/parser/{parser,stat,expr}.go、
> internal/compiler、internal/token/token.go:124 关键字表、
> grammar_test.go / lineattr_test.go / longstring_test.go、
> testdata/scripts/programs/ 语料 p01–p12、官方 lparser.c:1241-1254
> 优先级表与 llex.c 词法源码、ADR-0011（语义分析分阶段）。
> **语言语义以官方手册 §3 为权威**；本章记录 golua54 实现面与证据
> 锚点，特性逐项状态面以
> [language.md](../compatibility/language.md) 为准。

## 3.1 Lexical Conventions（词法约定）

### 字母表与标识符

- 标识符字符面：字母、数字、下划线；大小写敏感。golua54 固定 ASCII
  字母区间（internal/lexer/lexer.go:166）；官方以 C locale `isalpha`
  为口径（lctype.h:89 `lislalpha`）。非 ASCII 标识符的立场见
  [language.md](../compatibility/language.md) 词法行与
  [platform.md](../compatibility/platform.md)。
- 关键字 22 个（token.go:124 关键字表，token_test 钉住）：
  `and break do else elseif end false for function goto if in local
  nil not or repeat return then true until while`。
- 名字（names）：简单名（标识符）与 qualified name
  （`a.b.c:m` 形态，用于函数定义与字段访问，见 §3.4.11/§3.4.10）。

### 注释

- 行注释 `--` 到行尾；块注释 `--[[ ... ]]`，支持层级
  (`--[=[ ... ]=]`)——长括号层级规则与字符串一致（§3.1 字符串）。

### 行定义与行归属语义

- 官方行语义（手册 §3.1 "line definition" 权威）：换行符界定行；
  长字符串内嵌换行推进行号（`read_long_string` 对每个内嵌
  '\n'/'\r' 调 `inclinenumber`，llex.c:280+）。
- **golua54 实现面（CMP-009，2026-12-20）**：官方每条指令以
  `ls->lastline` 盖章 = **被消费 token 的词法完成行**（luaX_next
  先捕获再推进，llex.c:566）——多行长字符串因此携带**尾行**。
  golua54 完整镜像该机制：`Token.EndLine` +
  `EndLineOrStart`（lexer 记录长字符串闭括号行）贯穿
  parser→AST→compiler；指令行归属与错误消息行号同口径。证据：
  lineattr_test H1–H11 + K1–K12 + 回归族、18 探针（k1–k14/ko/km2/
  kn/kn2）指令级 pc:line:opcode 与官方参考实现 MATCH、
  longstring_test（多行/前导换行/CRLF/单行）。

### 字符串

- 短字符串：单引号 `'...'` 与双引号 `"..."`；转义：
  `\a \b \f \n \r \t \v \\ \' \"`、十进制 `\ddd`（0–255）、
  十六进制 `\xXX`（恰两位，readHexaEsc 镜像官方 gethexa）、
  `\z`（跳过后续空白段，lexer.go:609 ↔ llex.c:411）、
  `\u{XXX}`（Unicode 码点，lexer.go:595 ↔ llex.c:405 `utf8esc`）。
- 长字符串：`[[...]]`，支持层级 `[=[...]=]`；`[[` 后紧跟的换行被
  跳过；CRLF 处理与官方一致（longstring_test 钉住）。

### 数字字面量

- 十进制整数与浮点（小数点、`e`/`E` 指数、符号）。
- 十六进制整数 `0x`/`0X`（getHexa 镜像官方 gethexa）；十六进制
  浮点含 `p`/`P` 指数（number.go:266）。
- 不接受 inf/nan 字面量形态（number.go:162 明示拒绝）；无穷/NaN
  由库常量与运算产生（`math.huge`，见第 06 章 §6.7）。

## 3.2 Variables and the Global Environment（变量与全局环境）

- 赋值目标（var）：名字、`prefixexp [ exp ]`、`prefixexp . Name`
  （语法全集见第 09 章）。
- 全局变量即全局表（`_G`）字段；未声明赋值创建全局。函数级
  `_ENV` upvalue 模型（官方 §2.2/§3.2）——golua54 编译器支持
  `_ENV`（internal/compiler）。
- 局部变量作用域为块级（§3.3.1）；可见性规则汇总见 §3.5。
- 状态面：[language.md](../compatibility/language.md)（语句/表达式
  全集行，DOC-002 复核附证据）。

## 3.3 Statements（语句）

### 3.3.1 Blocks（块）

块 = 可选的统计语句序列 `{stat}`；函数体、循环体、`do ... end`、
`if` 分支皆为块。块内局部变量的作用域止于块尾；`<close>` 变量在
块尾触发终结（§3.3.8）。golua54：块结构镜像官方 parser（stat.go）；
块尾行归属继承机制（BlockCnt.LastLine → compiler.go）由 CMP-009
钉住（K 族探针）。

### 3.3.2 Chunks（程序块）

chunk = 可变参数函数体；主 chunk 由 `lua`/`load` 以 vararg 形态
执行。golua54：主 chunk 编译与 `arg` 表口径镜像官方 lua.c
（cmd/lua/main.go `createargtable`，lua.c:180-190）；字节码入口
（main proto）与官方 dump/undump 互操作见第 07 章与
[upstream.md](../compatibility/upstream.md)。

### 3.3.3 Assignment（赋值）

`varlist '=' explist`：多目标多值赋值；右侧值列表按 §3.4.12 调整
到目标数（多弃少补 nil）。求值顺序等细节以官方手册 §3.3.3 为准。
golua54：多重赋值全集已实现（language.md 语句行，DOC-002 证据）；
语料 p05（表）/p11（JSON 往返）覆盖赋值路径。

### 3.3.4 Control Structures（控制结构）

- `if exp then block {elseif exp then block} [else block] end`
- `while exp do block end`；`repeat block until exp`（until 中可见
  repeat 块内局部变量）
- `break` 跳出最内层循环
- `goto Name` / `::Name::` 标签：跳转不得进入局部变量作用域
  （官方限制，手册 §3.3.4）——语料 p08（goto）差分钉住。
- golua54：控制结构全集实现（language.md 语句行）；语义分析阶段
  的 goto/标签检查见 ADR-0011。

### 3.3.5 For Statement（for 语句）

- 数值 for：`for var = exp1, exp2, exp3 do ... end`——var 为循环
  私有局部；exp3 缺省 1；循环语义（含步进、边界、循环体内对
  var 的行为）以官方手册 §3.3.5 为准。
- 泛指 for：`for namelist in explist do ... end`——迭代器协议
  （iterator, state, control 三值）；`pairs`/`ipairs` 为内建迭代
  源（第 06 章 §6.1；`__pairs` 元方法支持，base/library.go:667
  镜像 lbaselib.c:286）。
- golua54：两种 for 实现；语料 p01（循环簇）、p12（生命游戏模拟）
  差分钉住。

### 3.3.6 Function Calls as Statements（语句形态的函数调用）

函数调用可独立成语句；其多返回值被丢弃（调整规则见 §3.4.12）。
golua54：语句形态调用与表达式形态调用同编译路径（compiler）。

### 3.3.7 Local Declarations（局部声明）

`local namelist ['=' explist]`；`local function funcname funcbody`
（允许自递归）；属性标注 `local namelist <attrib>`：
`<const>`（赋值即错）与 `<close>`（§3.3.8）。语法形态：属性跟在
名字后（`local x <const> = 1`）——官方 attnam 产生式（第 09 章）。
golua54：`<const>`/`<close>` 实现——语料 p09（const·close）差分
钉住；语义检查（const 再赋值等）见 ADR-0011。

### 3.3.8 To-be-closed Variables（待关闭变量）

`<close>` 变量离开作用域时，若值非 nil 且带 `__close` 元方法则
调用之；终结受保护、按声明逆序等细则以官方手册 §3.3.8 为准。
golua54：实现（p09 语料）；`__close` 同时是文件对象元方法之一
（第 06 章 §6.8，镜像官方 liolib.c 文件元表）。

## 3.4 Expressions（表达式）

### 3.4.1 Arithmetic Operators（算术运算符）

二元 `+ - * / // % ^`、一元 `-`。语义要点（官方手册 §3.4.1 权威）：

- `/` 结果恒为 float；`^` 恒为 float。
- 整数运算为 64 位二进制补码回绕（定义行为）；整数/浮点混合与
  `// %` 的结果类型规则见手册 §3.4.1/§3.4.3。
- 操作数可为数字或经强制转换的字符串（§3.4.3）；元方法
  `__add __sub __mul __mod __pow __unm __div __idiv`。
- golua54：算术语义与官方差分一致——语料 p10（数值语义）钉住；
  状态面以 language.md 数值语义行为准。

### 3.4.2 Bitwise Operators（位运算符）

二元 `& | ~ << >>`、一元 `~`（按位取反）。仅对整数操作；负数/
超宽移位数等行为以官方手册 §3.4.2 为准；元方法 `__band __bor
__bxor __bnot __shl __shr`。golua54：位运算实现（language.md 数值
语义行；语料 p10）。

### 3.4.3 Coercions and Conversions（强制转换与转换）

- **字符串→数字（算术位）**：标准构建不定义 `LUA_NOCVTS2N`，
  字符串经其元表八个算术元方法强制转换（lstrlib.c:253/1851-1863）
  ——golua54 同口径：`internal/stdlib/string/metamethods.go`
  （`"10" + 5 == 15` 探针钉住）；非数字字符串报错。
- **数字→字符串**：拼接（§3.4.6）与 `tostring`/`string.format`
  转换；整数与浮点打印形态有别（整值浮点带 `.0`）。
- **整数↔浮点**：`1 == 1.0` 为真（数值等值，§3.4.4）；`math.type`
  区分（第 06 章 §6.7）；转换函数 `tonumber`（§6.1）。
- golua54 状态面：language.md 数值语义行 + 语料 p10；浮点保真族
  差异（libm 分歧类）登记于 [KNOWN_ISSUES.md](../KNOWN_ISSUES.md)
  （KI-010/KI-029，经 language.md 索引）。

### 3.4.4 Relational Operators（关系运算符）

`== ~= < > <= >=`。要点（官方手册 §3.4.4 权威）：

- 等值：不同类型永不相等，唯整数/浮点数值相等例外（`1 == 1.0`）；
  table/userdata/function 默认按身份比较，可经 `__eq` 元方法定制。
- 序：同类型数字或字符串可比较（字符串按字节序）；混合类型报错；
  `__lt`/`__le` 元方法可定制。
- golua54：关系语义与官方差分一致（language.md；语料 p04/p10）。

### 3.4.5 Logical Operators（逻辑运算符）

`and`/`or` 返回**操作数值**（非恒布尔）；`not` 返回布尔；nil 与
false 为假，其余为真。golua54：实现（language.md 表达式行；语句/
表达式全集行经 DOC-002 复核附证据）。

### 3.4.6 Concatenation（拼接）

`..` 右结合；操作数须为字符串或数字（数字经转换）；`__concat`
元方法可定制。golua54：实现（语料 p04（字符串）钉住）。

### 3.4.7 Length Operator（长度运算符）

`#`：字符串按**字节数**（非 UTF-8 字符数——UTF-8 字符级操作见
第 06 章 §6.5 utf8 库）；表经 `__len` 元方法或 border 语义（手册
§3.4.7 权威，含空洞表的未定义边界）。golua54：实现（语料 p05）。

### 3.4.8 Operator Precedence（运算符优先级）

下表从官方 parser 优先级表提取（lparser.c:1241-1254，2026-12-20
核验；呈现形式以官方手册 §3.4.8 为准），从高到低：

| 优先级 | 运算符 | 结合性 |
|---|---|---|
| 14 | `^` | 右结合 |
| 12 | 一元：`not` `~` `#` `-` | 前缀 |
| 11 | `*` `/` `//` `%` | 左结合 |
| 10 | `+` `-` | 左结合 |
| 9/8 | `..` | **右结合** |
| 7 | `<<` `>>` | 左结合 |
| 6 | `&` | 左结合 |
| 5 | `~`（按位异或） | 左结合 |
| 4 | `\|` | 左结合 |
| 3 | 关系：`==` `~=` `<` `>` `<=` `>=` | 左结合 |
| 2 | `and` | 左结合 |
| 1 | `or` | 左结合 |

要点：`^` 高于一元 `-`（`-x^2` = `-(x^2)`）；`..` 高于关系与位
运算；关系高于 `and`/`or`。golua54 parser 优先级阶梯镜像官方
subexpr 结构（internal/parser/expr.go）。

### 3.4.9 Table Constructors（表构造器）

`{ [exp] = val, name = val, exp, ... }`：列表部分依次填入整数键
1..n；键值对部分任意键；两种成分可混用（列表成分在前）；分隔符
`,` 或 `;`，允许尾随分隔符。golua54：实现（ADR-0003 array+hash
混合；语料 p05）。构造器行归属机制由 CMP-009 K 族探针钉住。

### 3.4.10 Function Calls（函数调用）

- `prefixexp args`：括号实参列表、表实参 `f{...}`、**字符串 sugar**
  `f"..."` ≡ `f("...")`。
- 方法调用 `prefixexp:Name args` ≡ 首参隐式传入 receiver。
- 调用行归属：funcargs 入口行捕获（STRING sugar = 长串尾行）——
  `CallExpr.OpenLine` 机制（CMP-009；parser expr.go funcargs 三
  形态 LParen/String/LBrace）。
- 实参中位于列表末尾的函数调用展开多返回值（§3.4.12）。
- golua54：调用全集实现（K 族探针 + 语料 p02/p06）。

### 3.4.11 Function Definitions（函数定义）

- 语句形态：`function funcname funcbody`，funcname =
  `Name {'.' Name} [':' Name]`（全局/字段/方法三种目标）。
- `local function funcname funcbody`（自递归可见）。
- 表达式形态：`function funcbody`（匿名）。
- funcbody：`( [parlist] ) block end`；parlist = 名字列表 + 可选
  `...`（vararg 只能是最后形参）。
- 闭包与 upvalue：内层函数捕获外层局部（共享 upvalue 实例）；
  尾调用优化已实现（language.md 行 21-23，DOC-002 证据）。
- golua54：函数定义/闭包/upvalue 全集（ADR-0001 寄存器 VM；语料
  p02（闭包）钉住）。

### 3.4.12 Lists of Expressions, Multiple Results, and Adjustment
（表达式列表、多返回值与调整）

- `explist`：逗号分隔表达式列表（`return`、多赋值、for、vararg 等
  处使用）。
- 调整规则（手册 §3.4.12 权威）：位于列表**末尾**的函数调用展开
  为全部返回值；其他位置的调用调整为 1 值；括号表达式
  `(exp)` 调整为恰 1 值；多赋值/`return` 按需截断或补 nil。
- golua54：多重返回与调整全链路实现（compiler/VM；语料
  p02/p05/p11）。

## 3.5 Visibility Rules（可见性规则）

- 词法作用域：局部变量自声明处起、至块尾止；内层遮蔽外层与全局。
- 函数定义捕获外层局部为 upvalue（闭包共享同一 upvalue 实例）。
- chunk 级局部对整个 chunk 可见；全局经 `_ENV`（§2.2/§3.2）。
- `<const>`/`<close>` 属性的作用域细则（§3.3.7/§3.3.8）。
- golua54：语义分析分阶段实现可见性/属性检查
  （[ADR-0011](../adr/ADR-0011-semantic-analysis-staging.md)）；
  语料 p09（const·close）差分钉住。