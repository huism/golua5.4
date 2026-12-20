# 03 — The Language

> English translation of the Chinese original: [../03-the-language.md](../03-the-language.md).

> Corresponds to part 3 "3 – The Language" (§3.1–3.5) of the official Lua
> 5.4 manual; subsection numbering matches the official TOC. Sources
> (extracted 2026-12-20): internal/lexer (lexer.go, number.go),
> internal/parser/{parser,stat,expr}.go, internal/compiler, the keyword
> table at internal/token/token.go:124, grammar_test.go /
> lineattr_test.go / longstring_test.go, corpus p01–p12 in
> testdata/scripts/programs/, the official lparser.c:1241-1254 precedence
> table and the llex.c lexical source, ADR-0011 (staged semantic
> analysis). **The official manual §3 is authoritative for language
> semantics**; this chapter records the golua54 implementation surface and
> evidence anchors; the per-feature status surface follows
> [language.md](../../compatibility/language.md).

## 3.1 Lexical Conventions

### Alphabet and Identifiers

- Identifier character set: letters, digits, underscores; case-sensitive.
  golua54 fixes the ASCII letter ranges (internal/lexer/lexer.go:166); the
  official convention uses C-locale `isalpha` (lctype.h:89 `lislalpha`).
  For the position on non-ASCII identifiers see the lexical row of
  [language.md](../../compatibility/language.md) and
  [platform.md](../../compatibility/platform.md).
- 22 keywords (the keyword table at token.go:124, pinned by token_test):
  `and break do else elseif end false for function goto if in local
  nil not or repeat return then true until while`.
- Names: simple names (identifiers) and qualified names (the `a.b.c:m`
  form, used in function definitions and field access, see
  §3.4.11/§3.4.10).

### Comments

- Line comments `--` run to the end of the line; block comments
  `--[[ ... ]]`, supporting levels (`--[=[ ... ]=]`) — the long-bracket
  level rules are the same as for strings (§3.1 Strings).

### Line Definition and Line-Attribution Semantics

- Official line semantics (manual §3.1 "line definition" is
  authoritative): newline characters delimit lines; newlines embedded in a
  long string advance the line number (`read_long_string` calls
  `inclinenumber` for each embedded '\n'/'\r', llex.c:280+).
- **golua54 implementation surface (CMP-009, 2026-12-20)**: officially,
  every instruction is stamped with `ls->lastline` = **the line at which
  the lexical completion of the consumed token finishes** (luaX_next
  captures before advancing, llex.c:566) — so a multi-line long string
  carries its **final line**. golua54 mirrors this mechanism completely:
  `Token.EndLine` + `EndLineOrStart` (the lexer records the
  long-string closing-bracket line) runs through parser→AST→compiler;
  instruction line attribution and error-message line numbers follow the
  same convention. Evidence: lineattr_test H1–H11 + K1–K12 + the regression
  family, 18 probes (k1–k14/ko/km2/kn/kn2) matching the official reference
  implementation at instruction-level pc:line:opcode, and longstring_test
  (multi-line/leading newline/CRLF/single-line).

### Strings

- Short strings: single quotes `'...'` and double quotes `"..."`;
  escapes: `\a \b \f \n \r \t \v \\ \' \"`, decimal `\ddd` (0–255),
  hexadecimal `\xXX` (exactly two digits; readHexaEsc mirrors the official
  gethexa), `\z` (skips the following whitespace run, lexer.go:609 ↔
  llex.c:411), `\u{XXX}` (Unicode code point, lexer.go:595 ↔ llex.c:405
  `utf8esc`).
- Long strings: `[[...]]`, supporting levels `[=[...]=]`; a newline
  immediately following `[[` is skipped; CRLF handling matches the
  official (pinned by longstring_test).

### Numeric Literals

- Decimal integers and floats (decimal point, `e`/`E` exponent, sign).
- Hexadecimal integers `0x`/`0X` (getHexa mirrors the official gethexa);
  hexadecimal floats with `p`/`P` exponents (number.go:266).
