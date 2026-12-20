# 06 — The Standard Libraries
> English translation of the Chinese original: [../06-standard-libraries.md](../06-standard-libraries.md).

> Corresponds to Part 6, "6 – The Standard Libraries", of the official Lua 5.4
> manual (§6.1–6.10; the subsection numbering matches the official TOC).
> **Verification record (2026-12-20)**: the function tables in this chapter
> were extracted library by library from the official source `luaL_Reg` tables
> (lbaselib.c / lcorolib.c / loadlib.c / lstrlib.c / lutf8lib.c / ltablib.c /
> lmathlib.c / liolib.c / loslib.c / ldblib.c) and compared item by item
> against the golua54 `internal/stdlib/*/library.go` registries (the
> open\*Regs family) — **the ten libraries match in function names and
> order**; the utf8 charpattern registration special case is also mirrored
> (the comment at utf8/library.go:531 ↔ the official `{"charpattern", NULL}`
> placeholder form).
> The semantics of each function are authoritatively defined by official
> manual §6.x; this chapter records the golua54 implementation surface, where
> the registered divergences point, and the matrix destinations.
> Language-domain divergences belong to
> [language.md](../../compatibility/language.md) «Registered divergence
> index».

## 6.1 Basic Functions

The 23 global functions of the official base library (order of
lbaselib.c:506-530):
`assert collectgarbage dofile error getmetatable ipairs load loadfile
next pairs pcall print rawequal rawlen rawget rawset select
setmetatable tonumber tostring type warn xpcall` — golua54's `openBaseRegs`
mirrors the same order (base/library.go:807+). Plus `_G` and `_VERSION`
(handled by OpenBase itself, mirroring the official trailing placeholders).

Key points:

- `warn`: the warning function new in 5.4 (the STD-001 family).
- `collectgarbage`: GC-003 — all 10 options + mode strings
  ("incremental"/"generational", collectgarbage.go:30); for GC semantics see
  Chapter 02 §2.5.
- `pairs`: supports the `__pairs` metamethod (base/library.go:667 ↔
  lbaselib.c:286; the LUA_YIELD semantics when yielding through pairs
  expansion match the official behavior).
- `ipairs`: the ipairsaux mechanism (base/library.go:760 ↔ lbaselib.c:316).
- `load`/`loadfile`: dual text and precompiled-bytecode modes (the STD-006
  loader family; for bytecode interop see Chapter 07 and ADR-0007).
- `xpcall`: the handler form; `error`: for the level and message-form
  conventions see official §6.1.
- Destination: the [base.md](../../compatibility/base.md) matrix (23 names);
  the n01–n10 batteries pin the branch matrix (comment at base/library.go:16).

## 6.2 Coroutine Manipulation

The official 8 functions (baseline: lcorolib.c): `create resume running status
wrap yield isyieldable close` — the golua54 registry mirrors the same order
(coroutine/library.go).

Key points:

- Model: explicit VM-state suspend/resume (ADR-0005); the coroutine shares the
  same State group as the main thread.
- `status`: the four-state convention suspended / running / normal / dead —
  see official §6.2.
- `running`: returns the current coroutine handle and the isyieldable flag.
- The handle API on the Go embedding side (CreateThread/Resume/Yield/
  IsYieldable/CloseThread) → Chapter 04 §4.5; the contract for yielding
  across the Go boundary → [calling.md](../../api/en/calling.md).
- The coroutine C-API comparison surface →
  [embedding.md](../../compatibility/embedding.md) «Userdata / Registry /
  Coroutine / Hook». The p06 corpus (the coroutine cluster) differentials are
  pinned.

## 6.3 Modules

The official package surface (the `plib` table in loadlib.c): the `package`
table fields `loadlib searchpath preload cpath path searchers loaded` + the
global `require` (registered in the **global table**, loadlib.c:752-754).

The golua54 implementation surface (package/package.go):

- `require` global registration mirrors the official one (package.go:129-139;
  the trim-name mechanism `TrimFunc("package", "require")` — when a Lua call
  frame exists, the registered name "require" is used; pinned by probe p24).
- All seven `package` table fields are registered: `loadlib` (:100),
  `searchpath` (:101), `path`/`cpath` (:110-111), `loaded` (:122),
  `preload` (:125), `searchers` (:304).
