# 09 — The Complete Syntax of Lua (The Complete Syntax of Lua)

> English translation of the Chinese original: [../09-complete-syntax.md](../09-complete-syntax.md).

> Corresponds to Part 9 "9 – The Complete Syntax of Lua" of the official
> Lua 5.4 manual. **Note**: this chapter is an **implementation-oriented
> restatement** of the Lua 5.4 language syntax (not a copy of the official
> text; for the presentation and EBNF notation of §9 of the official
> manual, the official is authoritative). The production ↔ golua54 parser
> function mapping (§9.3) provides implementation anchors; for lexical
> details see Chapter 03 §3.1. Basis (extracted 2026-12-20): the function
> listings in internal/parser/{stat,expr,parser}.go, grammar_test.go (error
> messages and line-number conventions pinned by differential against the
> official), internal/lexer.

## 9.1 Lexical Overview (Lexical Grammar)

Key points of the lexical productions (for golua54 lexer implementation
anchors see Chapter 03 §3.1):

- `name` ::= letter { letter | digit | '_' } (golua54 pins the ASCII
  letter ranges, lexer.go:166; the 22 keywords are reserved words)
- `numeral` ::= decimal integer | float (decimal point / `e` `E` exponent)
  | hexadecimal integer `0x`… | hexadecimal float `0x`…`p`… (number.go:266)
- `string` ::= `'` char\* `'` | `"` char\* `"` (escape family
  `\a \b \f \n \r \t \v \\ \' \" \ddd \xXX \z \u{XXX}`) | long string `[[`
  levels `[=`…`=]` (leading newline skipped)
- `comment` ::= `--` to end of line | `--[[` long comment (levels as above)
- Line semantics and line attribution: the instruction's line = the
  **line at which the consumed token was lexically completed** (the
  lastline mechanism, CMP-009; multi-line long strings carry the tail
  line) — Chapter 03 §3.1.

## 9.2 Syntactic Grammar (Syntactic Grammar, EBNF)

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
attrib          ::= '<' Name '>'          (* attrib kinds: const | close *)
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
unop            ::= '-' | '~' | not | '#'   (* '#' is the length operator; the
                                           notation of official manual §9 is
                                           authoritative *)
relop           ::= '<' | '>' | '<=' | '>=' | '~=' | '=='
```

Key points (the semantic authority is in each official section; this
chapter does not restate them):

- The `string` form of `args` is the string sugar call (`f"..."` ≡
  `f("...")`); line attribution goes through the funcargs entry-line
  mechanism (`CallExpr.OpenLine`, CMP-009 — Chapter 03 §3.4.10).
- `attnam`/`attrib`: `<const>` (reassignment is a semantic error) and
  `<close>` (to-be-closed) — Chapter 03 §3.3.7/§3.3.8; the checks happen
  in the semantic analysis phase (ADR-0011).
- The precedence and associativity table for `binop`/`relop`/`unop` →
  Chapter 03 §3.4.8 (extracted from official lparser.c:1241-1254).
- Multiple return values and adjustment rules → Chapter 03 §3.4.12.

## 9.3 Grammar ↔ Implementation Mapping

Anchors from productions to golua54 parser functions (function names are
unique; line numbers extracted 2026-12-20):

| Production | Implementation anchor |
|---|---|
| chunk / block / stat sequences | `Parse` (stat.go:20), `ParseWithDepth` (stat.go:29), `block` (stat.go:71), `statList` (stat.go:93) |
| stat dispatch | `statement` (stat.go:155) |
| do / while / repeat / if | `doStat`:193, `whileStat`:207, `repeatStat`:230, `ifStat`:345 + `elseIfChain`:383 (stat.go) |
| for (numeric / generic) | `forStat`:248 → `forNum`:278 / `forList`:309 (stat.go) |
| function statement / local function | `funcStat`:512, `funcName`:535, `localFunc`:416 (stat.go) |
| label / break / goto / return | `labelStat`:579, `breakStat`:606, `gotoStat`:617, `retStat`:632 (stat.go) |
| local + attrib (const/close) | `localStat`:403, `localAssign`:430, `localAttr`:478, `attrKind`:498 (stat.go) |
| varlist / assignment / lvalue check | `exprStat`:649, `restAssign`:699, `isLvalue`:740 (stat.go), `singleVar` (expr.go:577) |
| exp (precedence ladder) | `expr` (expr.go:114), `subExpr(limit)` (expr.go:127, mirrors official subexpr, lparser.c:1261) |
| simpleexp / prefixexp / suffixedexp | `simpleExpr`:167, `primaryExpr`:220, `suffixedExpr`:250 (expr.go) |
| funcargs (incl. STRING sugar / table sugar) | `funcArgsList` (expr.go:321; three forms LParen/String/LBrace; OpenLine mechanism) |
| tableconstructor / field | `constructor`:366, `field`:402, `listField`:418, `recField`:425 (expr.go) |
| explist | `explist` (expr.go:447) |
| funcbody / parlist | `funcBody`:473, `parlist`:526 (expr.go) |
| Lexical (all token forms) | internal/lexer (the anchor family in Chapter 03 §3.1) |
| Low-level primitives / error messages / line-number convention | parser.go: `spos`:97, `next`:112, `check`:154, `checkMatch`:238, `syntaxError`:192, `semError`:209 (EndLineOrStart line-number convention, CMP-009) |
| Semantic checks (goto scope / const assignment / close form) | semantic analysis staging ([ADR-0011](../../adr/ADR-0011-semantic-analysis-staging.md)); semantic_integration_test.go |

**Error-message convention**: the text and line numbers of syntax error
messages (the `unexpected symbol`, `'<' expected (to close ...)` family)
are consistent with the official by differential — pinned by the
grammar_test.go cases (including multi-line long-string error line number
= the tail-line mechanism, CMP-009 regression).