- inf/nan literal forms are not accepted (number.go:162 rejects them
  explicitly); infinity/NaN are produced by library constants and
  operations (`math.huge`, see Chapter 06 §6.7).

## 3.2 Variables and the Global Environment

- Assignment targets (var): names, `prefixexp [ exp ]`, `prefixexp . Name`
  (see Chapter 09 for the full syntax set).
- Global variables are fields of the global table (`_G`); assigning to an
  undeclared name creates a global. The function-level `_ENV` upvalue
  model (official §2.2/§3.2) — the golua54 compiler supports `_ENV`
  (internal/compiler).
- Local variable scope is block-level (§3.3.1); see §3.5 for a summary of
  the visibility rules.
- Status surface: [language.md](../../compatibility/language.md) (the
  statements/expressions full-set row; DOC-002 reviewed it with evidence
  attached).

## 3.3 Statements

### 3.3.1 Blocks

A block = an optional sequence of statements `{stat}`; function bodies,
loop bodies, `do ... end`, and `if` branches are all blocks. The scope of
locals inside a block ends at the block's end; `<close>` variables are
finalized at the block's end (§3.3.8). golua54: the block structure
mirrors the official parser (stat.go); the block-end line-attribution
inheritance mechanism (BlockCnt.LastLine → compiler.go) is pinned by
CMP-009 (the K-family probes).

### 3.3.2 Chunks

A chunk = a vararg function body; the main chunk is executed in vararg
form by `lua`/`load`. golua54: main-chunk compilation and the `arg` table
convention mirror the official lua.c (cmd/lua/main.go `createargtable`,
lua.c:180-190); see Chapter 07 and
[upstream.md](../../compatibility/upstream.md) for the bytecode entry
point (main proto) and dump/undump interoperability with the official.

### 3.3.3 Assignment

`varlist '=' explist`: multi-target, multi-value assignment; the
right-hand value list is adjusted to the target count per §3.4.12 (extra
values discarded, missing ones padded with nil). Details such as
evaluation order follow the official manual §3.3.3. golua54: the full set
of multiple assignment is implemented (the statements row of language.md,
DOC-002 evidence); corpus p05 (tables) / p11 (JSON round-trip) covers the
assignment paths.

### 3.3.4 Control Structures

- `if exp then block {elseif exp then block} [else block] end`
- `while exp do block end`; `repeat block until exp` (locals of the
  repeat block are visible in the until)
- `break` exits the innermost loop
- `goto Name` / `::Name::` labels: a jump must not enter the scope of a
  local variable (an official restriction, manual §3.3.4) — corpus p08
  (goto) is pinned by differential testing.
- golua54: the full set of control structures is implemented (the
  statements row of language.md); see ADR-0011 for the goto/label checks
  in the semantic-analysis phase.

### 3.3.5 For Statement

- Numeric for: `for var = exp1, exp2, exp3 do ... end` — var is a
  loop-private local; exp3 defaults to 1; the loop semantics (including
  stepping, bounds, and the behavior of var inside the loop body) follow
  the official manual §3.3.5.
- General for: `for namelist in explist do ... end` — the iterator
  protocol (iterator, state, control — three values); `pairs`/`ipairs` are
  built-in iterator sources (Chapter 06 §6.1; `__pairs` metamethod
  support, base/library.go:667 mirrors lbaselib.c:286).
- golua54: both for forms are implemented; corpus p01 (the loop cluster)
  and p12 (the game-of-life simulation) are pinned by differential
  testing.

### 3.3.6 Function Calls as Statements

A function call can stand alone as a statement; its multiple return values
are discarded (see §3.4.12 for the adjustment rules). golua54:
statement-form calls and expression-form calls share the same compilation
path (compiler).

### 3.3.7 Local Declarations

`local namelist ['=' explist]`; `local function funcname funcbody`
(self-recursion allowed); attribute annotations `local namelist
<attrib>`: `<const>` (assigning is an error) and `<close>` (§3.3.8).
Syntax form: the attribute follows the name (`local x <const> = 1`) — the
official attnam production (Chapter 09). golua54: `<const>`/`<close>`
implemented — corpus p09 (const·close) is pinned by differential testing;
see ADR-0011 for the semantic checks (reassigning a const, etc.).