- **The loadlib C path = hard boundary**: the official path that loads C
  shared objects via dlopen/LoadLibrary returns an explicit, documented error
  and never fakes success (package.go:6-10 never-fakes; the
  [package.md](../../compatibility/package.md) matrix; Chapter 01 §1.3).
- The searchers chain: Lua searchers are fully supported; for the C searchers
  (searcher_C/searcher_Croot), the C-loading arm taken when a candidate file
  hits is the boundary above (comments at package.go:9/16).
- The loader protocol and the module search-path semantics are authoritatively
  defined by official manual §6.3.

## 6.4 String Manipulation

The 17 functions of the official string library (lstrlib.c:1829 `strlib[]`):
`byte char dump find format gmatch gsub len lower match rep reverse sub upper
pack packsize unpack` — the golua54 registry mirrors the same order
(string/library.go).

- The string-type metatable: the eight arithmetic metamethods
  (`__add __sub __mul __mod __pow __unm __div __idiv`, mirroring
  lstrlib.c:1851-1863; string/metamethods.go — numeric strings are coerced
  through arithmetic, pinned by the probe `"10" + 5 == 15`) + `__index` → the
  string library.
- `string.dump`: serialization into a binary chunk (interop with luac
  artifacts, ADR-0007).
- `string.pack`/`packsize`/`unpack`: the binary packing family; for the
  resource amplification path fix see STD-013 (the pack `'c<N>'` form + fuzz
  worker robustness, found by the CI-002 fuzz replay, 2026-12-20).

### 6.4.1 Patterns

The pattern syntax (character classes, magic characters, captures, anchors,
the `%` family) is authoritatively defined by official manual §6.4.1.
golua54's divergences from the official pattern engine are registered in
language.md «Registered divergence index» (the compatibility README coverage
map: the pattern engine belongs to language.md). The pattern behavior of
find/gmatch/gsub/match is pinned by differentials and golden batteries.

### 6.4.2 Format Strings for Pack and Unpack

The format options (`b c i n s x X` etc., size prefixes, alignment/padding
flags) are authoritatively defined by official manual §6.4.2. The related
defect fix: CMP-010 (the disassembler's constant comments rendered strings
containing `%` as format strings — fixed to emit them verbatim; the defect was
on the bytecode/disasm side rather than string.format, but the
format-string discipline comes from the same source; the regression
TestPercentConstantComments golden pins `"%d\|%x\|%%"`).

## 6.5 UTF-8 Support

Official 5.4 includes the utf8 library (the presence of lutf8lib.c verified
on 2026-12-20). The official 6 functions: `offset codepoint char len codes
charpattern`.

The golua54 implementation surface (utf8/library.go:538-542):

- The registration order mirrors the official one:
  `offset codepoint char len codes`; the `charpattern` registration special
  case mirrors the official placeholder form (the comment at :531 ↔ the
  official `{"charpattern", NULL}` and its transient false behavior through
  luaL_setfuncs).
- The semantic details (codepoint's multiple return values and byte
  intervals, the codes iterator, the pos basis of offset, the
  variable-codepoint construction of char) are authoritatively defined by
  official manual §6.5.
- Status surface: the language.md «The 10 standard-library modules» stage log
  (the compatibility README coverage map: utf8 has no standalone matrix; it
  is carried by the stage log + per-library batteries).

## 6.6 Table Manipulation

The 7 functions of the official table library (ltablib.c): `concat insert
pack unpack remove move sort` — the golua54 registry mirrors the same order
(table/library.go).

Key points:

- `insert`: the pos argument form (the 5.3+ convention).
- `move`: new in 5.3+ (1-based; the overlapping-move semantics follow official
  §6.6).
- `pack`/`unpack`: the packing family (the `n` field; unpack's i/j/step
  form).
- `sort`: the comparator and total-order convention (corpus convention: sort
  uses a total order, with no dependence on pairs order — registered in the
  header of the CLI-003 test file).
- The internal Table representation (the array+hash hybrid) → ADR-0003; table
  semantic divergences belong to language.md. The p05 corpus (the table
  cluster) differentials are pinned.

## 6.7 Mathematical Functions

The official math surface (lmathlib.c):

