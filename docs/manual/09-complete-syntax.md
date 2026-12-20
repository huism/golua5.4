# 09 — The Complete Syntax of Lua（Lua 完整语法）

> 对应官方 Lua 5.4 手册第九部分 "9 – The Complete Syntax of Lua"。
> **说明**：本章为 Lua 5.4 语言语法的**实现向重述**（非官方文本
> 复制；官方手册 §9 的呈现与 EBNF 记号以官方为准）。产生式 ↔
> golua54 parser 函数映射（§9.3）提供实现锚点；词法细则见第 03 章
> §3.1。依据（提取 2026-12-20）：internal/parser/{stat,expr,
> parser}.go 函数清单、grammar_test.go（错误消息与行号口径与官方
> 差分钉住）、internal/lexer。

## 9.1 词法概况（Lexical Grammar）

词法产生式要点（golua54 lexer 实现锚点见第 03 章 §3.1）：

- `name` ::= 字母 { 字母 | 数字 | '_' }（golua54 固定 ASCII 字母
  区间，lexer.go:166；关键字 22 个为保留词）
- `numeral` ::= 十进制整数 | 浮点（小数点 / `e` `E` 指数）|
  十六进制整数 `0x`… | 十六进制浮点 `0x`…`p`…（number.go:266）
- `string` ::= `'` char\* `'` | `"` char\* `"`（转义族 `\a \b \f
  \n \r \t \v \\ \' \" \ddd \xXX \z \u{XXX}`）| 长字符串 `[[`
  层级 `[=`…`=]`（前导换行跳过）
- `comment` ::= `--` 至行尾 | `--[[` 长注释（层级同上）
- 行语义与行归属：指令行章 = 被消费 token 的**词法完成行**
  （lastline 机制，CMP-009；多行长字符串携带尾行）——第 03 章
  §3.1。

## 9.2 句法语法（Syntactic Grammar, EBNF）

```ebnf
chunk           ::= {stat [';']} [laststat [';']]

block           ::= chunk

laststat        ::= break | goto Label | return [explist]

stat            ::= varlist '=' explist
                  | functioncall
                  | label
                  | break
                  | goto Label
                  | do block end
                  | while exp do block end
                  | repeat block until exp
                  | if exp then block {elseif exp then block} [else block] end
                  | for Name '=' exp ',' exp [',' exp] do block end
                  | for namelist in explist do block end
                  | function funcname funcbody
                  | local function Name funcbody
                  | local attnamelist ['=' explist]

attnam          ::= Name ['<' attrib '>']
attrib          ::= '<' Name '>'          (* attrib 名目：const | close *)
namelist        ::= Name {',' Name}
varlist         ::= var {',' var}
var             ::= Name | prefixexp '[' exp ']' | prefixexp '.' Name

functioncall    ::= prefixexp args | prefixexp ':' Name args
args            ::= '(' [explist] ')' | tableargs | string
tableargs       ::= '{' [explist] '}'

funcbody        ::= '(' [parlist] ')' block end
parlist         ::= namelist [',' '...'] | '...'
funcname        ::= Name {'.' Name} [':' Name]

explist         ::= {exp ','} exp

exp             ::= simpleexp | unop exp | exp binop exp | exp relop exp
simpleexp       ::= nil | false | true | Numeral | string | prefixexp
                  | tableconstructor | function funcbody
prefixexp       ::= var | functioncall | '(' exp ')'

tableconstructor ::= '{' [fieldlist] '}'
fieldlist       ::= field {fieldsep field} [fieldsep]
field           ::= '[' exp ']' '=' exp | Name '=' exp | exp
fieldsep        ::= ',' | ';'

binop           ::= '+' | '-' | '*' | '/' | '//' | '%' | '^'
                  | '&' | '|' | '~' | '<<' | '>>' | '..'
unop            ::= '-' | '~' | not | '#'   (* '#' 为长度运算符；官方
                                           手册 §9 记号以官方为准 *)
relop           ::= '<' | '>' | '<=' | '>=' | '~=' | '=='
```

要点（语义权威均在各官方小节，本章不重述）：

- `args` 的 `string` 形态即字符串 sugar 调用（`f"..."` ≡
  `f("...")`）；行归属经 funcargs 入口行机制（`CallExpr.OpenLine`，
  CMP-009——第 03 章 §3.4.10）。
- `attnam`/`attrib`：`<const>`（再赋值即语义错误）与 `<close>`
  （to-be-closed）——第 03 章 §3.3.7/§3.3.8；检查在语义分析阶段
  （ADR-0011）。
- `binop`/`relop`/`unop` 的优先级与结合性表 → 第 03 章 §3.4.8
  （官方 lparser.c:1241-1254 提取）。
- 多重返回值与调整规则 → 第 03 章 §3.4.12。

## 9.3 语法 ↔ 实现映射

产生式到 golua54 parser 函数的锚点（函数名唯一；行号为
2026-12-20 提取）：

| 产生式 | 实现锚点 |
|---|---|
| chunk / block / stat 序列 | `Parse`（stat.go:20）、`ParseWithDepth`（stat.go:29）、`block`（stat.go:71）、`statList`（stat.go:93） |
| stat 分派 | `statement`（stat.go:155） |
| do / while / repeat / if | `doStat`:193、`whileStat`:207、`repeatStat`:230、`ifStat`:345 + `elseIfChain`:383（stat.go） |
| for（数值/泛指） | `forStat`:248 → `forNum`:278 / `forList`:309（stat.go） |
| function 语句 / local function | `funcStat`:512、`funcName`:535、`localFunc`:416（stat.go） |
| label / break / goto / return | `labelStat`:579、`breakStat`:606、`gotoStat`:617、`retStat`:632（stat.go） |
| local + attrib（const/close） | `localStat`:403、`localAssign`:430、`localAttr`:478、`attrKind`:498（stat.go） |
| varlist / 赋值 / 左值检查 | `exprStat`:649、`restAssign`:699、`isLvalue`:740（stat.go）、`singleVar`（expr.go:577） |
| exp（优先级阶梯） | `expr`（expr.go:114）、`subExpr(limit)`（expr.go:127，镜像官方 subexpr，lparser.c:1261） |
| simpleexp / prefixexp / suffixedexp | `simpleExpr`:167、`primaryExpr`:220、`suffixedExpr`:250（expr.go） |
| funcargs（含 STRING sugar / 表 sugar） | `funcArgsList`（expr.go:321；三形态 LParen/String/LBrace；OpenLine 机制） |
| tableconstructor / field | `constructor`:366、`field`:402、`listField`:418、`recField`:425（expr.go） |
| explist | `explist`（expr.go:447） |
| funcbody / parlist | `funcBody`:473、`parlist`:526（expr.go） |
| 词法（全部 token 形态） | internal/lexer（第 03 章 §3.1 锚点族） |
| 底层原语 / 错误消息 / 行号口径 | parser.go：`spos`:97、`next`:112、`check`:154、`checkMatch`:238、`syntaxError`:192、`semError`:209（EndLineOrStart 行号口径，CMP-009） |
| 语义检查（goto 作用域 / const 赋值 / close 形态） | 语义分析分阶段（[ADR-0011](../adr/ADR-0011-semantic-analysis-staging.md)）；semantic_integration_test.go |

**错误消息口径**：syntax error 消息文本与行号（`unexpected
symbol`、`'<' expected (to close ...)` 族）与官方差分一致——
grammar_test.go 用例钉住（含多行长字符串错误行号 = 尾行机制，
CMP-009 回归）。