### 3.3.8 To-be-closed Variables

When a `<close>` variable leaves scope, if its value is non-nil and
carries a `__close` metamethod, that metamethod is called; details such as
finalization being protected and running in reverse order of declaration
follow the official manual §3.3.8. golua54: implemented (corpus p09);
`__close` is also one of the file-object metamethods (Chapter 06 §6.8,
mirroring the official liolib.c file metatable).

## 3.4 Expressions

### 3.4.1 Arithmetic Operators

Binary `+ - * / // % ^`, unary `-`. Semantic points (official manual
§3.4.1 is authoritative):

- The result of `/` is always a float; `^` is always a float.
- Integer arithmetic wraps as 64-bit two's complement (defined behavior);
  see manual §3.4.1/§3.4.3 for the result-type rules of integer/float
  mixing and `// %`.
- Operands can be numbers or strings coerced per §3.4.3; metamethods
  `__add __sub __mul __mod __pow __unm __div __idiv`.
- golua54: the arithmetic semantics match the official under differential
  testing — pinned by corpus p10 (numeric semantics); the status surface
  follows the numeric-semantics row of language.md.

### 3.4.2 Bitwise Operators

Binary `& | ~ << >>`, unary `~` (bitwise negation). Operands must be
integers only; behavior for negative numbers / oversized shift counts etc.
follows the official manual §3.4.2; metamethods `__band __bor __bxor
__bnot __shl __shr`. golua54: bitwise operators implemented (the
numeric-semantics row of language.md; corpus p10).

### 3.4.3 Coercions and Conversions

- **String→number (arithmetic positions)**: the standard build does not
  define `LUA_NOCVTS2N`, so strings are coerced through their metatable's
  eight arithmetic metamethods (lstrlib.c:253/1851-1863) — golua54 uses
  the same convention: `internal/stdlib/string/metamethods.go`
  (`"10" + 5 == 15` pinned by a probe); non-numeric strings raise an
  error.
- **Number→string**: conversion via concatenation (§3.4.6) and
  `tostring`/`string.format`; integers and floats print differently (a
  float with an integral value carries `.0`).
- **Integer↔float**: `1 == 1.0` is true (numeric equality, §3.4.4);
  `math.type` distinguishes them (Chapter 06 §6.7); the conversion
  function is `tonumber` (§6.1).
- golua54 status surface: the numeric-semantics row of language.md +
  corpus p10; float-fidelity family divergences (libm divergence class)
  are registered in [KNOWN_ISSUES.md](../../KNOWN_ISSUES.md)
  (KI-010/KI-029, indexed via language.md).

### 3.4.4 Relational Operators

`== ~= < > <= >=`. Points (official manual §3.4.4 is authoritative):

- Equality: different types are never equal, with the sole exception of
  integer/float numeric equality (`1 == 1.0`); table/userdata/function
  compare by identity by default and can be customized via the `__eq`
  metamethod.
- Ordering: numbers or strings of the same type can be compared (strings
  by byte order); mixed types raise an error; the `__lt`/`__le`
  metamethods allow customization.
- golua54: the relational semantics match the official under differential
  testing (language.md; corpus p04/p10).

### 3.4.5 Logical Operators

`and`/`or` return **operand values** (not always booleans); `not` returns
a boolean; nil and false are false, everything else is true. golua54:
implemented (the expressions row of language.md; the
statements/expressions full-set row was reviewed by DOC-002 with evidence
attached).

### 3.4.6 Concatenation

`..` is right-associative; operands must be strings or numbers (numbers
are converted); the `__concat` metamethod allows customization. golua54:
implemented (pinned by corpus p04 (strings)).

### 3.4.7 Length Operator

`#`: strings by **byte count** (not UTF-8 character count — for UTF-8
character-level operations see Chapter 06 §6.5, the utf8 library); tables
via the `__len` metamethod or border semantics (manual §3.4.7 is
authoritative, including the undefined boundary for tables with holes).
golua54: implemented (corpus p05).

### 3.4.8 Operator Precedence