- The main table, 21 functions: `random randomseed abs acos asin atan ceil
  cos deg exp tointeger floor fmod ult log max min modf rad sin sqrt tan
  type` — golua54's `mathFuncs` mirrors the order except for
  random/randomseed (math/library.go:629); **random/randomseed take the
  closure form** (setrandfunc: a RanState userdata serves as shared upvalue
  1, seeded with time+address — the NewLib comment mirrors the official one).
- The compat table, 8 functions (LUA_COMPAT_5_3, lmathlib.c:767; the
  reference build enables compat, existing for differential alignment):
  `atan2 cosh sinh tanh pow frexp ldexp log10` — golua54's `compatFuncs`
  mirrors the same order (:659; atan2 maps to the official math_atan
  convention).
- Constants: `pi huge maxinteger mininteger` (NewLib mirrors the official
  ones).
- Integer semantics: `ult` (unsigned comparison), `tointeger`, and the
  integer/float dispatch of max/min follow official §6.7.
- **Floating-point fidelity family registered divergence**: libm
  discrepancies in transcendental functions and floating-point `^`
  (KI-010/KI-029, indexed via language.md) — the corpus convention excludes
  transcendental functions and floating-point `^` (registered in the header
  of the CLI-003 test file).

## 6.8 Input and Output Facilities

The official io surface (liolib.c):

- 11 library functions: `close flush input lines open output popen read
  tmpfile type write` — the golua54 registry mirrors the same order
  (io/library.go).
- The standard handles: `stdin stdout stderr`.
- The file methods: `read write lines seek close setvbuf flush` — mirrored in
  the same order.
- The file-object metamethods: `__index __gc __close __tostring` (mirroring
  the official file metatable; for the interplay of `__close` with `<close>`
  variables see Chapter 03 §3.3.8).
- The semantic details (the open modes r/w/a and b, the read formats `*n *l
  *L *a` and numbers, the lines iterator, the popen form) are authoritatively
  defined by official manual §6.8.
- stdio binds the process os.Stdin/Stdout/Stderr by default; the Options
  WithStdin/WithStdout/WithStderr override (Chapter 04 §4.8; `lua/doc.go`).
- The platform surface (host forms such as popen/execute) →
  [platform.md](../../compatibility/platform.md); the io library matrix →
  [io.md](../../compatibility/io.md).

## 6.9 Operating System Facilities

The 11 functions of the official os library (loslib.c): `clock date difftime
execute exit getenv remove rename setlocale time tmpname` — the golua54
registry mirrors the same order (os/library.go).

- The semantic details (the date string/table templates, the execute command
  and shell forms, the setlocale locale surface, the exit code) are
  authoritatively defined by official manual §6.9.
- Platform differences (the host forms of execute/popen, locale behavior) →
  [platform.md](../../compatibility/platform.md); the os library matrix →
  [os.md](../../compatibility/os.md).

## 6.10 The Debug Library

The 17 functions of the official debug library (ldblib.c:457 `dblib[]`):
`debug getuservalue gethook getinfo getlocal getregistry getmetatable
getupvalue upvaluejoin upvalueid setuservalue sethook setlocal
setmetatable setupvalue traceback setcstacklimit` — the golua54 registry
mirrors the same order (debug/library.go).

- The 5-item hook-event vocabulary mirrors the official one
  (debug/library.go:139 hookNames ↔ ldblib.c:324-325: "call" "return" "line"
  "count" "tail call"); the hookf sentinel convention mirrors ldblib.c:323-336.
- The Go-side SetHook (mask/count) → Chapter 04 §4.7; hook firing golden,
  script capture, and thread-view tests are pinned (hook_test.go).
- The `getinfo` option family (the source/short_src/what/linedefined/...
  names and return forms) is authoritatively defined by official manual
  §6.10.
- The `traceback` convention and the Go error-channel mapping →
  [errors.md](../../api/en/errors.md).
- The debug library matrix → [debug.md](../../compatibility/debug.md).

---

**Ten-library master verification**: base 23 / coroutine 8 / package (7
fields + the require global) / string 17 / utf8 6 / table 7 / math 21+8+4
constants / io (11 library functions + 3 handles + 7 file methods + 4
metamethods) / os 11 / debug 17 — item-by-item consistent with the official
source (extraction and comparison 2026-12-20). The sole authoritative
registry for language-domain and library-domain divergences:
[KNOWN_ISSUES.md](../../KNOWN_ISSUES.md); the matrix index:
[compatibility/README.md](../../compatibility/README.md).