The table below is extracted from the official parser precedence table
(lparser.c:1241-1254, verified 2026-12-20; the presentation form follows
the official manual §3.4.8), from highest to lowest:

| Priority | Operators | Associativity |
|---|---|---|
| 14 | `^` | right |
| 12 | unary: `not` `~` `#` `-` | prefix |
| 11 | `*` `/` `//` `%` | left |
| 10 | `+` `-` | left |
| 9/8 | `..` | **right** |
| 7 | `<<` `>>` | left |
| 6 | `&` | left |
| 5 | `~` (bitwise XOR) | left |
| 4 | `\|` | left |
| 3 | relational: `==` `~=` `<` `>` `<=` `>=` | left |
| 2 | `and` | left |
| 1 | `or` | left |

Points: `^` binds tighter than unary `-` (`-x^2` = `-(x^2)`); `..` binds
tighter than relational and bitwise operators; relational binds tighter
than `and`/`or`. The golua54 parser precedence ladder mirrors the official
subexpr structure (internal/parser/expr.go).

### 3.4.9 Table Constructors

`{ [exp] = val, name = val, exp, ... }`: the list part fills integer keys
1..n in order; the key-value part takes arbitrary keys; the two components
can be mixed (list component first); separators are `,` or `;`, and a
trailing separator is allowed. golua54: implemented (ADR-0003 array+hash
hybrid; corpus p05). The constructor line-attribution mechanism is pinned
by the CMP-009 K-family probes.

### 3.4.10 Function Calls

- `prefixexp args`: a parenthesized argument list, table arguments
  `f{...}`, **string sugar** `f"..."` ≡ `f("...")`.
- Method calls `prefixexp:Name args` ≡ the receiver is passed implicitly
  as the first argument.
- Call line attribution: the funcargs entry line is captured (STRING sugar
  = the long-string final line) — the `CallExpr.OpenLine` mechanism
  (CMP-009; the three funcargs forms in parser expr.go: LParen/String/LBrace).
- A function call at the end of an argument list expands to its multiple
  return values (§3.4.12).
- golua54: the full set of call forms is implemented (the K-family probes
  + corpus p02/p06).

### 3.4.11 Function Definitions

- Statement form: `function funcname funcbody`, funcname =
  `Name {'.' Name} [':' Name]` (three kinds of targets: global/field/method).
- `local function funcname funcbody` (self-recursion visible).
- Expression form: `function funcbody` (anonymous).
- funcbody: `( [parlist] ) block end`; parlist = a name list + optional
  `...` (vararg can only be the last formal parameter).
- Closures and upvalues: an inner function captures an outer local
  (sharing the same upvalue instance); tail-call optimization is
  implemented (language.md lines 21-23, DOC-002 evidence).
- golua54: the full set of function definitions/closures/upvalues (ADR-0001
  register VM; pinned by corpus p02 (closures)).

### 3.4.12 Lists of Expressions, Multiple Results, and Adjustment

- `explist`: a comma-separated list of expressions (used in `return`,
  multiple assignment, for, vararg, etc.).
- Adjustment rules (manual §3.4.12 is authoritative): a function call at
  the **end** of a list expands to all of its return values; calls in
  other positions are adjusted to 1 value; a parenthesized expression
  `(exp)` is adjusted to exactly 1 value; multiple assignment/`return`
  truncate or pad with nil as needed.
- golua54: the full chain of multiple returns and adjustment is
  implemented (compiler/VM; corpus p02/p05/p11).

## 3.5 Visibility Rules

- Lexical scope: a local variable is visible from its declaration to the
  end of the block; inner scopes shadow outer ones and globals.
- A function definition captures outer locals as upvalues (closures share
  the same upvalue instance).
- Chunk-level locals are visible throughout the chunk; globals go through
  `_ENV` (§2.2/§3.2).
- Scope details of the `<const>`/`<close>` attributes (§3.3.7/§3.3.8).
- golua54: the semantic-analysis phases implement the
  visibility/attribute checks
  ([ADR-0011](../../adr/ADR-0011-semantic-analysis-staging.md)); corpus
  p09 (const·close) is pinned by differential testing.