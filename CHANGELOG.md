# Changelog

All notable changes to this project will be documented in this file.
The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).
Project versioning is independent from the Lua language version targeted
(Lua 5.4.9 baseline).

## [Unreleased]

> **RC state (FIN-006, 2026-12-20)**: this Unreleased section carries the
> v1.0 release-candidate content. Project versioning is independent of the
> Lua language version (5.4.9 baseline); the version-number policy and the
> milestone map live in docs/ROADMAP.md «里程碑与 SemVer». Tag/push/release
> actions remain deferred per user authorization (2026-12-20, item 3) —
> the RC state is a documentation record, not a published release. No v1.0
> declaration before FIN-007 final acceptance (ROADMAP rule:
> 未验收不得宣称).

### Added

- Post-acceptance: platform — PRJ-024 DONE (Windows reference-empirical
  round, 2026-12-21): the MSVC reference build
  (scripts/build-reference-msvc.ps1 — official toolchain, reference
  tier #1) grounded the Windows calibers; the divergence axes were
  mirrored product-side — CRT text-mode conversion across the file/
  stdio channels (827d073), the NaN word/domain caliber family
  (3e2710d), the package path constants (75b44fa — seven lost
  backslashes), the differential batteries' host adaptation
  (b1464c4 + e798099), the shell child-process environment inheritance
  (aee5738), and the os date/tmpname/rename calibers (64060aa); the
  CLI artifacts now carry the host executable suffix (GOEXE-aware
  naming — 857eb91); conformance registers the Windows suite
  host-dependency family (KI-061 — c035d49); and the user-facing
  environment/usage/differences documentation landed (official-tests.md
  §8, guide zh-CN/en tools-debugging, both READMEs — this batch).
  Registrations: KI-057..KI-061.

- Post-acceptance: docs — DOC-005 DONE (ce5345c + 6e9fd1e +
  9b95fe7 + close-out batch): English translations of the reference
  docs — docs/manual/en/ (chapters 01–09) and docs/api/en/ (the five
  embedding guides) — machine-verified structurally isomorphic per
  pair (heading/fence/bullet counts; the EBNF block verbatim;
  anchors, task IDs and error strings preserved); bilingual indexes
  now carry the English entries and the guide cross-references /
  top-level READMEs updated accordingly.

- Post-acceptance: docs — DOC-004 DONE (ec69442 + 47360ec +
  close-out batch): docs/guide/ user guide in Go documentation
  style — Chinese and English trees (zh-CN/ + en/) with six
  mirrored topics (getting started, embedding, Go↔Lua interop,
  coroutines, resource limits & security, tools & debugging) plus
  a bilingual index; both READMEs gain a Documentation section
  exposing the guide; every API name/signature grep-verified
  against the lua package, embedded snippet verified runnable
  standalone.

- Post-acceptance: docs — DOC-003 DONE (736dcf6 + 0c751e5 +
  24d91fc + e0af9f6 + 3f2d525 + 7d74d36 + docs batch): docs/manual/
  implementation manual mirroring the official Lua 5.4 manual's
  nine-part structure — index mapping table plus chapters 01–09
  (introduction, basic concepts, the language, Go host API,
  auxiliary library, the ten standard libraries, standalone CLIs,
  registered divergences, complete syntax). Function tables
  cross-checked against official source luaL_Reg tables;
  precedence table extracted from the lparser.c priority array;
  126 relative links verified zero-broken.

- Post-acceptance: CLI — CLI-003 DONE (3eafbe3 + 1e47519 +
  eeeccee + docs batch): a twelve-program real-Lua corpus
  (testdata/scripts/programs/p01-fizzbuzz … p12-lifegame — loops,
  closures, metatable OO, strings, tables, coroutines, errors,
  goto, const·close, numeric semantics, JSON round-trip, life-game
  simulation) under deterministic cross-implementation rules pinned
  in the test header (no pairs-order dependence, no os time/env, no
  math.random — own LCG, no libm transcendentals or float ^, no #
  on holes, total-order sort, ASCII, no chunkname-dependent output,
  all exit 0), plus tests/differential/programs_diff_test.go: six
  command-effect groups against the official 5.4.9 reference —
  execution (file + stdin `lua -`) stdout/stderr/exit byte
  equality, listing (-l and -l -l with address normalization),
  artifacts (-o byte equality, -s strip equality, re-dump identity,
  round-trip execution), parse-only (-p), and multi-file combine.
  Corpus 12/12 execution-identical; battery 80/80 subtests PASS.
  The battery exposed two real defect families — fixed per §6, not
  relaxed (see Fixed below).
- Post-acceptance: examples — API-005 DONE (1fbba5c + docs batch):
  four new self-verifying example families close the coverage gaps
  found by audit (WithContext/SetHook/LoadFile·LoadReader/DoFile/PCall
  had zero coverage across the five existing families; WithLimits
  appeared only in sandbox): limits (all ten WithLimits budget fields —
  exhaustion messages, the persistence rule, registered exemptions,
  the negative-field panic, default-mode contrast), context
  (cancellation/deadline semantics, the non-blocking polling caliber,
  the native boundary, coroutine suspension across cancellation),
  hook (event vocabulary, Debug record, both registered error-channel
  calibers, coroutine inheritance, removal, closed-state contract),
  loading (LoadString/LoadFile/LoadReader chunkname and mode calibers,
  BOM/first-line-comment stripping, string.dump binary round-trip,
  PCall MULTRET caliber, error-object pass-through). Wired into the
  CI examples step (5→9 families) and the ci-local replay chain;
  examples/README.md index added. Nine families, 115 probes, 0
  mismatches.
- Post-acceptance: CI — CI-002 DONE (376e5b2 + 79c0673 + docs
  batch): local CI replay runner (`scripts/ci-local.sh` +
  `make ci-local` + docs/development/ci-local.md) replays the four
  workflows step-for-step on the dev host (runner-environment
  simulation); release/packaging verified locally — six-target
  builds, archives, checksums mirror, host smoke. Fuzz-sweep
  finding registered as STD-013 (resource-amplification paths in
  string.pack 'c<N>' / string.rep; semantics match the official
  implementation byte-for-byte).
- Phase 11: fuzz — FZ-001 DONE (312cdcb + 44e6a1c): five new fuzz
  targets (numeric/compiler/pattern/pack/utf8) complete the ten-family
  fuzz surface declared in SECURITY.md; the seed corpora run in the
  regular test job.
- Phase 11: CI — CI-001 DONE (ca5dabb + f01ea86): the weekly fuzz sweep
  job (cron, `make fuzz`), differential script alignment against the
  official 5.4.9 build, fuzz target repairs.
- Phase 10/11: examples — API-004 (cd91182 + e798eba + a0b3768 +
  db5f646): four runnable walkthroughs (embedding / native_function /
  userdata / coroutine), the five embedding guides under docs/api/, and
  a CI job verifying each example runs independently.
- Phase 10: security — SEC-003 DONE (03d2701 + b864b95 + f8bc383 +
  05ef6b1): capability-trimming enforcement — DisabledLibs
  (io/os/debug/package), DisabledFuncs ("<lib>.<function>" qualified
  names), FileRoots filesystem roots (io.open/lines/input/output,
  os.remove/rename, dofile, loadfile, require file arms; unresolvable
  paths fail closed; io.tmpfile/os.tmpname and the loadfile/dofile
  stdin arms exempted), and the curated `--sandbox` CLI posture.
  Process spawn is off by default (AllowProcessSpawn opts back in;
  DisableEnvRead trims os.getenv).
- Phase 10: security — SEC-002 DONE (767684a + fca05b4 + 037f855 +
  1fd8c9e + fd5aeaf + 49ddd5c): the public resource-budget surface —
  group budget machinery with table enforcement, lexical boundary
  budgets (parser/lexer/loader), runtime resource probes, the `lua`
  package budget API with a malicious-script battery, and a
  restricted-mode end-to-end fuzz target.
- Phase 10: security — SEC-001 DONE (da38b9d + 24775b7 + 958585c +
  1dd5b8c + efd6344): the restricted-mode option family (`WithLimits`)
  over the group-shared budget machinery — the ten resource limits
  declared in SECURITY.md; budget-mode benchmark variants and
  coroutine budget-exhaustion fixtures.
- Phase 10: CLI — CLI-002 DONE (4376837 + 7a3f6b5 + f99747c): cmd/luac
  the official luac.c compiler front-end (full official flag surface;
  the listing full flag for the plain `-l` form).
- Phase 10: CLI — CLI-001 DONE (faa46c9 + 43fe8a0 + 71a32a7): cmd/lua
  the official lua.c command-line interpreter (REPL and script mode,
  the official flag surface; interrupt decoration-caliber battery).
- Phase 10: API — API-003 DONE (a16eae6 + bd971ca): the coroutine,
  registry, userdata and hook API of the public `lua` package
  (ADR-0006 R3); the multi-state parallel isolation test
  (lua.TestMultiStateParallel).
- Phase 10: embedding API — API-002 DONE (3d9cb2b): the execution
  surface of the public `lua` package (ADR-0006's second layer):
  DoString/DoFile (run-and-discard), LoadString/LoadFile/LoadReader
  (the internal/loader seams consumed verbatim — the three-way
  chunk/errObj/goErr contract), Call(name, args...)/PCall (results
  collected by value, the stack restored on both paths); global access
  at the official getglobal/setglobal caliber (auxgetstr/auxsetstr — a
  read on a hit is raw, a read on a miss fires __index, a write on a
  miss fires __newindex, a write on a hit overwrites raw; probe api4);
  OpenLibs/OpenBaseLibs at the luaL_requiref sequence (registry
  _LOADED probe with truthy short-circuit, LOADED[modname] written
  before the global); the host-boundary error model (*lua.Error
  preserving the original Lua object plus a debug.traceback-caliber
  frame snapshot, the Go-panic boundary converting without crossing the
  API — ADR-0008); and the GoFunc raise caliber (a registered function
  raises through lua_error, so the xpcall handler fires at the raise
  site — probe mini2; the bare Str(err.Error()) custom-raise contract
  stands in for the official's two decoration paths). Runtime/stdlib
  seams: debug.TracebackString and package.LoadedTable. Load-phase
  goldens probe-captured (mini5/mini6: chunkname forms, the 45-char
  LUA_IDSIZE truncation, mode-mismatch wording, =name/@file
  decoration); the nested host-PCall errfunc caliber pinned (probe
  nest — luaD_pcall ef=0). ADR-0006 revision R2 registered.
- Phase 10: embedding API — API-001 DONE (c55e940): the public `lua`
  package landed (ADR-0006's first layer): State lifecycle (NewState +
  stream Options, idempotent Close, defined post-close contract —
  mutations return ErrStateClosed, queries answer with empty-state
  values, never a panic); the low-level stack API at the official C API
  caliber throughout (index2stack addressing; SetTop/Pop/Remove route
  one close-aware settop implementation mirroring lua_pop =
  lua_settop(-(n)-1) and lua_remove = rotate + lua_pop, including the
  close-on-truncation arm of lua_settop and error-before-truncation
  propagation); the curated Value wrapper (official LUA_T* numbering,
  official lua_to* conversion chains with the string-coercion arms and
  failure defaults); and the Check* family with official message bodies
  verbatim — every expectation probe-captured against the 5.4.9
  reference build (2026-12-18). Runtime seams added: State.Index2Stack
  and State.CloseRaw. 72 test cases; ADR-0006 revision R1 registered.
- Phase 9: bytecode interop — DONE (BC-001..006; f7ce8a5 + 3154698 +
  cd07afc + d08e9da + 09fb52a + 3d2be75 + 9599bba + 760d784) — the
  binary-chunk surface closed end to end against the official 5.4.9
  toolchain: BC-001/002 mirrored ldump.c (header, sizes, all seven
  constant tags, the full serializer; bytecode coverage 95.1%),
  BC-003 mirrored lundump.c with bounded incremental reads replacing
  count-trusted preallocation (ADR-0010; 33 captured probe chunks,
  ~1850 single-byte mutations with zero panics), BC-004 wired the
  loader's 0x1b dispatch to the real undumper, BC-005 replaced
  string.dump's ErrUnimplemented boundary with the verbatim str_dump
  mirror, and BC-006 added the bidirectional interop differential
  battery (11-program corpus): golua54 string.dump output is
  byte-identical to luac -o and luac -s -o (full + stripped); the
  official lua runs golua54-produced chunks with identical
  stdout/exit/stderr first line plus a luac -l -l listing
  cross-check under %p normalization (three address forms: "at 0x…",
  "for 0x…", "; 0x…$"); golua54 runs official luac -o bytes with
  identical stdout and matching error values; same-form redump is
  byte-stable. The malicious-chunk fuzz battery (FuzzChunkLoad —
  30s session, 8,006,577 execs) found no crash, hang, or OOM:
  arbitrary bytes behind the signature always yield exactly one
  well-formed outcome (a function, or a Lua error object with a
  non-empty string message), never a Go-level error, deterministically;
  fuzzed chunks are never executed (a legitimate program may loop
  forever). Registered deviation KI-043: golua54's Go strings cannot
  carry NULL, so Proto.SourceName="" double-represents the official
  NULL source and the real empty string — a cross-form redump after a
  stripped load differs from the official at exactly 2 bytes (0x81 ""
  vs 0x80 NULL: the source field and the upvalue-name field), and an
  empty-source decoration renders "?:1: " where the official renders
  `[string ""]:1: ` (luaO_chunkid default arm).

- Phase 8: STD-001 base library closure — DONE (d350f5e + b797e8b +
  ca86ff6 + d8c52eb + 8ccb48e) — the deferred base surface migrated
  from the tests/harness fixtures into internal/stdlib/base: the
  error/protected-call family (protect.go — luaB_error's (int)-
  truncated level semantics with the official cast probes, the object
  arms, the level 2-4 traceback append; the finishpcall geometry
  behind pcall/xpcall) and the rendering family (render.go — print's
  multi-argument mid-write raise, tostring's luaL_tolstring arms
  including the RAW __tostring getmetafield and the reference-kind
  pointer arm under the registered cg06 caliber, warn's
  checkstring-first + warnf composition protocol riding the
  State.Warn channel (runtime/gcfin.go) — closing the GC-006
  deferral). Fixed en route: the rawset key-error fidelity (see
  "Fixed" above — d8c52eb). Coverage battery (8ccb48e): the
  load-family layer (luaTolstring/optStringDefault/envOrDefault/
  load_aux + the native paths — the stdin arms documented as
  unit-untestable: LoadStdin reads the process os.Stdin, mirroring
  the official's C stdin), pairs' __pairs metamethod + error
  propagation, the rawget/rawset official missing-argument
  vocabulary — base package coverage 81.0% → 93.0% (≥85%, §7).
  Verification: testdata/scripts/base_lib carries the official 5.4.9
  battery b1-b8 (goldens captured FIRST, md5-guarded in twin
  integration/differential maps; b6's golden is a stderr capture, b8
  is differential-only) — byte-exact end-to-end (s01-s06), plus an
  8-probe live differential byte-exact on both sides. The infinite
  reader (load(function() return 42 end)) hangs on BOTH sides —
  isomorphic fidelity; no guard is the correct behavior. New
  dedicated matrix: docs/compatibility/base.md; the language.md
  stdlib line → ✅ (Phase 8's nine modules STD-001..009 all landed,
  awaiting review).

- Phase 8: STD-009 Debug library — DONE (c63a554 + 8c1e7df + 0ca91ff +
  fbd1278) — ldblib.c verbatim: the debug table (17 names in the official
  dblib[] registration order — debug/getuservalue/gethook/getinfo/getlocal/
  getregistry/getmetatable/getupvalue/upvaluejoin/upvalueid/setuservalue/
  sethook/setlocal/setmetatable/setupvalue/traceback/setcstacklimit). The
  library is the Lua-facing surface of the debug API, sitting on the runtime
  introspection primitives (GetStack/GetLocal/SetLocal/GetUpvalue/SetUpvalue/
  UpvalueID/UpvalueJoin/GetInfo) and the hook machinery (SetHook/GetHook*/
  HookDispatch). getinfo follows ldblib.c's stack geometry (the
  treatstackoption rotation, the '>' function argument, the "flnSrtu" option
  matrix); getlocal/setlocal reach active-frame locals (including a suspended
  coroutine's body); the upvalue family mirrors checkupval ("invalid upvalue
  index"); getuservalue/setuservalue carry the lua_getiuservalue presence
  semantics (LUA_TNIL != LUA_TNONE); gethook/sethook ride the HOOKKEY registry
  table with the hookSentinel pointer identity as the external-hook
  discriminator; getmetatable/setmetatable split raw vs protected; traceback
  consumes luaL_traceback (lastlevel exponential+binary search, the 21-frame
  limit2show threshold, the skipping/tail-call markers, pushglobalfuncname's
  package.loaded scan). Host fidelity (tests/harness): the pmain-mirror runner
  native reproduces the official's bottom "[C]: in ?" frame (the main chunk
  runs from inside C pmain, lua.c:634-676 — nCCalls 2), and package.loaded is
  populated the way luaL_openlibs requires every library through
  luaL_requiref (linit.c:41-57) so pushglobalfuncname names library frames.
  Verification: testdata/scripts/debug_lib carries the official 5.4.9 battery
  (d1-d9, goldens captured FIRST, md5-guarded in twin integration/differential
  maps) — 8 goldens byte-exact end-to-end, a 9-probe live differential
  byte-exact on both sides (d9's decorated first stderr line vs the boundary
  error object — the uncaught-error channel, no golden). A behaviors battery
  pins the error channels (pcall-wrapper and direct form), type-name
  rendering, argument coercions, the method-call error arm, the traceback
  frame/name arms, hook firing (call/return/line, including the sethook
  self-fire), coroutine-thread locals/info forms, the metatable userdata/
  string arms and the REPL exit shapes; an internal battery drives the mask
  codec, db_gethook's no-table/registry-miss/external arms, hookf's
  pre-dispatch arms and the user-value has-arms via the lua_newuserdatauv
  seam. Coverage: debug 86.9% (≥85%, §7). Registered: KI-040 (the REPL is
  single-pass — a command line raises instead of load+pcall), KI-041
  (setcstacklimit reports the compile-time MaxCCalls — no growable C stack to
  resize), KI-042 (setmetatable's default-type arm raises for
  number/bool/function/thread — no per-type G(L)->mt slot), KI-030 updated
  (the C-closure upvalue observation gap now surfaces as nups=0 through
  debug.getupvalue).

- Phase 8: STD-008 os library — DONE (4827d62 + 5295979 + 5ba0d03) —
  loslib.c verbatim: the os table (11 names in the official syslib[]
  registration order — clock/date/difftime/execute/exit/getenv/remove/
  rename/setlocale/time/tmpname) as standalone native functions (no
  userdata metatable family, no registry slots). Date/time core mirrors
  loslib.c's struct-tm layer: getfield/getboolfield/setallfields/
  checkoption/l_checktime, the strftime specifier engine (the C99
  LUA_STRFTIMEOPTIONS set — the 1-char block plus the E/O two-char
  blocks, identity with the base in the C locale) and the int32 tm_year
  representability boundary behind the "date result cannot be
  represented" error. os_date ports the strftime loop (!format selects
  UTC/gmtime, the "*t" form builds the nine-field table); os_time reads
  the nine tm fields (lua_tointegerx coercion: exact-integral floats +
  numeric strings), runs the mktime equivalent in the local zone and
  writes the normalized fields BACK into the input table (setallfields —
  probe o14); os_difftime pushes the difference as a lua_Number. System
  surface: os_execute spawns "sh -c cmd" with inherited stdio and maps
  the wait status through the same l_inspectstat/execresult channel io's
  popen uses; os_remove/os_rename through fileresult (remove prefixes
  the filename, rename passes NULL — the bare strerror); os_tmpname via
  os.CreateTemp (the official's mkstemp shape); os_getenv (the NULL →
  nil arm); os_clock via Getrusage/GetProcessTimes (build-tagged, no
  unsafe of its own); os_setlocale validates the category but golua54
  has no locale layer; os_exit computes the status, optionally closes
  the State, then os.Exit. The argument-error name channel rides the
  STD-007 A1 seam (the os functions resolve to 'os.<name>' as fields of
  the global os table); the getfield field errors are bare luaL_error.
  Verification: testdata/scripts/os_lib carries the official 5.4.9
  battery (o1-o18 goldens captured FIRST, md5-guarded in twin
  integration/differential maps) — 16 probes byte-exact end-to-end on
  first run, a 16-probe live differential byte-exact on both sides, and
  the os.exit exit-code channel (0/0/1/3/3/255) compared via subprocess
  re-exec (a successful exit terminates the process). Two probes carry a
  documented reshaping (o7's isdst="x" → isdst=false, o13's tmpname → a
  deterministic shape check — each a determinism/host constraint).
  Coverage: oslib 89.1% (union, 336/377), global 93.4% (≥85%, §7).
  Registered: KI-036 (os.setlocale no locale layer), KI-037 (os.time
  isdst DST-zone divergence — glibc mktime forces the offset while Go's
  time.Date resolves DST from the location), KI-038 (os.tmpname suffix
  shape + TMPDIR vs the official's hardcoded /tmp), KI-039 (os.execute
  platform form — the Windows cmd.exe divergence), KI-011 family
  consistency (locale rendering).

- Phase 8: STD-007 io library — DONE (fee16cf + 4a68041 + 21ece78 +
  79c1b77 + 21048b5 + 9c43ff1) — liolib.c verbatim: the io table (11
  names in the official iolib[] registration order), the FILE*
  metatable family (the meth[] method table as __index, __gc/__close =
  f_gc, __tostring = f_tostring) and the three standard handles
  (stdin/stdout/stderr). Channel architecture: the official's FILE* is
  process-global C stdio; golua54's channels are host-owned — the
  standard handles wrap the owning State's streams, resolved at access
  time through a Stream.host closure (coroutines inherit the creator's
  channels at creation), regular/tmpfile handles wrap an *os.File, and
  io.popen wraps one end of a pipe to a spawned "sh -c cmd" child
  (io_pclose closes the parent end first — a blocked child terminates
  via SIGPIPE/EOF instead of deadlocking the wait — then mirrors
  luaL_execresult: WIFEXITED → exit status, WIFSIGNALED → "signal" +
  signal number through syscall.WaitStatus; windows/darwin cross-compile
  verified, no build tags). Read formats (a/n/l/number) port verbatim
  incl. the LUA_TNUMBER gate (numeric strings are formats, not sizes)
  and the readNum numeral grammar (hex p/P exponent fix); the 1-slot
  ungetc pushback is shared by getc and read (the read(0)/read(100)
  interaction pins it); the lines family mirrors aux_lines (upvalue
  [file, n, toclose, formats...], MAXARGLINE 250 → the #252 "too many
  arguments" arm) and io_lines' to-be-closed 4-result protocol;
  io_readline's n>1 error arm raises WITHOUT closing (the handle rides
  GC); opencheck RAISES while the fileresult family RETURNS
  (nil, msg, errno) with a glibc-matching strerror table. The argument
  error-name channel rides the A1 seam (runtime.State.ArgName — the
  getfuncname/funcnamefromcall caller-frame model: the "method" kind
  drives luaL_argerror's arg-- / "on bad self" arms, the NULL arm takes
  the pushglobalfuncname io-topology fallback "?"; probe-verified
  against the official's method-name decrement). The harness gains the
  official luaL_tolstring __tostring dispatch for reference kinds
  (program-defined rendering; address-based default rendering stays
  refused — corpus constraint). Verification: testdata/scripts/io_lib
  carries the official 5.4.9 battery (i01-i13 goldens captured FIRST,
  md5-guarded in twin integration/differential maps) — 12 probes
  byte-exact end-to-end on first run, and a 14-probe live differential
  (battery + zz6 stdout-pipe seek + zz9 error branches, pointer-free
  rewrite) byte-exact on both sides; first run caught a real cross-side
  fixture leak (the official's w-mode creates flipping golua54's r-mode
  outcome — each side now gets its own temp dir). Adjudicated
  exclusions: i10/zz8 (children's fd 1 rides the test binary's stdout;
  shapes pinned by the A3 batteries, fd placement belongs to the
  Phase-10 CLI differential), zz5 (the official's pairs order over the
  metatable is nondeterministic + its huge-n OOM line is
  machine-dependent — KI-033), zz7/rf (shapes pinned by A2/A3 unit
  tests). Coverage: iolib 87.2% (union), global 87.3% (≥85%, §7).
  Registered: KI-033 (huge-n streaming vs the official's machine-
  dependent OOM), KI-034 (unbuffered flush/setvbuf — observable only on
  resource-exhaustion paths), KI-035 (popen spawns "sh -c"; hosts
  without sh fail through fileresult instead of the ISO C arm's
  "'popen' not supported"; the Windows mode grammar is not mirrored),
  KI-011 addendum (readNum's '.'-only decimal point is the locale
  family).

- Phase 8: STD-006 package library + chunk loading — DONE (5667244 +
  c6bbfec + 4d6336b + a706f4c + 4bddab7) — internal/loader implements
  the official chunk-loading mechanism (lua_load, luaL_loadbufferx,
  luaL_loadfilex; skipComment BOM strip + shebang line-number correction;
  checkmode incl. the NULL sentinel and the empty-string rejection; the
  0x1b binary signature hits the explicit BC-001 "no undumper" boundary —
  never simulates an undump; LoadFile's errfile shapes with glibc-matching
  strerror for the common errnos; the generic-reader protocol implemented
  drain-then-parse — the one registered interleaving deviation KI-031).
  The package library mirrors lplib.c/loadlib.c: require's searcher chain
  (findloader walk, the full "module not found" chain on exhaustion), the
  package.loaded cache, module-return/true semantics, the circular-require
  error, loaded/preload/path/cpath/searchers/searchpath/config with the
  official type guards, and the KI-001/ADR-0010 boundary — package.loadlib
  returns the official three-result shape with the registered boundary
  message, searcher_C/searcher_Croot report it in the official checkload
  shape when a .so is found; never a fake success (p07/p08/p23/p27 pin).
  base's load/loadfile/dofile land as the loader's consumers (load_aux
  two-result protocol). The runtime registry is wired (init_registry —
  LUA_RIDX_MAINTHREAD/GLOBALS, closing the TD-005(6) registry-root gap);
  the harness program _ENV is now the State's global table reached through
  it. Fix (a706f4c): a reader raising from its Lua frame leaked
  stack/frames/nCCalls because LoadReader caught the error before any
  protection boundary ran — each reader call now runs inside a Pcall
  boundary mirroring luaD_protectedparser (ldo.c:1009-1052); 3-case
  regression battery. Verification: testdata/scripts/package_lib p01-p34
  official battery (goldens captured from 5.4.9 FIRST, md5-guarded)
  driving byte-exact end-to-end runs and a live three-channel differential
  (byte-exact / C-boundary both-sides / stdin-env); funcName re-verified
  on both channels against official captures (KI-028(5)); loader unit
  battery (skipComment/checkmode/mode-rejection/LoadFile error arms/
  strerror). Coverage: loader 85.7%, package 86.6%, global 94.0% (all
  ≥85%, TD-004 measurement discipline). Registered: KI-031 (drain-then-
  parse), KI-032 (strerror rare-errno fallback), KI-001 boundary surface
  implemented. Also fixes the untracked 0-byte cmod.so/a.so boundary
  fixtures (.gitignore negation) that broke p07/p27 on a fresh clone.

- Phase 8: STD-005 utf8 library — DONE (c1b0f29 + 322cebd + ee316fb) —
  lutf8lib.c verbatim: offset/codepoint/char/len/codes in the official
  funcs[] registration order plus the 14-byte charpattern constant
  (embedded NUL). The decoder ports utf8_decode verbatim (the limits[]
  table is mode-independent — lax relaxes only the >U+10FFFF range gate,
  the structural limits stay; 0xFE/0xFF leads are rejected outright;
  five/six-byte forms decode up to 0x7FFFFFFF in lax mode, probe-verified
  before the implementation ran) and utf8Esc ports luaO_utf8esc (not Go
  unicode/utf8). offset walks verbatim incl. the pushfail tail (n != 0 →
  nil) and one-past-end results yielded as-is. The codes iterator mirrors
  iter_aux/iter_codes (initial control = integer 0; the control read goes
  through lua_tointeger semantics — the official LUA_FLOORN2I default is
  F2Ieq, exact-integral, so a failed conversion reads 0 and restarts the
  walk). The shared lauxlib mirrors follow the STD-004 precedent;
  u_posrelat does NOT clamp positives (lutf8lib.c:47-51).
  testdata/scripts/utf8_lib carries the 9-program official battery
  (u00-u07 + err1, 18 md5s in GOLDENS.md5, captured from the official
  5.4.9 FIRST) driving byte-exact end-to-end runs through the real
  compiler+VM+harness and a live differential gate — first run 9/9 on
  both (TFORCALL line attribution for mid-iteration iterator errors,
  charpattern through the STD-002 pattern engine incl. the conditional
  gsub roundtrip caído→caîdo, and both error-decoration channels all
  match). Function values are never printed by the battery (the official
  renders them as pointer addresses); the protocol is pinned through
  type()/select("#"). Coverage: utf8 96.9%, global 91.0% (both ≥85%).
  Registered: KI-028(4) (the utf8 codes iterator's Lua-frame call-site
  name — the official prints the call-site local name there while
  golua54 always prints "?" at both channels; the C-boundary "?" matches
  the official exactly; closes with the Phase 10 funcnamefromcode).
- Phase 8: STD-004 math library — DONE (f9d25c8 + 44f9da4 + d7757ef) —
  lmathlib.c verbatim: the 21 core + 8 LUA_COMPAT_5_3 functions in the
  official mathlib[] registration order, the pi/huge/maxinteger/
  mininteger constants, and the xoshiro256** RNG (nextrand/i2d/project/
  setseed verbatim — the draw happens BEFORE math.random's argument
  switch, so even a failed call advances the state, a fidelity point
  the m06 golden pins; RanState is closure-captured instead of the
  official full-upvalue userdata — registered deviation KI-030, streams
  bit-identical). NaN-sign corrections for the Go-vs-glibc libm
  divergences (trigCorr/logCorr/log10Corr/fmodCorr/powCorr/coshCorr/
  atan2Corr) verified against official corr.lua probes first. The
  shared lauxlib.c mirrors (libError/funcName/check* family) reproduce
  the official two-channel decoration rule. testdata/scripts/math_lib
  carries the 10-program official battery (m00-m08 + err1, 20 md5s in
  GOLDENS.md5, captured from the official 5.4.9 FIRST) driving
  byte-exact end-to-end runs through the real compiler+VM+harness and a
  live differential gate. Coverage: math 93.0%, base 90.2%, global
  90.9% (all ≥85%). Registered: KI-028 (argument-error name channel —
  the official C-boundary atan2 name is process-nondeterministic,
  measured 6/8 'math.atan' vs 2/8 'math.atan2' because the same C
  function is registered under both names; golua54's deterministic
  "math.atan" is one of the two valid official outputs), KI-029 (Go
  libm 1-ulp residual risk, invisible at the %.14g display precision;
  tan(π/4)/tan(1)/cos(π/3) measured), KI-030 (RanState backing —
  debug.getupvalue observability until STD-009).
- Phase 8: STD-001 ipairs — closed (3f53a5d) — ipairsaux/luaB_ipairs
  verbatim (lbaselib.c:302-320): the luaL_intop unsigned wrap-around
  increment (maxinteger + 1 becomes mininteger, no overflow error), the
  lua_geti read through the STD-003 GetIndexed seam (__index-aware),
  the 1-vs-2 result protocol (a nil first result stops the generic
  for), the official '?' error name for the unnamed C-function frame
  (pushglobalfuncname failure arm), and the "attempt to index a X
  value" typeerror for non-indexable states (ipairs(42) itself
  succeeds; the first iterator call raises). Registered between
  getmetatable and next in openBaseRegs (lbaselib.c:512). This closes
  the registered STD-001 deferral (the GetIndexed seam now exists) and
  unblocked the STD-004 m00 battery program. New s06 e2e probe
  (official-captured, byte-exact) covers the __index-function arm and
  the generic-for driving a bare state cannot reach.
- Phase 8: STD-003 table library — DONE (76e106f + 2e38189 + f8cbb76 +
  a98caae) — all seven ltablib.c functions verbatim (concat/insert/
  pack/unpack/remove/move/sort in the official registration order), the
  metamethod-aware C-API seams (GetIndexed/SetIndexed/ObjLen/Compare,
  wired through vm hooks), the checktab/aux_getn capability gates
  (the macro's TAB_L OR — strings carrying the official STRING
  metatable are rejected by every length-reading function), and the
  full sort engine (sort_comp/partition/auxsort/choosePivot stack
  protocol verbatim; the official quicksort is unstable and its
  unstable orderings are golden-pinned: all-equal permutations, the
  22-comparison fingerprint, the LCG(42) n=100 exact order).
  randomizePivot substitutes the wall clock (registered deviation —
  clock() is libc, unavailable without cgo). The err1 error-
  propagation battery (captured from the official 5.4.9 first) pins
  every seam-failure type propagating unswallowed, the argument-check
  arms (no-value/default/string/non-integral-float), the funcName
  registered-name arm with its Where(1) decoration from Lua caller
  frames, and the move-on-string shapes (a string source with a table
  destination SUCCEEDS — the official's nil-read + nil-store-noop
  semantics). testdata/scripts/table_lib carries the 9-program
  official battery (tb00-tb07 + err1, 18 md5s in GOLDENS.md5) driving
  byte-exact end-to-end runs through the real compiler+VM+harness and
  a live differential gate against the official binary. Table
  coverage 88.4% (merged self + cross-package -coverpkg measurement;
  the remaining 46 statements are defensive stack-bound arms, dead
  branches, fidelity guards and structurally-identical engine-internal
  propagation arms — registered in TASKS). Registered follow-ups:
  ipairs registration (now CLOSED — 3f53a5d, see the entry above) and
  the gsub table-replacement raw-Get deviation (the official uses
  metamethod-aware lua_gettable — seam ready, KI-027).
- Phase 8: STD-002 commit E — live differential gate + task completion
  (STD-002 → DONE) — new tests/differential/string_diff_test.go: the
  t03.lua pack/packsize/unpack corpus (231 lines) runs against BOTH the
  official Lua 5.4.9 interpreter and golua54 through the real pipeline
  (harness), comparing stdout byte-for-byte plus the exit class /
  decorated first stderr line as a backstop (every error probe is
  pcall-wrapped). Same-host equivalence by design: both sides observe
  the platform facts live (sizeof(long), nativeendian, hardware-
  division NaN payloads), so unlike the platform-guarded golden e2e
  this gate covers non-capture hosts (ADR-0009). The script is
  extracted byte-exact from the integration sibling const under a
  runtime md5 guard (divergence fails loudly). supp M's stack-limit
  probe exercises UnpackNative's MaxStack budget branch on both sides
  live — PASS 0.10s. Coverage re-measured on this tree: global 91.0%,
  string 92.4%, pattern 94.4%. STD-002 marked DONE after the DoD
  checklist: 16 functions verbatim + string metatable + independent
  pattern engine; string.dump stays an explicit ErrUnimplemented
  registered deferral → BC-001. docs/compatibility/platform.md wired
  into the KNOWN_ISSUES platform-difference section; language.md
  standard-library row updated.
- Phase 8: string.pack / string.packsize / string.unpack / STD-002
  commit D (IN_PROGRESS) — the lstrlib.c:1385-1824 binary packing core
  ported verbatim: the format-option engine (getnum/getnumlimit with the
  numGuard=(maxSize-9)/10 digit guard, getoption's full switch — 'x'
  consumes no numerals, 'X' takes the next option as its padding, '!'
  reads a getnumlimit-bounded alignment — and getdetails' 'X'
  consumption of the following option including its numerals, with the
  C short-circuit order preserved), packint/unpackint with the wide-
  integer sign correction (size > SZINT && neg: bytes SZINT..size-1 set
  to 0xFF) and the fit checks (limit = min(size, SZINT); sign extension
  below SZINT; overflow mask above, bare "%d-byte integer does not fit
  into Lua Integer"), and the three natives. The str_pack nil MARK
  (lstrlib.c:1607) is ported exactly: pack pushes a nil slot before the
  option loop, so a missing pack argument resolves to a real nil and
  renders "number expected, got nil" where packsize/unpack (no mark)
  render "got no value" — pinned by golden lines 83/89/90/118 and the
  pn1/pn2 probes; checkstring(1) runs before the mark, so pack()/
  packsize() with a missing first argument error "no value" while an
  explicit nil says "got nil". Float bytes travel through
  math.Float32/64bits + encoding/binary — the copywithendian
  equivalence: the net effect is islittle-ordered bytes on any host,
  no unsafe (ADR-0002). New internal/platform package per ADR-0009
  build-tag isolation (branch-free common path): SizeLong ('l'/'L': 8
  on the LP64 matrix, 4 on Windows LLP64 — the official C build
  behaves identically under MSVC), SizeSizeT ('T' and the 's' default:
  8 across the matrix), MaxAlignDefault (offsetof(struct cD, u) =
  LUAI_MAXALIGN = 8 — the bare '!' default and cap; initheader's
  maxalign stays 1), NativeLittleEndian (the nativeendian union probe);
  out-of-matrix targets carry documented best-effort values. Cross-
  compilation verified for the whole matrix plus s390x/ppc64/mips/
  mips64/riscv64/386/arm/wasm/aix. Registration follows the official
  strlib[] order (pack/packsize/unpack appended after "upper",
  lstrlib.c:1844-1846); TestNewLib pins the complete 17-name table and
  its order. Golden discipline: t03.lua (231 lines, md5 cd0618b9...)
  captured from official Lua 5.4.9 BEFORE the implementation ->
  t03h.out (md5 132de330..., 6763 bytes, exit 0); lines 141-142 use
  (1/0) for math.huge (the harness env has no math library — STD-004),
  proven output-identical by an official re-capture diff. e2e s03 runs
  t03.lua verbatim through the real compiler+VM (chunk name "t03.lua"
  so the golden's baked-in decorations match; supp M's 1000005-item
  stack-limit probe included); the golden embeds platform facts
  (x86-64 LE LP64: 'l'/'L'/'T' widths, LE byte orders, 0/0 NaN
  payloads), so TestStringPackProgram skips with the reason on any
  other host — never a silent pass. Platform differences registered in
  the new docs/compatibility/platform.md. Tests: pack_test.go (15 test
  functions: golden hex matrix, nil-mark rendering matrix, getnum
  guard messages, ~37 error cases, alignment/'X'-consumption, BE/
  subnormal/NaN float edges, MinInt64 via strconv); string package
  coverage 92.4% (>=85%), global 91.0%; go test ./... 0 FAIL (20
  packages); race clean; gofmt/vet clean. Remaining STD-002 commits:
  E docs + differential + coverage.
- Phase 8: string.format / STD-002 commit C (IN_PROGRESS) — str_format
  (lstrlib.c:1255-1384) ported with the exact per-conversion check
  ordering ('c' validates flags before the integer; d/i/u/o/x/X check
  the integer first; a/A check the format first; f/e/E/g/G check the
  number first; 'q' rejects modifiers before any parsing; 's' converts
  through luaL_tolstring first — a bare "%s" skips the zero check; 'p'
  renders lua_topointer with "(null)" for nil/bool/number).
  getformat/checkformat mirror the C helpers (L_FMTFLAGSF flag sets,
  two-digit width/precision caps, the 22-character length error, '0'
  excluded from the C flag set — %05c invalid). Platform discovery: on
  Linux/glibc lua_number2strx is the plain snprintf macro (luaconf.h:
  628), so %a/%A is glibc hexfloat semantics exactly — num2straux/
  adddigit are dead code here; renderHex encodes the probed behaviour
  (non-finite words with signbit-driven sign, spaces-only width
  padding, precision 0-13 ties-to-even rounding with carry-out at
  unchanged exponent, zero padding beyond 13 nibbles, default shortest
  form, zero/subnormal arms). Two bugs caught by the official battery
  and fixed: a bare '.' means precision 0 (%+.a -> "+0x2p+0"), and %g's
  F-style trailing-zero trim applies to the fractional portion only
  (C99: %.10g 1234567890 stays "1234567890"). Integer rendering: uint64
  reinterpretation (%u MinInt64 -> 9223372036854775808), precision =
  minimum-digit zero padding, the '0' flag ignored when a precision is
  present (%05.2d -> "   42"), '#' prefix only for nonzero; float f/e/E
  via Go strconv verified glibc-equivalent (half-even ties, %e 5e-324 ->
  4.940656e-324). %q ports addquoted/quotefloat/addliteral verbatim; %s
  ports luaL_tolstring (__name read from the metatable, lauxlib.c:911-
  941); the int/float MinInt64 literal split (-9223372036854775808 is a
  float literal rendering "-0x1p+63", the expression -9223372036854775807
  - 1 is the integer rendering "0x8000000000000000") is pinned by the
  t02 golden. Tests: expectations encoded from official probes captured
  BEFORE the implementation (297-line pfmt10 battery + pfmt11 + pa1/pa2
  %a edges); unit battery format_test.go (t02 24 conversion + 12 error
  subtests, eight probe sections); e2e s02.lua (t02 adaptation)
  byte-identical to the 1200-byte golden through the real compiler+VM+
  harness. go test ./... 0 FAIL (20 packages); race clean; gofmt/vet
  clean; string package coverage 91.7% (>=85%), global 90.9%; table/vm
  pass under the COR-008 union convention (99.0% / 90.3%). Remaining
  STD-002 commits: D pack/packsize/unpack, E docs + differential +
  coverage.
- Phase 8: string metatable / STD-002 commit B (IN_PROGRESS, closes
  KI-020) — the string type's default metatable, mirrored verbatim from
  createmetatable (lstrlib.c:1851-1863) and stringmetamethods[]
  (:337-345): the eight arithmetic natives __add..__idiv and __unm run
  tonum on both operands (a number copies through; a string converts
  through the full-consumption lua_stringtonumber grammar — " 10 ",
  "0x10", "10\n" coerce, "10abc" fails; no __tostring coercion — the
  official lua_tolstring converts only numbers), then the value engine;
  a zero divisor raises the bare luaG_runerror message (isLua(ci) is
  false from a C frame), float operands yield inf/NaN instead. Failures
  delegate to trymt: a string second operand errors directly, otherwise
  luaL_getmetafield (RAW get — the metatable's own __index never
  dispatches) finds the field, lua_insert reorders and lua_call runs it
  (callnoyield, TD-002; a non-function field fails as "attempt to call
  a boolean value" and friends); absent, "attempt to <op> a '<t1>' with
  a '<t2>'" keeps the operand type order. __unm receives its operand
  twice, mirroring the VM's trybinTM(rb, rb) (lvm.c:1560, probed).
  Installation mirrors the lua_setmetatable default arm (lapi.c:959-962,
  no barrier) through a new gc.Group.StringMeta slot (the official
  global_State.mt array; gc stays a leaf package, so runtime owns the
  typed view State.StringMetatable/SetStringMetatable); the atomic phase
  now marks the slot (markmt, lgc.c:335-339 at :1541) and the metamethod
  lookup (vm) plus getmetatable (base) gained the string arm
  (ltm.c:80-82 / lapi.c:903-928). __index chains to the string library,
  so ("abc").upper resolves and ("abc")[1] stays nil through the chain.
  The harness creates the State before the environment (the metatable
  slot is installed first); NewCoroutine keeps its fresh-group topology
  with the parent owning the slot. Tests: bare-state metamethod battery
  (all eight arith natives, trymt delegation, zero-divisor messages,
  coercion table) + a markmt GC regression pin — survivors end a full
  cycle RE-WHITENED (SweepList's recolor), so liveness is chain
  membership, not the black bit; t08.lua runs VERBATIM end-to-end
  (byte-identical against the official golden, captured by relative
  invocation so the "t08.lua:N:" decorations match). go test ./...
  0 FAIL (20 packages); race clean; gofmt/vet clean; coverage 87.8%.
  Remaining STD-002 commits: C format, D pack/packsize/unpack, E docs +
  differential + coverage.
- Phase 8: string library core / STD-002 commit A (IN_PROGRESS) — the
  lstrlib.c core, mirrored from the 5.4.9 reference with NO Go regexp
  anywhere (the standalone pattern engine landed earlier as f80c2ad):
  byte, char, dump (argument checks first, then ErrUnimplemented — the
  serializer is BC-001), find, gmatch, gsub, len, lower, match, rep,
  reverse, sub, upper, registered in the official strlib[] order by
  NewLib. Error decoration mirrors luaG_runerror's isLua(ci) gate via
  State.Where(1); funcName yields the bare registered name from a Lua
  caller frame and "string.<name>" from C or an absent caller. The
  gsub replacement dispatches on the raw lua_type(L,3) (a missing
  argument reads "no value", distinct from nil): function replacements
  run through CallNoYield (the official lua_call is callnoyield,
  TD-002), table replacements through a raw Get (registered deviation,
  no __index). The probe battery caught a real gmatch defect: C's
  reprepstate sits INSIDE the position loop (lstrlib.c:840) — a skipped
  attempt must not leak its open captures into the next attempt's
  push_captures (golua54 initially produced [1 1 2 2 3 3 4] where the
  official produces [1 2 3 4]); fixed with a regression test. gmatch's
  malformed-pattern error stays lazy exactly like C (prepstate does not
  match). Tests: bare-state unit battery against goldens t01-t07
  captured from the official BEFORE the implementation, plus an e2e
  harness battery (s01/s04-s07, call-form adaptation of the official
  probes — the method form lands with commit B's string metatable);
  the e2e pins MULTRET transparency (an exhausted iterator prints as
  zero values) and the bare pcall-invoked-iterator error. go test
  ./... 0 FAIL; race clean; gofmt/vet clean. Remaining STD-002 commits:
  B string metatable (closes KI-020), C format, D pack/packsize/unpack,
  E docs + differential + coverage.
- Phase 8: base library core / STD-001 (IN_PROGRESS) — the luaopen_base
  surface, mirrored from lbaselib.c: type, tonumber (standard + base
  arms; bStr2Int verbatim from :60-78), assert (the luaB_assert tail-call
  frame geometry), select, getmetatable/setmetatable (with __metatable
  protection), rawequal/rawlen/rawget/rawset, next (the invalid-key error
  crosses into the Lua error channel via RaiseRunError, mirroring the
  official luaG_runerror), pairs (the default next wrapper + the __pairs
  metamethod L.Call arm), plus OpenBase registering the base_funcs in the
  official order with _G and _VERSION = "Lua 5.4". The test harness now
  registers the real library via base.OpenBase (the superseded
  TypeNative/SetmetatableNative fixtures are deleted; print/tostring/
  error/pcall/xpcall fixtures remain until their dependency mechanisms
  land); the corpus uses no base globals, so there is zero corpus
  regression. Two probe-caught defects fixed: the tonumber already-a-
  number arm dropped arg1 (SetTop geometry, verified against the official
  lua_settop(L, 1); also pins tonumber(10, nil) = 10) and next's
  invalid-key error escaped pcall as a Go error instead of a Lua error.
  Goldens: official probes b01-b09 + end-to-end s01-s05 captured BEFORE
  the implementation; one test expectation was corrected after official
  verification (tonumber("255", nil) = 255, replaced by the discriminating
  case tonumber("1z", nil) = nil). internal/stdlib/base coverage 90.1%
  (≥85%). Registered divergences: getmetatable(string) reports nil until
  STD-002 installs the string metatable (KI-020); deferred items
  (registry/tostring/print/warn/ipairs/load family) registered in TASKS
  with their dependency mechanisms.
- Phase 7: state close / `lua_close` (GC-007) — the teardown engine,
  mirrored verbatim from the 5.4.9 reference, CLOSING PHASE 7 (GC-001
  through GC-007 all DONE; the ADR-0004 validation checklist is fully
  closed): lua_close (lstate.c:424-428 — `L = G(L)->mainthread`, "only
  the main thread can be closed", then close_state) / close_state (the
  fully-built branch: `L->ci = &L->base_ci` + `L->errfunc = 0` +
  luaD_closeprotected(L, 1, LUA_OK) with the return value DISCARDED +
  `L->top.p = L->stack.p + 1` + luaC_freeallobjects +
  luai_userstateclose; then freearray(strt.hash) + freestack + the
  `gettotalbytes(g) == sizeof(LG)` assert + the frealloc of the main
  block; completestate = ttisnil(&g->nilvalue) — the partial-state
  branch has NO golua54 counterpart because newState never fails
  partway, registered TD-005) / luaC_freeallobjects (lgc.c:1515-1526
  verbatim full order: `g->gcstp = GCSTPCLS` "no extra finalizers after
  here" → changemode(KGC_INC) → separatetobefnz(g, 1) — the all=true
  argument GC-006 registered as deferred — → assert finobj == NULL →
  callallpendingfinalizers → deletelist(allgc, mainthread) → assert →
  deletelist(fixedgc, NULL) → assert strt.nuse == 0; the fixedgc list
  and string-table assert have no counterpart (no interned fixed
  strings, no string table — TD-005(5)); the asserts are documented
  invariants, not panicked, per the gc.go convention) / deletelist
  (:1502-1508 — frees each object and steps to the saved successor
  WITHOUT splicing; the dangling allgc head is harmless because
  close_state tears the state down right after) / freeobj (:776-808 —
  per-type destructors, thread → luaE_freethread closing every open
  upvalue; golua54 reuses the sweepOnDead carrier hook) /
  luaD_closeprotected (ldo.c:954-968 — the retry loop with yy=0; the
  existing tbc.go CloseProtected mirror is reused) / the main-thread
  chain-TAIL property (newstate:380 chains the main thread FIRST and
  Link is head-insert, so the main thread always sits at the chain tail
  — deletelist's stop-at-limit walk frees everything before it).
  **Key findings**: (1) freeAllObjects frees EVERY object regardless of
  reachability (deletelist does no marking — even stack-rooted objects
  are freed at close, the opposite of Collect); (2) the GCSTPCLS setter
  is the only consumer of the gate GC-006 registered — no finalizer can
  register during the run, so the finobj == NULL invariant holds
  constructively; (3) changemode(KGC_INC) nils the generational finobj
  boundaries (enterinc) so separateToBeFnz(true) walks the whole list;
  (4) coroutines share the creator's group — closing the main state
  tears down every coroutine; (5) udata2finalize returns each finalized
  object to the allgc HEAD, so even resurrected objects are freed by
  the deletelist (c05: finalized exactly once). Implementation:
  internal/runtime/gclos.go (new — CloseState = the lua_close redirect
  mirror / closeState = the close_state mirror, including the dead-
  reference drop frames[:1]/openupvals/tbcList/stack=nil, the freestack
  mirror that keeps a still-held closed State from pinning freed Go
  carriers / freeAllObjects = the luaC_freeallobjects mirror) +
  gc.Group.DeleteList (the deletelist Go-ization: splice + de-account +
  drop the carrier reference — the observable end state matches while
  the chain stays clean, g.AllGC == limit; registered TD-005). Naming:
  the runtime's existing tbc Close (the luaF_close mirror) occupies
  `Close`, so the state close is `CloseState`; the Phase 10 public lua/
  package will wrap it as the lua_close equivalent. Goldens: the /tmp/
  gc007 C probe battery c01-c05 (official liblua.a, static link)
  captured BEFORE the implementation — a finalizer fires at close even
  for an object never collected during normal GC (c01), in REVERSE
  registration order (c02), error isolation carries through (c03), a
  close with no finalizers is clean (c04), resurrection runs once (c05).
  lua_close is NOT script-observable in the official either (no Lua
  function closes the state — the official suite exercises it only
  through the C API), so the tests are Go-level units exactly as GC-001
  pinned g01-g03; no integration/corpus additions. Tests +11 RUN nodes
  (2595→2606 measured, 0 FAIL — all 11 test functions FIRST-RUN GREEN,
  no implementation defects): c01/c02/c05/f17-error-isolation/
  reachable+unreachable both freed/GCSTPCLS set/**the COR-007 joint
  regression — a suspended coroutine holding a value SURVIVES a
  collection (verification item 5) and is freed at close**/the coroutine
  handle redirecting to the main thread/the stack unwind
  (ci/errfunc/top/frames reset)/double close as a safe no-op/many
  cycles then close landing exactly on the baseline. Every test pins
  the two end-state invariants (gc007AssertCleanTeardown): the ledger
  back to its NewState baseline and the allgc chain holding only the
  main thread — the gettotalbytes == sizeof(LG) mirror. Leak-freedom:
  the pprof measurement method is registered in ADR-0004 Validation
  (after close the host drops the State, the L ↔ Group cycle becomes
  unreachable, the Go GC reclaims it). The count-caliber differences
  are now documented in docs/compatibility/gc-memory.md (new file,
  cross-referenced from KNOWN_ISSUES TD-005). Results: go test ./...
  all green (18 packages, 2606 RUN, SKIP=0 proving the differential
  really ran); go test -race ./... 0 DATA RACE; gofmt/vet/
  CGO_ENABLED=0 CLI clean; coverage (TD-004 discipline + clean test
  cache + the self-mode consistency check passed): cross-union
  **6879/7247 = 94.9%**; per-file gclos.go **100.0%** (16/16) /
  gc·gc.go **100.0%** (135/135) / runtime·gc.go 95.4% / gcgen.go 96.8%
  / gcapi.go 98.5% / gcfin.go 87.9% (GC-006 registration maintained) /
  value.go 100.0% / table.go 99.0% — the GC engine union **95.7%**
  (819/856); every §7 gate met (GC ≥ 90, Value/Table ≥ 90, VM ≥ 90,
  stdlib aggregate 85.7% ≥ 85, global ≥ 85). Registered deferrals
  (TD-005 additions): the partial-state close branch / the DeleteList
  Go-ization / fixedgc + strt.nuse / the main-block frealloc = the Go
  GC / luai_userstateclose / double lua_close undefined vs the safe
  no-op.

- Phase 7: finalizers / `__gc` (GC-006) — the complete finalization
  engine, mirrored verbatim from the 5.4.9 reference lgc.c:
  luaC_checkfinalizer registration (:1023-1045 — the tofinalize /
  gfasttm(TM_GC) / GCSTPCLS gates, the sweep-phase makewhite + sweepgc
  re-seat versus correctPointers boundary advance, the linear allgc
  search, the finobj HEAD splice, FINALIZEDBIT set last; the call sites
  are lua_setmetatable lapi.c:950/:958 and only for a non-nil
  metatable), separatetobefnz (:978-999 — finobj → tobefnz TAIL-append,
  the head-first walk making the finalization order the REVERSE of
  registration; the all=true argument is reserved for
  luaC_freeallobjects = GC-007), markbeingfnz (:345-353 — the
  resurrection marking half: a finalizer may store its argument, making
  the object live again), udata2finalize (:890-903 — tobefnz HEAD →
  allgc HEAD + the bit reset, the object "normal" again), GCTM
  (:913-941 — gcstp |= GCSTPGC freezes the collector so every lua_gc
  option inside a finalizer reads -1, CIST_FIN on the frame, the
  protected callnoyield(top-2, 0), top normalized to T on BOTH paths,
  and the RAW __gc re-read from the object's CURRENT metatable —
  removing __gc between registration and collection is a silent skip
  (:920 notm)), runafewfinalizers (:944-949 — GCFINMAX=10 /
  GCFINALIZECOST=50) and callallpendingfinalizers (:955-959), the
  five-part luaE_warnerror warning channel (lstate.c:441-450 —
  "error in ", where, " (", msg, ")" with tocont 1,1,1,1,0; a
  non-string error object yields the fixed "error object is not a
  string"), the atomic resurrection arm in the official order
  (:1529-1575 — separatetobefnz(0) → markbeingfnz → propagateall →
  the second convergeephemerons → clearbykeys → the clearbyvalues
  segment walk), restartcollection's markbeingfnz carry-over (:408 —
  an emergency collection defers its finalizers to the next restart),
  the GCScallfin (:1632-1645) / finishgencycle finalizer arms, and the
  generational finobj passes and boundaries (:1268-1288 / :1307-1311 /
  :1352-1355). **Key findings**: (1) __gc is re-read raw every time
  (no metamethod cache) — removal after registration but before
  collection is a silent skip with the bit reset (pinned by
  TestFinalizerRemovedBeforeCollection); (2) a sweep-phase registration
  defers to the next cycle (the sweepgc re-seat arm); (3) an emergency
  collection defers → restartCollection's markBeingFnz picks the
  carry-over up, FIFO order; (4) a weak key that is BLACK at
  clearbykeys keeps its entry alive, the second convergeephemerons
  marks the value; (5) objects link onto allgc only on their FIRST
  Wrap (table.go:383-391) — a non-head registration test must Wrap
  explicitly (the first-run lesson of
  TestCheckFinalizerNonHeadRegistration). Implementation: internal/
  runtime/gcfin.go (new, 15 functions — hasGC/CheckFinalizer/
  correctPointers/checkPointer/findLast/separateToBeFnz/markBeingFnz/
  udata2finalize/GCTM/runAfewFinalizers/callallpendingfinalizers/
  checkMinStack/warnFinalizerFailure/Warn/WarnError), the gc.go
  resurrection arm + GCScallfin + restartCollection wiring, the gcgen.go
  finobj passes, the internal/gc FINALIZEDBIT helpers (the bit lives
  outside maskGCBits so every sweep recolor preserves it) + the Group
  Finobj/Tobefnz/FinobjSurv/FinobjOld1/FinobjRold/Warnf/UdWarn fields,
  callinfo CistFin, and the harness CheckFinalizer seam. Go-izations
  registered (TD-005): the lazy registration net chains first-sight
  objects before the search (observationally identical), checkMinStack
  keeps only the C-call-depth arm (the official reserves
  BASIC_STACK_SIZE and DEFERS the whole batch — golua54's Go stack
  grows on demand), allowhook=0 (no debug hooks yet), the error object
  rides the *Error instead of a stack slot. Tests +67 RUN nodes
  (2528→2595 measured, 0 FAIL): 21 runtime units (gc006_finalizer_test
  .go — 18 tests + 3 subtests mirroring the engine mechanics) + 16
  integration (the battery + 15 probes f01-f17 minus f08/f15, official
  goldens exact; f08 excluded — the harness setmetatable bad-argument
  message divergence is Phase 8, f15 excluded — VM-009 error-level
  territory) + 30 corpus (e2e 15 + differential 15, p113-p127, ALL
  differential PASS vs the live official 5.4.9, SKIP=0). f06 pins the
  __close frame-exit running BEFORE __gc at collection (ADR-0004
  Validation §16); f14 adapted (the harness has no table library —
  table.concat becomes a concatenated print, golden "b,a" unchanged).
  NO fake tests for dead branches (the CheckFinalizer o==nil arm — the
  harness seam validates a non-nil table): the coverage gap is
  registered, not papered over. Coverage cross-union 6857/7225 = 94.9%
  (clean-cache re-measure): gc·gc.go 100.0%, runtime·gc.go 95.4%,
  gcapi.go 98.5%, gcgen.go 96.8%, gcfin.go 87.9% (102/116), value.go
  100.0%, table.go 99.0% — the GC engine union is 95.6% (797/834), all
  §7 gates met (Value/Table/GC ≥90, global ≥85). The gcfin.go per-file
  87.9% is the single gap: its 14 uncovered statements are classified
  and registered (defensive-dead ×3 / hard-to-arrange ×3 /
  structurally-dead verbatim mirrors ×2 / stack-exhaustion edges ×6).
  Registered deferrals: separateToBeFnz(all=true) + the GCSTPCLS
  setter + the count caliber → GC-007 (luaC_freeallobjects), allowhook
  → the debug-hooks phase, the warnf protocol (warnfoff/warnfon/
  warnfcont + lua_setwarnf + the warn library + the CLI -W flag) →
  Phase 8/10, the funcnamefromcall CIST_FIN consumer → Phase 8/10.
- Phase 7: weak tables and ephemerons (GC-005) — the complete weak-table
  engine: the three weak gray lists (gc.Group's Weak/AllWeak/Ephemeron,
  lgc.h:24-30), traversetable's weak dispatch (lgc.c:542-567 verbatim —
  metatable marked first, __mode read raw from the metatable as a short
  string with strchr 'k'/'v', !weakkey → traverseweakvalue, !weakvalue →
  traverseephemeron, both-weak → link-only onto grayagain (propagate) or
  allweak (atomic), uniform return 1+alimit+2*allocsizenode),
  traverseweakvalue (:446-466 — markkey strong keys, array values NEVER
  marked, GCSatomic&&hasclears → weak else grayagain), traverseephemeron
  (:480-519 — iscleared(key) → hasclears with hasww when the value is
  white, white value → mark, link propagate → grayagain / hasww →
  ephemeron / hasclears → allweak / else genlink at the weak site :518;
  the inv parameter is convergence speedup only — dropped, the fixpoint
  loop is order-independent), convergeephemerons (:695-715 do-while
  changed fixpoint), clearbyvalues (:748-766 — f is the list-termination
  sentinel, not an array bound; the array bound is luaH_realasize),
  clearbykeys (:729-740 — hash only), iscleared (:185-192 — nil → 0,
  strings are VALUES: markobject + return 0, else iswhite), the atomic
  weak wiring in the official order (:1529-1571 — converge →
  clearbyvalues(weak/allweak) → the GC-006 resurrection arm placeholder
  → clearbykeys(ephemeron/allweak) → clearbyvalues second pass over the
  saved originals → white flip), cleargraylists resetting the three weak
  lists on restart, and correctgraylists coalescing the weak lists into
  grayagain (the GC-004 default arm becomes reachable). **Task-row premise
  corrected**: 5.4.9 Tables carry NO weak bits (lobject.h:737-747 — the
  flags field is the metatable-miss cache), so the "table flags weak bit
  activation" wording was a 5.1-era carryover; golua54 flags stay zero and
  __mode is re-read from the metatable on every traversal (no gfasttm
  cache → no invalidateTMcache counterpart; a late-added __mode becomes
  automatically visible); the short-string caliber is LUAI_MAXSHORTLEN=40
  (a >40-char __mode makes the table strong — probe w10: 39/40 weak, 41
  strong). **Key findings**: (1) color lifecycle — genlink births objects
  white, gray weak tables survive the sweep (gray ≠ otherwhite) and are
  recolored to the current white, so the next cycle's root marking
  re-grays them: multi-cycle stability needs no new code (probe w17, live
  value true×3); (2) the registration seam is necessary — weak-key death
  detection reads the child's color and an UNCHAINED object reads
  non-white (Marked==0) → never cleared → leak, so grouped-table reference
  children are eagerly chained at store time (RegisterTableStore /
  RegisterTableSetList in vm/exec_table.go + exec_setlist.go), host-owned
  tables (GCGroup()==nil) are skipped (Go GC territory), strings are not
  chained here (iscleared's markObject arm nets them), and already-chained
  children skip via IsLinked — the seam is a no-op for pure VM programs
  (verified by the full suite staying green). Implementation: the weak
  section of internal/runtime/gc.go (shortModeLen/weakMode/isCleared/
  valIsWhite/traverseWeakvalue/traverseEphemeron/convergeEphemerons/
  clearByValues/clearByKeys/RegisterTableStore/RegisterTableSetList/
  registerChildIn/ObjBarrier), internal/table helpers (ArrayLen/HashLen/
  ForEachGC with the keyObj protocol — the hash walker yields the key
  *value.Object or nil for non-reference keys, avoiding the TD-005(3)
  string-key object churn — ClearValues, ClearKeys keyRef-only, GCGroup),
  and the harness ObjBarrier on SetmetatableNative (the lua_setmetatable
  forward barrier, lapi.c:944 — 5.4.9 has NO OP_SETMETATABLE, so the
  library site is the only metatable barrier site). Weak-KEY clearing is
  NOT pairs-free observable (a dead key cannot index the table) → verified
  by Go-level unit tests (table.Get/Next direct inspection) until Phase 8.
  Tests +69 RUN nodes (2459→2528 measured, 0 FAIL): 47 runtime units
  (gc005_weak_test.go — 23 tests + 24 subtests mirroring the w01-w17
  probe goldens: weak-value clearing + idempotence, rooted-value
  survival, weak-key clearing with string keys immune, ephemeron
  survival + N=3 chain convergence, all-weak tri-form, strings and
  non-collectables (int/float/bool) never cleared, invalid/missing __mode
  strong fallback ×5, the 40-vs-41 short-string boundary ×2, strchr
  semantics ×8 (kx/vx/vk/xkv/xk/kv/v/k), metatable survival, multi-cycle
  stability ×3, generational mode, weakMode dispatch, registration-seam
  gating, ObjBarrier nil, iscleared/valIsWhite, array-part value
  survival, RegisterTableSetList) + 8 integration (the i01-i07 probe
  battery through the real compiler+VM+harness, pairs-free, official
  goldens exact) + 14 corpus (e2e 7 + differential 7, p106-p112, ALL
  differential PASS vs the live official 5.4.9). Every expectation was
  captured FIRST from the official reference (probes w00a-w17 + i01-i07,
  official CLI starts generational → explicit collectgarbage mode prefix);
  two real coverage gaps closed (RegisterTableSetList 0%→100%,
  traverseEphemeron array arm 76.2%→90.5%). Coverage cross-union
  6719/7077 = 94.9% (clean-cache re-measure): gc·gc.go 100.0%,
  runtime·gc.go 95.3%, gcgen.go 95.6%, table.go 98.6% — all §7 gates met.
  Registered deferrals: the GC-006 resurrection arm of atomicPhase
  (comment placeholder; zero work without __gc), gcstopem emergency weak
  clearing → the SEC phase, the genlink traverseudata site (lgc.c:574) →
  the userdata API.
- Phase 7: the generational GC engine and the generational write-barrier
  arms (GC-004) — internal/runtime/gcgen.go (new): genStep (lgc.c:1446-
  1470 verbatim: lastatomic≠0 → stepgenfull, the major base/inc formula
  GCestimate + base/100×genmajormul, the fullgen escalation with the
  reclaim-at-least-half good/bad decision), stepgenfull (:1406-1427 — the
  9/8 threshold newatomic < lastatomic+(lastatomic>>3) deciding
  atomic2gen versus the bad path that parks the collector incremental),
  youngCollection (:1250-1291 — markold of the firstold1 restart set,
  the atomic, the two sweepgen regions with the boundary rotation
  reallyold=old1, old1=*psurvival, survival=allgc "all news are
  survivals"; the finobj/tobefnz passes are registered GC-006), sweepgen
  (:1119-1152 — dead is plain iswhite since generational sweep survivors
  are all black, G_NEW objects recolored white + G_SURVIVAL, nextAge
  advancement, firstold1 establishment; the returned slot pointer is
  never nil), sweep2old (:1081-1105 — survivors G_OLD, threads relinked
  on grayagain "threads must be watched"), whitelist, correctGrayList
  (:1170-1203 — white removed, TOUCHED1 blackened + TOUCHED2 + REMAIN,
  threads REMAIN, old objects age-advanced + removed), markOld +
  reMarkObject (:1222-1233 / :297-329 — no white gate; strings black
  leaves, open upvalues gray), finishgenCycle (:1238-1244 "skip
  restart"), atomic2gen (:1296-1316 — the single assignment
  reallyold=old1=survival=allgc "everything alive now is old"),
  setminordebt (RAW, no ÷4), enterGen/enterinc/changeMode/fullgen, and
  the kind dispatch in Step/FullGC. **The genLink discovery** (lgc.c:
  429-438, the missing piece this task): a touched container's tail
  call in traversestrongtable (:538) — G_TOUCHED1 parents relink onto
  grayagain, G_TOUCHED2 parents age to G_OLD without relinking; the
  three call sites remapped (518 = traverseephemeron → GC-005, 538 =
  strong tables → this task, 574 = traverseudata → the userdata API).
  The barrier arms: barrierForward's generational arm (keepinvariant →
  reallymarkobject + setage G_OLD0 "restore generational invariant";
  KGC_GEN sweep does nothing — "its sweep does not distinguish whites
  from deads") and barrierBackward's age arms (TOUCHED2 → set2gray
  WITHOUT relinking — "already in gray list?" — else relink + setage
  G_TOUCHED1); traversethread's isold arm (old threads watched
  permanently — their stack writes need no barriers); the gc package's
  generational fields (lstate.h boundary model), age discipline
  (ChangeAge/IsOld/nextAge), SweepGen/Whitelist/UnlinkAt; the GCGen
  arms of lua_gc and collectgarbage land (the registered ErrUnimplemented
  boundary removed; the gc003 boundary test transitions to
  TestCollectgarbageGenerationalSwitch — expectation moved with the
  implementation, official live re-capture verified, no failing test
  deleted). Key discovery from the first-run failures: the missing
  genLink broke the TOUCHED1 watch chain (atomic's propagateall consumed
  grayagain and the parent left the watch forever — the retention stress
  test exposed it; the verbatim port fixed it). The full watch lifecycle
  is now pinned across three minors: store → barrier TOUCHED1 + relink →
  atomic traversal + genLink relink → correctGrayList TOUCHED1→TOUCHED2
  REMAIN → quiet minor TOUCHED2→OLD unwatched → markOld restart set
  (OLD1→OLD + reMarkObject). Probe goldens captured BEFORE the
  implementation (/tmp/gc004 gn01-gn05, official 5.4.9); tests: +39 RUN
  nodes (gc 9 + runtime 14 + gcapi/base transitions 4 + integration 6;
  suite 2420→2459, 0 FAIL), corpus p101-p105 whose differential runs PASS
  against the official interpreter; race clean; gofmt/vet clean; coverage
  cross-union 6551/6908 = 94.8% re-measured after go clean -testcache
  (gc/gc.go 100.0%, runtime/gc.go 94.2%, gcgen.go 92.8% — the 9 uncovered
  statements are the weak-table default arm (GC-005), upvalue arms and
  unreachable defensive nil guards, registered); §7 gates all met. CLI
  generational startup (lua.c:645-646) stays a Phase 10 registration.

- Phase 7: the collectgarbage library surface (GC-003) — the lua_gc
  mirror (internal/runtime/gcapi.go, lapi.c:1134-1229 verbatim: the
  GCSTPGC entry gate invalidates every option including GCGen; the
  stop/restart/collect family; the count KB + countb remainder split;
  the step debt=1 signal with the temporary gcstp clear-and-restore and
  the cycle-end return; gcInc's previous-mode formula, non-zero-only
  parameter application and changemode's lastatomic=0 tail; the 32-bit
  va_arg int truncation at the datum boundary) and the
  luaB_collectgarbage mirror (internal/stdlib/base/collectgarbage.go —
  the first base-library package, lbaselib.c:199-256 verbatim: the
  verbatim option table with checkoption's zero-based index, the
  optstring number coercion before the scan, the optinteger chain with
  intererror's message arms (string coercion via the official str2num
  grammar + exact-integral floats), checkvalres/pushmode's nil and
  mode-name arms, and the count k+b/1024.0 KB float). The generational
  switch is a registered boundary: GCGen fails loudly (ErrUnimplemented
  converted to a script-visible Lua error, no side effects) until
  GC-004 lands the generational engine. The lu_byte parameter caliber
  verified verbatim (lstate.h:267-275 + lgc.h:131-136: stored ÷4, NO
  range validation — silent truncation IS the official behavior;
  setpause(5000) reads back 904, setpause(-100) reads back 924,
  setpause(4294967596) truncates to 300 through the (int) cast). Probe
  goldens captured before the implementation (/tmp/gc003 cg01-cg09 +
  /tmp/gc003m m01-m03, official 5.4.9); tests: 11 runtime + 13 base
  unit tests, the 11-node integration battery (exact official goldens +
  the registered generational divergence), and 8 corpus entries
  p93-p100 whose differential runs PASS against the official
  interpreter (the incremental prefix aligns the embedded default with
  the CLI's generational startup, lua.c:645-646 — a Phase 10
  registration). Suite 2369→2420 RUN nodes, 0 FAIL; race clean;
  coverage cross-union 6377/6724 = 94.8% (gcapi.go 98.2%,
  collectgarbage.go 93.6%, gc/gc.go 100%).

- Phase 7: the incremental GC engine (GC-002) — the GCS nine-state state
  machine (singlestep, lgc.c:1589-1650 verbatim: restart → propagate one
  gray-pop per step → enteratomic with the atomic phase INSIDE the step →
  the three sweep passes → swpend → callfin → pause; GCSatomic stays
  internal to enteratomic and is never observed at a step boundary),
  incstep's debt arithmetic (lgc.c:1672-1688, WORK2MEM = gcValueSize 32),
  luaC_step's gcrunning gate (a stopped collector parks the debt at -2000
  instead of stepping, lgc.c:1695-1705 — the s02 golden), setpause's three
  branches (normal estimate×pause/PAUSEADJ, positive-debt clamp, MaxLMEM
  truncation — lgc.c:1063-1074), fullinc (lgc.c:1715-1727 — the
  keepinvariant prologue sweeps an interrupted half-marked cycle back to
  white before a complete new cycle; the GCestimate==total post-condition
  holds by construction), and the grayagain rewalk machinery (traversethread
  links traversed threads during propagate, lgc.c:636-637 — so coroutine
  stack writes need no barriers; the atomic drain re-traverses and catches
  them). Both write-barrier directions: the forward barrier (luaC_barrier_,
  lgc.c:208-223 — keepinvariant marks the white child immediately, the
  sweep/pause states demote the black parent to white per the release
  caliber) wired into SetUpvalue/closeupval/pushclosure, and the backward
  barrier (luaC_barrierback_, lgc.c:230-240 — black parent + white child
  grays the parent onto grayagain) fired by table.Set/SetList/setHash.
  The three opcode step sites (NEWTABLE/CONCAT/CLOSURE) raise top to the
  live boundary before stepping (the official checkGC pre-hook,
  lvm.c:1139-1142; the compiler-ordering invariant — constructors anchor
  first, temporaries are written after — proved by luac disassembly) so
  the atomic dead-slice clearing can never wipe live frame registers.
  Three first-run defects diagnosed and fixed honestly: SetBlack's
  white-bit clear per set2black (lgc.c:79-80 — marked strings were being
  freed after the flip because the string leaf shortcut kept its stale
  white bit; the root cause of every runtime GC first-run failure), the
  CLOSURE top raise (the same clearing wiped the frame — "result = nil"),
  and a test-setup stack-discipline correction (raw writes above top are
  dead slots by official caliber). A semantic discovery: the coercion-GC
  interaction — the official guarantees the in-place tostring coercion
  (lvm.c:628-630) but not the dead slot's leftover, so both calibers
  (parked steady state survives / fresh state nil-clears) are pinned.
  Tests: +25 RUN nodes (2344→2369, 0 FAIL) — nine gc-package primitive
  tests (the set2black regression, sweeplist verbatim semantics ×3,
  barrier gates, newstate defaults, setdebt clamp, param round-trip,
  state predicates), eleven runtime engine tests (state-machine sequence,
  reclamation + parking + estimate==total, the gcrunning gate, setpause
  branches, both barrier branches, the s03/s11 goldens, closeupval color
  discipline, the grayagain thread rewalk, FullGC from mid-cycle), three
  vm step-site e2e subtests, and the concat coercion dual-caliber
  subtest; the s01-s13 official probe goldens were captured from the
  5.4.9 reference FIRST. internal/gc 100%; cross-union 94.8%; full suite
  race clean; two registered divergences → TD-005(8)(9) (initial debt
  1544 vs official 0 — pacing only; the unconditional CLOSURE top raise —
  conservative), plus the TD-005 item (5) wording corrected per the
  official luaC_fix verbatim (internal strings only; main-thread immunity
  IS the always-root mechanism).
- Phase 7: the GC base engine — stop-the-world atomic mark/sweep (GC-001).
  New internal/gc leaf package: the object header mirroring the official
  CommonHeader GC fields (the marked-byte bit layout ported verbatim from
  lgc.h — WHITE0BIT/WHITE1BIT/BLACKBIT/FINALIZEDBIT/TESTBIT plus the G_*
  age codes for GC-004; an explicit carrier back-pointer replaces the C
  container_of), the per-group Ledger (the official lmem.c debt arithmetic:
  gettotalbytes = totalbytes + GCdebt, malloc/free debt updates, and
  luaE_setdebt's invariant — void, verified against lstate.c:89-95), and
  the Group (allgc chain + current white + ledger — the official
  global_State's GC block). New runtime engine: State.Collect runs one
  full cycle — root marking of the main and running thread OBJECTS
  (mirroring atomic()'s markobject roots; the official twups/remarkupvals
  arm is subsumed by the Upvalue.Owner pointer chase), a worklist drain
  equivalent to propagateall's convergence, the white flip (lgc.c:1563),
  and the sweep (sweeplist's prev-splice + survivor recolor; dead threads
  first run the luaE_freethread mirror — closing their open upvalues so
  escaped closures keep reading their captured values: the probe-pinned
  g03 "alive" golden). The traverse arms mirror reallymarkobject/
  traversethread/traversestrongtable/traverseproto/traverseLclosure, and
  traversethread nil-clears the dead stack slice like the official atomic
  branch. Registration happens at Lua-context chokepoints (threads chain
  at birth like the official LX header, upvalues at FindUpvalue, tables at
  Join/Wrap — OP_NEWTABLE wired in the VM) plus a lazy net that chains any
  object the collector first observes (the pure value constructors carry
  no State context — registered deviation). value.Object and runtime.
  Upvalue carry headers; bytecode.Proto exposes its literals and nested
  protos through the runtime.GCProto interface (the import direction
  forbids runtime -> bytecode; protos themselves stay unchained —
  registered). Tests: +26 RUN nodes mirroring the official g01-g03 probe
  goldens at the Go level (cyclic-table exact reclamation, suspended-
  coroutine stack survival, open-upvalue resurrection), a six-case root-
  coverage matrix, closure and table reference cycles, main-thread
  immunity across cycles, white alternation, stale-stack-slot clearing,
  ledger invariants, and three end-to-end VM checks. internal/gc coverage
  100%; cross-union 94.7%; full suite 2344 RUN / 0 FAIL / race clean.
- Phase 6: the coroutine nesting/switching/combination matrix and the
  TD-002 native-reentrance verification (COR-007). Sixteen official
  probe programs (n01-n15, n10b) captured from the 5.4.9 reference
  FIRST, then mirrored end-to-end as corpus entries p77-p92 (official
  p-name goldens; e2e + differential green on the first run after the
  one real divergence below was fixed). The battery pins, with source
  citations: no call-depth limit in 5.4 (unbounded tail recursion
  reuses frames forever; bounded non-tail recursion hits LUAI_MAXSTACK
  — 1M slots — and raises the luaG-decorated "stack overflow" with a
  full traceback on the main thread); the LUAI_MAXCCALLS=200 C-nesting
  budget for resume chains (llimits.h:254-255, ldo.c:873-876 — nested
  resume chains accumulate `nCcalls` because each level inherits
  `from.NCCalls()`, so a 400-deep chain dies with "C stack overflow"
  while the intermediate threads stay suspended); the local-
  declaration-initializer scoping rule (`local x = <closure referencing
  x>` in ONE statement resolves the inner reference to the GLOBAL —
  a local's scope starts at the statement AFTER its declaration; the
  two-statement form and `local function` sugar are proper upvalues);
  the per-metamethod yield permission record (every one of the eight
  attempted metamethods — `__index`, `__newindex`, `__concat`, `__len`,
  `__eq`, `__unm`, `__add`, `__lt` — plus `__call` yields cleanly in
  5.4.9; the "attempt to yield across metamethod/C-call boundary"
  message does NOT exist in 5.4 — only ldo.c:910's C-call boundary and
  ldo.c:912's outside-a-coroutine); the five `__close`×coroutine
  contracts (a yield inside `__close` during `coroutine.close` raises
  the C-call boundary error because `callCloseMethod` branches on the
  yy flag, lfunc.c:114-117; a pending `<close>` survives a yield and
  runs at block exit; resuming inside `__close` works; an error in
  `__close` still lets the remaining LIFO closes run; an UNPROTECTED
  error in a coroutine body skips `__close` entirely); the auxwrap
  decoration condition (decorated when a Lua frame sits one above the
  wrap closure, bare when pcall's C frame does — lcorolib.c:73-92);
  and `luaG_runerror`'s decoration rule (chunk:line only when
  `isLua(ci)`, ldebug.c:848-862 — at `lua_yieldk` the current frame is
  `coroutine.yield`'s C frame, so the boundary message is BARE).
  `tests/integration/coroutine_matrix_test.go` adds what the corpus
  cannot carry: the compile-time rejection of `...` outside a vararg
  function (harness plain-error channel) and
  `TestTD002NativeReentersLuaInCoroutineContext` — TD-002 (ADR-0005):
  a Go native called from a coroutine body re-enters the run loop IN
  THE COROUTINE'S CONTEXT through `CallNoYield` (the official
  `lua_call` path, lapi.c:1020 → ldo.c:677-679); the re-entered code
  sees `coroutine.running() == co`, reports `isyieldable` false, and a
  yield inside it raises the bare boundary error recoverable through
  the body's own pcall (the protection boundary restores the leaked
  nyci count, ldo.c:145), leaving the body yieldable afterwards. The
  other TD-002 half — "Go functions must not carry Lua stack
  references across coroutines" — is API-layer validation registered
  for Phase 10 (no public API surface exists yet). The official
  `coroutine.lua` suite differential is classified honestly: it runs
  standalone clean on the official binary (exit 0, "OK" — its C-API
  sections are guarded by "testC not active"), the all.lua framework
  baseline is blocked on C test libraries absent from the reference
  build (main.lua:67, 'lib2-v2'), and against golua54 it stays BLOCKED
  on Phase 8/10 dependencies (require'debug at suite line 6, the T
  framework, string.*/table.*/math.*) — SKIP/UNSUPPORTED registered in
  TASKS COR-007 with the dependency inventory. GC survival of
  suspended threads (ADR-0005 validation item 5) is deferred to Phase
  7 (`internal/gc`/`internal/memory` are still placeholders).

- Phase 6: the full coroutine library (`internal/stdlib/coroutine`,
  COR-006) — the rest of the `lcorolib.c` surface, ported function by
  function against probe goldens captured from the official 5.4.9
  reference FIRST, then implemented. `auxresume` (lcorolib.c:32-53:
  both `lua_checkstack` budget branches with the official literal
  messages, result xmove on success, one-value error xmove on failure),
  `coroutine.resume` (56-70 — NEVER raises: `(false, message)` is
  returned via push + `insert(-2)`), `auxwrap` (73-92 — the raw
  `lua_status` decides the close pass; string errors are decorated
  with the wrap call site via `luaL_where(1)` before `lua_error`),
  `coroutine.create` (95-102), `coroutine.wrap` (105-109 —
  `pushcclosure` consumes the thread as upvalue 1; golua54's
  `NativeFunc` has no upvalue channel, so the Go closure captures the
  thread — registered divergence), `coroutine.yield` (112-114 — yields
  everything on the stack), `coroutine.status` (149-153, the four-state
  `statname` vocabulary), `coroutine.isyieldable` (156-160 — no
  argument queries the RUNNING thread), `coroutine.running` (163-167),
  and the `luaopen_coroutine` surface (`NewLib`, 206-209 — plain table
  via `luaL_newlib`; the test harness `NewEnv` now registers it, so the
  corpus constraint text and the integration battery run the REAL
  library). `lua_pushthread` (lapi.c:624-630) pushes the thread's own
  GC object — officially the `lua_State`'s LX header, one per state —
  so `NewThreadValue` caches one object per `State` and keeps the
  identity (`coroutine.running() == coroutine.running()`, suite
  coroutine.lua:788; probe ident). The raw-status choreography is
  pinned by probes: `luaE_resetthread` (lstate.c:330-349) sets
  `status = LUA_OK` before the close pass and never restores it, so a
  second call on a completed or errored wrap takes `auxwrap`'s skip
  branch and raises the bare precheck message (probe w07) — hence the
  `RawStatus()` accessor instead of `CoroutineStatus`. `error()`'s
  decoration inside a wrap is fully explained: `luaB_error`
  (lbaselib.c:114-124) decorates with its own CALL site, `auxwrap`
  prepends `luaL_where(1)` — and C frames carry `currentline == -1`,
  so a direct `pcall(w)` decorates with "" (invisible) while a Lua
  caller decorates with its call line (probe w04:
  `w04.lua:6: w04.lua:3: boom` — the double decoration, with the
  `return w()` tail call's saved line resolved through the caller's
  Lua frame). Registered divergences (TASKS COR-006): CheckStack
  grows-on-demand vs the official checkstack failure budget; Go-level
  Resume/close failures ride the error channel (no Lua-stack value);
  the error-value bridge (the official resetthread re-derives from the
  raise-site duplicate — golua54's dead marking pushed ONE copy, which
  auxwrap puts back on co before CloseThread); the decoration's
  `insert`+`concat` collapses to a string replace; cocreate/getco names
  are parameterized (probe w6: the official dynamic `ar.name` resolves
  wrap's internal cocreate to 'coroutine.wrap'). Tests: 16 unit tests +
  a 13-probe integration battery + the thread-identity test
  (2251→2283 RUN nodes, 0 FAIL, race clean). Coverage (TD-004
  discipline): cross-union 94.8%, global raw 91.0%, runtime self 94.5%;
  stdlib/coroutine union 80.3% — below the §7 stdlib target of 85%;
  the remaining 28 statements are budget-exhaustion defensive branches
  (reachable only in >1M-slot exhausted states, some structurally
  dead), registered as COR-008 with the analysis. The official
  coroutine.lua full-suite differential is dependency-blocked (debug
  library, stdlib loader, T module — Phase 8/10) and lands with
  COR-007.

- Phase 6: coroutine.close and the `<close>` machinery
  (`internal/runtime` + `internal/stdlib/coroutine`, COR-005) — the
  close side of the coroutine library, ported verbatim. The official
  `yy` (yieldable) matrix is now fully mirrored: `closepaux` runs
  yy=0 (ldo.c:944-947), `finishpcallk` yy=1 (ldo.c:708),
  `moveresults` yy=1 (ldo.c:478-481 — its producer `lua_toclose` is a
  Phase 10 C-API concern with no golua54 producer, registered),
  OP_CLOSE yy=1 (lvm.c:1598), OP_RETURN k=1 yy=1 (lvm.c:1735), and
  `callclosemethod` dispatches on it (`if (yy) luaD_call else
  luaD_callnoyield`, lfunc.c:114-117). `luaE_resetthread`
  (lstate.c:330-347) now carries the NORMALIZED status into the close
  pass, so a coroutine dead-from-error hands the ORIGINAL error to its
  `__close` methods; `lua_closethread` (lstate.c:350-357) inherits
  only the MASKED C-call depth (getCcalls, lstate.h:107). The
  `finishpcallk` re-entry ordering (ldo.c:701-718) is fixed:
  `Close(yy=1)` runs BEFORE the recst is cleared, so a `__close` that
  yields preserves recst for re-entry (probe c08). New
  `coroutine.CloseNative` + `getco` (`internal/stdlib/coroutine/
  close.go`, lcorolib.c:170-189 / 20-24): dead/suspended threads
  close (status OK → true, else false + message xmove'd to the
  caller); normal/running raise "cannot close a %s coroutine".
  `coro.go` gains the resetthread error branch, `CloseThread`, and
  `XMove` (lua_xmove, lapi.c:128-139). The `<close>` attribute lesson
  is recorded honestly: tbc registration requires the `<close>`
  ATTRIBUTE (the compiler emits OP_TBC only for the attribute) — the
  first probe battery used plain locals, so no `__close` was ever
  registered and every golden was wrong until the bodies were
  rewritten. The direct-Resume terminal geometry is also recorded
  honestly: after a direct `Resume` completes the body the results
  stay on the coroutine's stack (auxstatus reports "suspended"), while
  the official `coroutine.resume` xmove's them off via `auxresume`
  (lcorolib.c:50) → dead; the tests xmove the results off to reach the
  official terminal state (the library xmove is COR-006). Probe battery
  /tmp/cor005 (c01-c16/p1-p8/p4b, re-captured from the official 5.4.9
  build BEFORE the implementation) pinned every golden verbatim: LIFO
  close order + nil errobj (c01), the bare "cannot close a running
  coroutine" (c04), a failing `__close` → false + decorated message +
  a second close succeeding (c05), the yy=0 yield ban "attempt to
  yield across a C-call boundary" (c06), the finishpcallk re-entry
  delivering (false, "c08.lua:5: boom") (c08), OP_RETURN yy=1 (c09),
  getco's argument checks (c10), the non-callable `__close` "attempt
  to call a boolean value" with NO metamethod suffix (c13 — close
  calls go through luaD_call, not the metamethod-dispatch path the
  namer tracks), and dead-from-error carrying the original error
  (p4b). 21 new test nodes (6 runtime close_test.go, 4
  stdlib/coroutine close_test.go, 9+2 subtests integration
  coroutine_close_test.go). Results: 2251 RUN nodes 0 FAIL, race
  clean, coverage global raw 91.7% / cross-union 95.1% (5759/6056) /
  vm 90.0% / runtime 94.6% / lexer 98.4 / parser 96.7 / compiler 91.9
  / value 96.4 / table 99.6 — all §7 targets met; stdlib/coroutine
  union 84.6% (new package; 4 Go-level defensive branches uncovered —
  registered, the library completes in COR-006). Registered
  deviations: getco's name is parameterized (the official uses a
  dynamic ar.name), XMove's G(from)==G(to) has no official
  counterpart, moveresults has no producer, a Go-level close failure
  rides the error channel (no official counterpart), the
  direct-Resume terminal state is simulated via xmove. COR-005
  complete (commit 7074aea).

- Phase 6: coroutine error propagation — dead marking and errcode
  classification (`internal/runtime`, COR-004) — the runtime side of
  the official error channel, ported verbatim. `lua_resume`'s tail
  (ldo.c:866-893) is now mirrored in full: after `precover` walks the
  chain and finds no recovery point, the thread is marked DEAD —
  `L->status = cast_byte(status)` (ldo.c:884), `luaD_seterrorobj`
  places the error object at the top (ldo.c:91-109), `ci->top` pins
  to it (ldo.c:886) — and `*nresults` is set on this path too (the
  ldo.c:889-891 assignment runs after the branch). New `error.go`
  `ErrErrHandling`: the official `luaD_errerr` (ldo.c:200-211,
  LUA_ERRERR — "error in error handling", raised bare/undecorated
  without the errfunc mechanism, which is what ends the
  handler-recursion). The errcode rides the TYPE (golua54 errors are
  values): `errcodeOf` classifies it for the dead marking
  (`*ErrErrHandling` → StatusErrErr, `*Error` → StatusErrRun;
  LUA_ERRMEM/LUA_ERRSYNTAX have no producer on this path — Go
  allocation failure is process-fatal, ERRSYNTAX is load-time).
  `raiseErrErr` now returns it, and the two direct `err.(*Error)`
  assertions in `ccall` became the `errors.As`-based `isLuaError` so
  the wrapper leaks the C-call count exactly like the official errerr
  longjmp (which skips the ccall decrement, ldo.c:118 +
  lstate.c:170-175 — the leak is what drives the count to the 220
  handler-recursion ceiling). Go-level failures get NO dead marking
  (a documented divergence: the official has no Go errors — the frame
  chain survives and a re-resume reports "non-suspended").
  `resumeError` (ldo.c:795-801) leaves *nresults unset exactly as
  the official does — which is why the coroutine library's error
  branch hardcodes a one-value xmove (lcorolib.c:50). Probe battery
  /tmp/cor004 (e01-e05/e03b, captured from the official 5.4.9 build
  BEFORE the implementation) pinned every golden verbatim: the dead
  marking + `coroutine.status` "dead" + the three re-resume messages,
  table/boolean/number error objects passing through AS-IS (no
  stringification), the failing-xpcall-handler recursion ending in
  the bare "error in error handling" inside a coroutine, and the
  deep-chain budget. The deep-chain test's first run failed and a
  trace pinned the real boundary: co_200's worker ccall (inc=0) trips
  `checkCStack` BEFORE precall at depth 200 — co_200 is dead-marked
  and its body never runs, so the resume pre-check budget path
  (ldo.c:874-876) is unreachable from inside a Go-driven chain (it is
  pinned directly by the budget-resume_error subtest); the stub was
  rewritten to the observe-and-complete shape (e04's "print and
  return"). 16 new test nodes (7 resume: dead-marking
  rewrite/extension + ErrErr + identity×3 + self-resume + deep chain;
  8 new end-to-end integration tests in `coroutine_error_test.go` —
  e01's decoration pinned verbatim ("e01.lua:2: boom", the body
  layout matching the probe file's line), e03b's bare "error in error
  handling" and the succeeding-handler "H:e03b.lua:1: x", e05's
  drained re-resume dead for both nargs=0 and nargs=99). Results:
  2230 RUN nodes 0 FAIL, race clean, coverage cross-union 95.1%
  (5708/6002) / global raw 91.9% / runtime self 94.5% / vm 90.0% —
  all §7 targets met. Scope reading registered: coresume/auxwrap/
  auxresume/xmove (the library functions) belong to COR-006 per its
  explicit task line; COR-004 completes the runtime side and pins
  the state contracts auxresume's error branch consumes. The
  wrap-propagation differential is blocked until COR-005
  (closethread) + COR-006 (xmove). COR-004 complete (commit 70d157c).

- Phase 6: yield/resume core mechanism (`internal/runtime` +
  `internal/vm`, COR-002) — the suspension machinery every coroutine
  task builds on, ported verbatim from the official 5.4.9 source.
  New `resume.go`: `YieldError` (the official `luaD_throw(L,
  LUA_YIELD)` (ldo.c:926) as an explicit value — ADR-0008's third
  taxonomy category: neither a Lua error value nor a Go-level
  failure), `Yield` (lua_yieldk, ldo.c:901-929 — the yieldable guard
  fires first with both forbidden-position messages verbatim, then
  status, then `ci->u2.nyield`, then the hook-only isLua branch in
  the official order), `Resume` (lua_resume, ldo.c:861-893 — the
  three pre-check messages, masked depth inheritance (only getCcalls
  propagates — a coroutine resumed inside a noyield region stays
  yieldable), the budget check outside the worker, and the
  rawrunprotected net that restores ONLY the count, never the
  frames/ci/top the suspended geometry needs), `resumeWorker`
  (ldo.c:811-839 — the first resume calls the body with inc=0; the
  re-entry poscalls the resume ARGUMENTS as the yield's return
  values, the y01/y04 pin), `unroll` (ldo.c:762-773), `resumeError`
  (ldo.c:795-801 — which leaves *nresults unset, exactly why the
  coroutine library hardcodes a one-value xmove), and
  `rawRunProtected` (ldo.c:135-147). `CallInfo.Nyield` (the u2
  union slot, lstate.h:197-199); `Pcall` passes `*YieldError`
  through without restoring; a fifth VM seam `luaFinishOp` with
  `vm/resumeop.go`'s `finishOp` — the luaV_finishOp call-family arm
  (lvm.c:877-883: the official takes NO action for OP_CALL/
  OP_TFORCALL because its savedpc already points past the call;
  golua54's current-instruction SavedPc policy needs the explicit
  +1; every other arm is a loud ErrUnimplemented boundary until
  COR-003). A COR-001 gap found and fixed here, honestly recorded:
  the main thread is born non-yieldable (incnny, lstate.c:382) —
  COR-001 did not port it (probe y03 disagreed); `NewState` now
  seeds the marker and `NewThread` clears it (preinit_thread
  fidelity), with a `TestMainThreadNonYieldable` regression. 38 new
  test nodes (30 runtime + 1 coroutine + 7 vm — the vm tests run
  REAL compiled programs end-to-end: value passing, multi-values,
  three-step suspension chains, nested-frame unroll, the __index
  yield boundary, and a yield inside a generic-for iterator through
  the official yieldable iterator path, lvm.c:1838); all three
  implementation-period defects the tests caught were test-geometry
  bugs (the yielding frame at re-entry is ALWAYS a C frame), the
  implementation was never bent. Results: 2177 RUN nodes 0 FAIL,
  race clean, coverage global raw 92.2% / cross-union 95.3%
  (5560/5837) / runtime self 94.3% / vm 90.3% / resume.go 45/45 /
  resumeop.go 5/5 — all §7 targets met under the TD-004 discipline
  (-count=1, position cross-checks clean both rounds, union
  dedup). Interim divergences registered explicitly for COR-003/004
  (pcall path-2 yield crossing, dead marking, precover/findpcall,
  finishCcall/finishpcallk, k-continuation, errcode classification,
  finishOp's non-call arms). COR-002 complete (commit 127f13d).

- Phase 6: unroll + C continuations — yield crossing protected calls
  (`internal/runtime` + `internal/vm` + `tests/harness`, COR-003) —
  the machinery that lets a coroutine suspend from inside a `pcall`/
  `xpcall` and recover an error back to a yieldable boundary. New
  `cont.go` mirrors the official continuation path verbatim:
  `PcallK` (lua_pcallk, lapi.c:1043-1082 — both paths selected exactly
  as `k == NULL || !yieldable(L)`; path 2 marks the frame CIST_YPCALL
  and saves k/ctx/funcidx/old_errfunc, and a suspension or error passes
  through WITHOUT cleanup because the official longjmp skips the
  CIST_YPCALL clear and errfunc restore, lapi.c:1078-1080);
  `finishpcallk` (ldo.c:701-718 — RecvErr nil → LUA_YIELD with no stack
  change, else close + seterrorobj + LUA_ERRRUN, consuming RecvErr);
  `finishCcall` (ldo.c:734-754 — the CLSRET poscall redo, else the k
  arm with finishpcallk first for YPCALL frames and a loud
  ErrUnimplemented boundary for a k-less C frame — the lua_callk
  yieldable path, Phase 10); `findpcall` (ldo.c:780-787, bounded by the
  base sentinel exactly like `ci != &L->base_ci`); `precover`
  (ldo.c:850-858 — the retry loop); `adjustresults` (lapi.h:26-28).
  `CallInfo` gains the u.c/u2 equivalents (K/Ctx/FuncIdx/Nres/
  OldErrfunc/RecvErr) and the CIST_YPCALL/CIST_CLSRET bits
  (lstate.h:214/219). The resume worker grows the k branch
  (ldo.c:829-833). `resumeop.go` completes luaV_finishOp (lvm.c:822-
  885) — the MMBIN family, the GET family, the comparison arms with
  the CIST_LEQ clear/negate and the JMP-skip logic, CONCAT's
  reposition-and-re-concat, CLOSE/RETURN's repeat arms, under the
  SavedPc translation rule (golua54's SavedPc = official savedpc - 1,
  the savepc macro at lvm.c:1113 points PAST the interrupted
  instruction); `tmmeta.go` carries the CIST_LEQ mark. The harness
  `pcall`/`xpcall` are rewritten as path-2 calls with the official
  finishpcall continuation (lbaselib.c:461-496, including xpcall's
  lua_rotate(3,2) layout). **The core defect, diagnosed and fixed
  honestly**: the first unroll returned after the first C frame,
  abandoning the chain — the official `unroll` (ldo.c:762-773) is a
  `while` that RE-READS `L->ci`, so a frame that completes pops itself
  and the walk continues below it. Probe p02/p03/p08 failed and a
  trace log pinned the root cause (the body frame never resumed; the
  leftover `[false, errObj]` was misclassified as completion); p01/p11
  had "passed" only because the leftover stack geometry happened to
  match. The fix (`continue` after a successful finishCcall, error →
  return for precover's retry) made all six cross tests pass, and the
  stack arithmetic for p01/p02/p03 was hand-traced frame-by-frame
  against the official goldens (including the vararg `ci->func -=
  nextraargs + nparams1` restore, lvm.c:1725-1745). A false comment
  claim ("pinned by a hand-built-frame unit test") was caught by grep
  and made true by adding the test rather than weakening the comment.
  37 new test nodes (16 continuation + 7 resume + 8 finishOp + 6
  end-to-end cross tests running REAL compiled programs through the
  real VM — p01 xpcall yield crossing, p02 nested pcall, p03 precover
  error recovery, p08 deep pcall x3, p09 xpcall handler, p11 multi-
  result yield; goldens captured from the official 5.4.9 build BEFORE
  the implementation). Results: 2214 RUN nodes 0 FAIL, race clean,
  coverage cross-union 95.1% (5692/5983) / global raw 91.9% / runtime
  self 94.8% / resume.go 77/77 / cont.go 76/80 — all §7 targets met.
  Registered divergences: the finishpcallk Close-error path and the
  closepaux yy matrix → COR-005; dead marking + errcode
  classification → COR-004; defensive SetTopUnfilled/structural
  boundary returns registered; lua_callk/lua_toclose/the k producer →
  Phase 10 C API; Go-level failures travel Resume's error channel (the
  official has no Go errors). COR-003 complete (commit a76d842).

- Phase 6: coroutine state model and thread object (`internal/runtime`,
  COR-001) — the foundation every coroutine task stands on. New
  `coro.go` mirrors the official thread-state machinery verbatim:
  `ThreadStatus` (the `L->status` byte, lua.h:48-54, plus LUA_ERRFILE)
  with the official `errorstatus` predicate; the `auxstatus` four-state
  machine (`CoroutineStatus`, lcorolib.c:127-146) with the COS enum and
  statname strings ("running", "dead", "suspended", "normal" — dead is
  index 1, not alphabetical); `NewThread` (lua_newthread, lstate.c:
  293-317 — independent state, mainthread link inherited from the
  creator so nested creation still points at the true main); thread
  values (`KindThread` payload = the state, typed-nil trap rejected per
  ADR-0008); and `ResetThread` (luaE_resetthread, lstate.c:330-347 —
  unwind to the base sentinel, unconditional status=OK "so it can run
  __close metamethods", CloseProtected level 1 reuse; the close-error
  path is a registered ErrUnimplemented boundary until COR-004).
  `state.go` gains the `status`/`mainthread` fields, the RELATIVE
  `GetTop` (lua_gettop, lapi.c:176-178 — top minus the frame's function
  slot; the discovery that resolves the fresh/completed coroutine
  geometry and the task line's disproven "base_ci.func = stack-1 dummy"
  guess), `HasFrames` (lua_getstack level 0), and the masked `NCCalls`
  (getCcalls, lstate.h:107). `call.go` gains the noyield marker port
  (`nyciInc` = 0x10001, lstate.h:117; `Yieldable`; `Call`/`CallNoYield`
  over a shared `ccall` with the official increment semantics — the
  TD-002 basis) and `error.go` fixes a latent bug the port exposed:
  `checkCStack` now reads the masked count (a raw comparison would
  misfire once the noyield half is set — bit 16 makes raw >= 220 always
  true, masking the == 200 "C stack overflow" case). Probe-first
  discipline: a C-probe battery against the official 5.4.9 build (fresh
  gettop=1 / completed gettop=0 for any result count / yield keeps
  frames / dead-resume messages) pinned the geometry before
  implementation; 23 new test nodes (16 functions + 7 subtests), 2139
  RUN nodes total, 0 FAIL, race clean. Coverage (measured with
  `-count=1`): global raw 92.2%, cross-package internal/ 95.2% (same
  metric as the VM-009 baseline), runtime 94.0%, state.go 100% — all
  §7 targets met. New `scripts/cover-union.py` (union-dedup parser for
  multi-section coverpkg profiles) and TD-004: coverage measurements
  must run with `-count=1` — Go's test cache replayed a stale coverpkg
  profile mid-task (mixing pre-edit and current block positions,
  reporting a false 88.3% against a true 95.2%). COR-001 complete
  (commit cb63e08).
- Phase 5: error level semantics — complete `error()` object refinement
  (`tests/harness` + `internal/lexer`, VM-009), and the Phase 5 sign-off.
  The harness `error` fixture now mirrors the official luaB_error
  (lbaselib.c:114-124) with the full level machinery: `luaL_optinteger`
  (lauxlib.c:455-458) accepts integers, floats with an exact int64
  representation, and numeral strings through the newly exported
  `lexer.NumberFromString` (the faithful luaO_str2num port the official
  `lua_tointegerx` string path uses via l_strton — the same basis Phase
  8's `tonumber` will build on). A number without an integer
  representation raises "bad argument #2 to 'error' (number has no
  integer representation)", a non-number "(number expected, got <type>)",
  both decorated with the caller frame through luaL_error/luaL_where
  (lauxlib.c:235/217-228). The level is read BEFORE the object type
  check, a string object with level > 0 is decorated through
  `runtime.Where` (complete since VM-004), and `error()` with no
  arguments nil-fills slot 1 (`lua_settop`) instead of leaking stale
  stack content — fixing four divergences in the previous fixture
  (silently ignored string levels, float levels reading the wrong
  payload field, missing bad-argument errors, stale-slot reads). Corpus
  p64-p76 (13 programs) pin the geometry end-to-end against official
  5.4.9 goldens; 35 new harness unit nodes; differential 76/76. KI-026
  rescoped: traceback level comparison has no consumer at the language
  layer — deferred to the debug library (Phase 8, ldblib.c:435-443) and
  the CLI msghandler (Phase 10, lua.c:135-146), mechanism verified with
  citations, no speculative implementation. Phase 5 signed off:
  CMP-007/CMP-008/VM-007/VM-008/VM-009 all DONE (commit 7bd0786).
- Phase 5: `<close>` execution — to-be-closed variables (`internal/runtime`
  + `internal/vm`, VM-008) — the runtime half of KI-025, now resolved. New
  `internal/runtime/tbc.go` mirrors the official lfunc.c:95-240 machinery
  verbatim: `State.tbcList` is an ascending index list whose last element is
  the head (the official delta-field chain overlaid on stack TValues,
  lobject.h:151-157, is a C union artifact — an index list is
  observationally identical and relocation-safe). `NewTbcUpvalue` (official
  luaF_newtbcupval) enforces the strict caller contract `level > head`
  (lfunc.c:170 lua_assert — a violation panics per ADR-0008 case (a)),
  skips falsey slots (l_isfalse), and validates closability (checkclosemth):
  a value without `__close` raises the official "variable '%s' got a
  non-closable value", the name resolved through the luaG_findlocal geometry
  fallback ("(temporary)" / "(C temporary)" / "?", ldebug.c). `Close` runs
  the full official luaF_close chain — closeupvals FIRST (lfunc.c:228), then
  the tbc entries LIFO, re-reading the head each iteration (reentrant-safe
  for nested closes from `__close` frames), popping each entry BEFORE its
  `__close` call (a failed entry is never retried, ldo.c:963-967).
  `callCloseMethod` mirrors prepcallclosemth/callclosemethod: the
  metamethod is re-fetched at close time (a removed `__close` yields the
  official "attempt to call a nil value (metamethod 'close')"), the error
  object is placed at `level+1` BEFORE luaD_seterrorobj overwrites it
  (CLOSEKTOP: error forced nil, call area at top), EXTRA_STACK honored via
  CheckStack(3). `CloseProtected` mirrors luaD_closeprotected (ldo.c:954-972):
  each iteration saves/restores frames/ci/nCcalls, a Lua error raised by a
  `__close` REPLACES the error in flight and the remaining entries are
  retried with it; `Pcall`'s error path was reordered accordingly (frames
  restored first, then the close phase, then top restored). VM wiring:
  `OP_TBC` → NewTbcUpvalue (the halfProtect savestate is unobservable
  without traps/hooks); `OP_CLOSE` → the full chain; `OP_RETURN` k=1 lifts
  top to ci.Top then closes with CLOSEKTOP placement (lvm.c:1724-1744);
  `OP_TAILCALL` k=1 gained the official pending-tbc guard (lvm.c:1710-1715
  lua_assert — the compiler suppresses such shapes, lparser.c:1826);
  `OP_TFORPREP`'s ErrUnimplemented boundary was removed — the generic-for
  fourth value registers at prep time (it already sits in R[A+3] from the
  iterator-expression call, r04 disassembly "CALL 2 1 5; 0 in 4 out" then
  TFORPREP). A fourth VM seam `SetTbcVarNamer` (objname.go tbcVarName)
  names non-closable variables from the frame's debug info. Dispatch now
  covers the ENTIRE official opcode enum (83/83, script-verified against
  the enum); a code word outside [0, NumOpcodes) is reported as
  *ErrIllegalInstruction (malformed bytecode — OpCode.String() panics out
  of range, so the diagnostic names it numerically). Harness: new
  `tostring` native (luaB_tostring scalar mirror, lbaselib.c:499-503 —
  reference kinds refused loudly, same policy as print; this was the root
  cause of every e2e corpus failure, including p50's "error in error
  handling" from the crashing xpcall handler). Corpus: 25 new programs
  p39-p63 with official 5.4.9 goldens (block exit, function return,
  top-level return, LIFO, pcall/xpcall boundaries, error replacement,
  4th-value closable and "(for state)" non-closable byte-exact,
  metamethod removal, goto out/over, break in loops, slot reuse, vararg
  return) — all match the hand-derived expectations; the t04/t11 shapes
  (uncaught error printed by Lua code) are documented as a Phase 10 CLI
  msghandler/traceback boundary (lua.c:135-165). Tests: runtime unit suite
  (15 tests) + VM suite (18: raw bytecode 7 + compiled source 11) +
  TestForGenericTbcSlot (4 subtests) + malformed-opcode fixture migration
  (48 Tbc RUN nodes, 0 FAIL); gates green: go test ./... (2055 RUN nodes,
  0 FAIL), -race clean, build/vet/gofmt/CGO_ENABLED=0 CLI; coverage
  internal/vm 90.3% (dead setReg helper removed), internal/runtime 93.7%,
  global 92.0% raw / 95.2% cross-package (all §7 targets met).
  KI-025 resolved (commit a96d8c9).

- Phase 5: `<close>` code generation (`internal/compiler`, CMP-008) —
  `localStat` now implements the official to-close bookkeeping
  (lparser.c:1728-1767): `<close>` variables record `RdkToClose` and
  their absolute variable index is tracked; a duplicate `<close>` in one
  declaration list fails loudly with the official message ("multiple
  to-be-closed variables in local list", lparser.c:1741-1743 — the parser
  reports it first in the full pipeline, the compiler keeps the defensive
  backstop, same pattern as the MAXVARS check). After the scope adjustment
  `checktoclose` (lparser.c:1719-1725) runs unconditionally: it marks the
  block (marktobeclosed — block exit may need CLOSE, function returns get
  k=1) and emits `OP_TBC` at `regLevel(toclose)`, the to-be-closed
  variable's own register. Supporting machinery verified against the
  official sources: block-exit CLOSE via leaveBlock's upval path, tail-call
  suppression inside `<close>` scopes (retstat's !insidetbc guard,
  lparser.c:1826), luaK_finish setting k=1 on EVERY return of a needclose
  function with RETURN0/1 promotion (lcode.c:1847-1885), and the
  generic-for tbc slot R[base+3] (forlist marktobeclosed, lparser.c:1615,
  present since CMP-005). Official-behavior probes (fixed 5.4.9): a
  forward goto skipping a `<close>` declaration is legal when the label is
  the block's last no-op (createlabel's nactvar reset, lparser.c:613-616;
  the jump path's close is a runtime no-op — no tbc entry was created);
  for-control variables take NO attribute ("'=' or 'in' expected near '<'"
  / "'in' expected near '<'" — golua54's parser verified byte-identical);
  the generic-for iterator expression's 4th value is the tbc value
  (closeable -> closed at scope end; non-closeable -> "variable '(for
  state)' got a non-closable value" at loop entry — execution is VM-008).
  Tests: 16 unit golden nodes (10 main-chunk shapes, 3 function-proto
  shapes, 2 goto-x-close interactions, 1 duplicate backstop) with a new
  protoInstructionLines helper isolating the main-proto section from the
  full dump — each expectation derived by hand from the official sources
  first, then cross-checked against `luac -l -l`; compiler_test.go's
  boundary list is now empty (no compiler-side Phase 5 boundary remains;
  `<close>` execution is VM-008). Differential corpus: 18 entries pass on
  the first run (close1-8 single-line byte-exact, mlclose1-8 multi-line
  shape-level, fn-close1/2 function byte-exact). KNOWN_ISSUES: KI-025's
  codegen part resolved (runtime execution stays the VM-008 boundary);
  its invalid `for <close> v in ...` example corrected to the verified
  4th-value mechanism. Coverage: internal/compiler 91.9% (1402/1525),
  global raw 91.9% (5285/5750), production-only 93.9% (5285/5626).
  Full suite (1958 RUN nodes, 0 FAIL), vet, gofmt, race, and the
  CGO_ENABLED=0 CLI build all green (commit 2d3b2c9).
- Phase 5: Metamethod execution, tmExec complete (`internal/vm` +
  `internal/runtime`, VM-007) — function metamethods now truly execute
  on every dead end: the callbinTM arithmetic family (callTMres/callTM
  under savestate, lvm.c:1064-1080; op_arithf_aux's non-numeric
  fall-through into the paired MMBIN, lvm.c:932-937), __len (objlen,
  same object twice), __eq (equalobj identity -> t1 -> t2 with !isfalse,
  lvm.c:609-624), the ordering family (callOrderTM including the LE->LT
  fallback '!(p2<p1)', ltm.c:211), __concat (result replaces the first
  operand slot with the loop's fall-through bookkeeping, lvm.c:651-692),
  __index/__newindex (finishget/finishset function branches plus the
  pre-existing chain-following over non-function metamethods and the
  MAXTAGLOOP=2000 cap, lvm.c:289-375), and __call chains through
  OP_CALL/OP_TAILCALL and the generic-for iterator slot via the new
  shared runtime.ResolveCallChain (maxCallChain=2000, ldo.c:438-450/
  596-601/672). Dead-end call errors mirror funcnamefromcode through
  the callerr.go namer (metamethod event names, called-operand names,
  varinfo fallback; ldebug.c:620-658). Tests: 20 boundary pins migrated
  from error-only to result pins (two migration defects caught by the
  tests and fixed per the official sources: the MMBIN result slot comes
  from the PAIRED instruction's A field, lvm.c:1518-1526, and
  docondjump result pins need the k=1 normal polarity, lvm.c:1107),
  4 mechanism tests (OP_CALL/OP_TAILCALL/TFORCALL __call chains; the
  single-value iterator expression's nil control variable pinned by
  official probe p35), and a 17-case direct test of the namer's
  metamethod arms. Corpus extended to 38 programs (p31-p38: arithmetic
  family, __len/__eq/ordering, __concat, __index/__newindex + chain
  cycles, __call chains, dead-end naming, uncaught decoration) with a
  documented harness setmetatable fixture mirroring luaB_setmetatable
  (lbaselib.c:137-146). E2E 38/38 and differential 38/38 (live against
  official 5.4.9) all PASS. KNOWN_ISSUES: KI-019 re-verified and
  migrated to runtime.maxCallChain, KI-020 supplemented (string-
  metatable __index chains; Phase 8 boundary), KI-023 resolved.
  Coverage: internal/vm 90.1% (1235/1370), runtime 90.2% (268/297),
  global raw 91.9% (5279/5742), production-only 94.0% (5279/5618).
  Full suite (1922 RUN nodes, 0 FAIL), vet, gofmt, race, and the
  CGO_ENABLED=0 CLI build all green (commit 6a4d511).
- Phase 5: goto/label code generation (`internal/compiler`, CMP-007) —
  `labelStat`/`gotoStat` implement the official gotostat/labelstat
  (lparser.c:1417-1437/1459-1467) on the existing label machinery
  (labels.go): forward jumps record pending goto entries over a fresh JMP,
  resolved by createlabel; backward jumps patch immediately and emit CLOSE
  at the label's register level first when leaving a variable's scope.
  `ast.LabelStmt` gains a `Last` field carrying the parser's parse-time
  blockFollow (official block_follow(ls, 0) at createlabel) so the
  semantic analysis and the compiler record the identical label nactvar
  (the "locals are already out of scope" assumption for block-final
  labels — what lets a forward goto jump over a local declaration). The
  compiler's duplicate-label checkrepeated backstop mirrors
  lparser.c:1450-1457 (the semantic analysis normally reports first,
  ADR-0011). The goto/label boundary in compiler_test.go moves from
  boundaries[] to implemented[] (<close> remains a Phase 5 boundary).
  Tests: 5 unit goldens (forward adjacent, backward loop, backward CLOSE,
  last label over a local, multi-goto — each derived by hand from the
  official sources, then verified against official `luac -l -l` listings)
  + 4 mechanism backstops (duplicate-label, forward resolution, backward
  patch, backward CLOSE; inert LOADNIL fillers keep the label and the
  jump at distinct pcs so the patch is observable — a JMP emitted at the
  label's own pc would write sJ = -1, the noJump sentinel itself, the
  same collision the official fixjump arithmetic produces). Differential:
  8 single-line byte-exact forms (goto1-8: forward/backward, last label,
  labels at while/for/repeat body ends, label before `until`) + 12
  multi-line shape entries (the g01-g17 probe programs, 5 carrying
  function protos — identity headers <name:l1,l2> normalized). E2E corpus
  extended to 30 programs (p19-p30: backward/forward/multi loops,
  last-label scope, CLOSE on scope exit, function-body labels, loop
  interactions; official stdout goldens). parser_diff gains
  sem_goto_nested.lua (official ":5: no visible label 'inner' for <goto>
  at line 4" — the semantic layer already agrees; Msg/Near/Line pinned).
  KI-008's third boundary verified and registered: consecutive labels /
  `;` between the last label and the block terminator make the official
  greedy skip give the label last=1 (official accepts a goto jumping over
  a local there; golua54's parse-time blockFollow sees `::`/`;` and
  reports the jump-into-scope error); corpus programs avoid that shape.
  Coverage: internal/compiler 92.0% (1396/1517), parser 96.7% (552/571),
  ast 100.0%; global raw 92.8% (5227/5634), production-only 94.5%
  (5227/5529). Full suite (1886 RUN nodes, 0 FAIL), vet, gofmt, race, and
  the CGO_ENABLED=0 CLI build all green (commit 89c0f72).
- Phase 4: Bytecode core (`internal/bytecode`, CMP-001) — the Lua 5.4.9
  opcode set (83 opcodes, official enum order, verified against
  lopnames.h and a programmatic extraction of the luaP_opmodes table —
  this caught a LOADKX format misreading: LOADKX is iABx with Bx=0, its
  large index living in the Ax of the following OP_EXTRAARG word),
  32-bit instruction-word encoding (five formats iABC/iABx/iAsBx/iAx/isJ,
  biased signed fields with the official floor(MAXARG>>1) offsets
  sBx=65535 / sJ=16777215 / sC=127, field masking mirroring release
  builds), and the Prototype structure with `LineAt` (the official
  luaG_getfuncline/getbaseline line-info walk, binary-search anchors
  cross-checked against the official estimate-and-walk over a 500-instruction
  proto). `bytecode.Proto` implements `runtime.ProtoInfo`, wiring the real
  frame data source for error decoration. Coverage 100.0% (commit 1a96c2f).
- Phase 4: Disassembler + opcode listing (`internal/bytecode/disasm.go`,
  CMP-002) — `luac -l -l`-format listing (mnemonics, operand fields,
  semantic comments, line info, constants/locals/upvalues debug sections)
  built case-by-case from the official PrintCode/PrintHeader/PrintDebug/
  PrintString/PrintConstant. TestDisasmD1Parity compares against official
  `luac -l -l` output byte-for-byte after normalizing the documented %p
  deviations (host addresses → deterministic proto identity);
  TestDisasmFormatParity validates the format contract over a 6-script
  corpus (12 arithmetic metamethod event names exercised). New
  `docs/specifications/opcodes.md`: the full 83-opcode listing (definition,
  encoding, execution semantics, bounds, the five roles of the k bit,
  RK/RKC, EXTRAARG invariants, compatibility record) per ADR-0001, built
  from the fixed official sources — nothing ported. Coverage 100.0%.
- Phase 4: Compiler core (`internal/compiler`, CMP-003) — the codegen
  infrastructure the official compiler is built from, re-derived from the
  fixed official sources (lparser.c/lcode.c/ldebug.h/lopcodes.h):
  FuncState with the official register allocation (local slots below
  nactvar, expression temporaries above via reserveregs, the maxstacksize
  budget and the MAXREGS=255 check), constant-pool addk with the official
  shared scanner-table semantics (stale cross-function indices rejected by
  a tag+value revalidation; integral-float keys separated from integer keys
  via the official 2^-52 alternative-key trick; nil sentinel key; NaN
  fails loudly with "table index is NaN"), jump backpatching (patch lists
  threaded through the JMP sJ field, getjump/fixjump/concat/patchlistaux/
  patchtestreg — the Lua 5.1-era "jmpgap" of the task row is 5.4's
  patchlistaux + lasttarget machinery), line info (relative deltas,
  ABSLINEINFO anchors at LIMLINEDIFF/MAXIWTHABS=128, removeLastLineInfo
  rollback), the luaK_finish post-pass (RETURN0/1→RETURN promotion, vararg
  C field, needclose k bit, JMP-chain resolution with the 100-hop cap),
  and the Proto tree (main chunk: VARARGPREP + _ENV upvalue + final
  return; nested-body scaffolding). Expression/statement codegen are
  CMP-004/CMP-005 and fail loudly until then; goto/label is Phase 5.
  Error model: sticky first error mirroring the official single longjmp
  per chunk, sentinel results after an error. Verification: 24 unit tests
  (register-allocation trace, constant dedup incl. the probe-verified
  cross-function staleness scenario, patch-list correctness observed
  through the disassembler, line-info anchors cross-checked against
  Proto.LineAt, finish-pass promotions, LOADNIL merge, error discipline);
  TestCompilerMainChunkMatchesOfficial compares empty/comment/blank chunks
  against official `luac -l -l` byte-for-byte after address normalization.
  Coverage 92.4%.
- Phase 4: Expression codegen (`internal/compiler`, CMP-004) — the
  expression half of the official compiler, re-derived from the fixed
  official sources (lparser.c expression rules + lcode.c) — nothing
  ported. Dispatch mirrors the official decision structure node-for-node:
  literals/varargs/names, parenthesized expressions, unary operators
  (-/not/~/# → UNM/BNOT/NOT/LEN with constant folding), binary operators
  (the official immediate/K/no-K operand selection: ADDI/ADDK/ADD with
  commutative flip, the SHLI/SHRI immediate-side asymmetry, MMBINI/MMBINK/
  MMBIN metamethod events), order/equality comparisons (isSCnumber
  immediate path, EQK bool/nil singletons, k-bit polarity), short-circuit
  and/or (goiftrue/goiffalse + TESTSET/TEST patch lists + LFALSESKIP/
  LOADTRUE materialization), concatenation (CONCAT with list merging),
  name resolution (singlevar/singlevaraux/searchvar → locals; globals via
  _ENV GETTABUP), suffix chains (field selection → GETFIELD, indexing →
  GETI/GETTABLE/GETTABUP, calls → CALL with 0/1/multret result counts,
  method calls → SELF), table constructors (NEWTABLE + settablesize
  backpatch, SETLIST with the LFIELDS_PER_FLUSH=50 flush boundary and
  EXTRAARG count splitting), and the constant surface (tonumeral/validop/
  rawarith with the official NaN and -0.0 rejection rules; exp2const/
  const2val/const2exp unit-tested for the CMP-005 consumers). Boundaries
  fail loudly (CLAUDE.md §6/§10): function bodies and upvalue capture →
  CMP-006. Golden discipline: every expected instruction sequence derived
  by hand from the official sources and the official `luac -l -l` probes
  (120-instruction expression corpus + 350-field constructor) FIRST, then
  verified against actual output; all five mismatches encountered were
  adjudicated against the official sources as golden-derivation errors
  (PrintConstant's integral-float ".0" rule luac.c:311-313, MMBINI sB
  encoding, OP_VARARG's two-field format, the JMP p_t target under the
  LOADK pc shift, the SETLIST nelems semantics — the count already
  stored (cc.na), not na+tostore) — the implementation was never bent to
  fit a test. Verification: 127 test nodes pass; coverage 92.0% (≥90%
  target); full suite, vet, gofmt, race, CGO_ENABLED=0 CLI build all
  green.
- Phase 4: Statement codegen (`internal/compiler`, CMP-005) — the
  statement half of the official compiler, re-derived from the fixed
  official sources (lparser.c statement grammar + lcode.c) — nothing
  ported. Assignments mirror the official restassign recursion (targets
  compiled left-to-right into the LHS_assign chain, stores completing
  right-to-left through the default tail; the nexps==nvars fast path;
  check_conflict's safe-copy for conflicting index/table registers;
  check_readonly; adjust_assign's multret/nil completion), local
  declarations with the <const> compile-time-constant fold (RdkCtc —
  no register, no instructions, no debug info), if/elseif/else with the
  escapelist backpatching and the special "if x then break" jump
  threading (goiffalse + break goto bound to the jump-when-true chain),
  while/repeat loops with the block-level break label machinery
  (leaveblock → createlabel("break")), numeric for (FORPREP/FORLOOP
  over the hidden "(for state)" registers, the official Bx offset rule
  including its upper-bound-only "control structure too long"), generic
  for (TFORPREP/TFORCALL/TFORLOOP + marktobeclosed's CLOSE and
  needclose k=1 chain, tail-call promotion suppressed inside), return
  with the official tail-call promotion (SET_OPCODE preserving
  A/B/C/k, LUA_MULTRET "all out", luaK_finish's vararg C fix-up) and
  the zero-result call fix-up of expression statements. labels.go
  carries the full official Labeldesc/Labellist machinery (solvegoto/
  createlabel/movegotosout/undefgoto) that break resolution consumes;
  goto/label statements themselves, <close> locals and function bodies
  fail loudly at their phase boundaries (CLAUDE.md §6/§10). Line
  attribution is a documented refinement (official last-consumed-token
  line vs AST node line — single-line listings byte-exact, multi-line
  compared as instruction shapes). Golden discipline: every expected
  instruction sequence derived by hand from the official sources
  (luaK_storevar/luaK_ret/condjump/fixforjump/luaK_finish/retstat/
  restassign/check_conflict/forlist/forbody/test_then_block read
  verbatim) and the official `luac -l -l` probes (46-statement corpus)
  FIRST, then verified against actual output; the differential caught
  two implementation defects (the elseif branches' hasMore must consult
  the OUTERMOST node's Else — the parser's elseIfChain nodes never
  carry it; the special break path fires on Stats[0] being a break,
  not on single-statement blocks) — both adjudicated against the
  official sources and fixed there, the implementation was never bent
  to fit a test. KI-018 registered: `then ; break` takes the special
  path in golua54 (the parser drops empty statements, so the ';' is
  AST-invisible) where the official takes the regular one —
  semantically identical, instruction shapes differ. Verification: 48
  statement test nodes pass; differential 43/43 (37 single-line forms
  byte-exact + 6 multi-line shape-exact vs the reference luac);
  coverage 90.8% (≥90% target); full suite, vet, gofmt, race,
  CGO_ENABLED=0 CLI build all green.
- Phase 4: Function/closure codegen + upvalue resolution
  (`internal/compiler`, CMP-006) — the function half of the official
  compiler, re-derived from the fixed official sources (lparser.c
  body/parlist/codeclosure/funcstat/localfunc/singlevaraux/newupvalue +
  lcode.c) — nothing ported. `compileBody` mirrors the official body()
  statement-for-statement: addprototype → linedefined → open_func (now
  stamping the proto source) → the implicit `self` local for methods
  (before parlist, so it counts toward numparams) → parlist (registers +
  debug info, `numparams = nactvar`, VARARGPREP A=numparams for `...`,
  reserved parameter registers) → statlist → lastlinedefined → codeclosure
  (CLOSURE A=0 Bx=proto index emitted in the PARENT function, fixed at the
  last register — the statement-boundary freereg == nvarstack invariant
  lands a local function's closure directly in its own register) →
  close_func. `funcStat` follows the official order funcname → body →
  check_readonly → storevar → fixline ("definition happens in the first
  line"); `localFunc` scopes the local before the body (recursion resolves
  through it) and fixes the locvar startpc after the body. `newUpvalue`
  implements both official capture branches: a parent's local (instack=1,
  idx=ridx, kind from the owner's Vardesc) and an existing upvalue
  (instack=0 — the upvalue-of-upvalue chain). The two token-stream line
  numbers official body() derives (its `line` argument and the `end`
  token's line) are now carried by `ast.FuncExpr.DefLine/End` and wired
  by the parser. Upvalue allocation moved to the explicit capturing
  FuncState (official allocupvalue(fs)/checklimit(fs)/errorlimit read the
  fs argument — while a nested body is open, singlevaraux creates
  upvalues at intermediate levels, not at c.fs). Golden discipline: 14
  full recursive disassembly listings derived by hand from the official
  sources FIRST (per-case citations: body/parlist/codeclosure/funcstat/
  localfunc/singlevaraux/newupvalue/luaK_finish/funcargs/luaK_ret) and
  the official `luac -l -l` probes (26-script corpus), then verified
  against actual output — closures, methods, recursion, vararg returns
  and tail calls, capture chains, const-local inlining without capture,
  needclose k-bits and the vararg finish fixes. Differential:
  multi-proto address normalization (header addr → `<name:l1,l2>`
  identity) + 23 single-line function forms byte-exact + 3 multi-line
  function shapes vs the reference luac. Verification: compiler package
  234 test nodes pass; coverage 91.6% (≥90% target); full suite, vet,
  gofmt, race, CGO_ENABLED=0 CLI build all green. Execution differentials
  (nested-function/vararg programs) follow the VM wiring (VM-001..006).
- Phase 4: Register VM skeleton (`internal/vm`, VM-001) — frame preparation,
  dispatch loop, OP_RETURN frame restoration, boundary checks, re-derived
  from the fixed official sources (ldo.c luaD_precall/ccall/prepCallInfo,
  lvm.c luaV_execute skeleton, ltm.c adjustvarargs/getvarargs) — nothing
  ported. `vm.PrecallLua` mirrors the official luaD_precall LUA_VLCL branch
  (ldo.c:623-636) line by line: narg count → CheckStack(fsize) (checkstackp
  ldo.h:41 — golua54 checks from top like precallC, a conservative superset
  documented as a budget approximation) → prepCallInfo frame (Func /
  Top=func+1+fsize / Nresults / Status 0 = isLua) → PushFrame → SavedPc=0 →
  nil-pad the missing fixed params; the vararg stack layout is verified and
  documented in frame.go (precall leaves extra args above the fixed params,
  NextraArgs=0; VARARGPREP → luaT_adjustvarargs ltm.c:238-255 shifts ci.Func/
  ci.Top into a "virtual func"; OP_VARARG reads [func-nextra, func) via
  luaT_getvarargs ltm.c:258-271 — execution arrives with VM-003).
  `vm.Execute` mirrors the luaV_execute skeleton (lvm.c:1159-1183): the
  register file is the contiguous stack window [base, ci.Top) per ADR-0001
  (base = ci.Func+1, frames isolated), Go switch dispatch, SavedPc advanced
  on every fetch (observationally equivalent for decoration — the official
  saves selectively at error-prone points and decorates via
  getcurrentline = pcRel(savedpc), ldebug.c:101 + ldebug.h:14). OP_RETURN
  restores the frame (lvm.c:1724-1744): ra/n from the B field (B=0 →
  top-ra), k=1 open-upvalue close as an explicit Phase 5 boundary, C≠0
  vararg func-slot restore, raw top-set without nil-fill via the new
  `runtime.SetTopUnfilled` (the results live above top — the nil-filling
  SetTop would erase them; lvm.c:1741), then Poscall. Boundary policy: pc
  range + register-window + negative-result-count violations return
  `*vm.ErrIllegalInstruction` (a Go-level error, never OOB, never a panic —
  the official release build only has lua_assert); every non-RETURN opcode
  reports `runtime.ErrUnimplemented` by name. Three runtime support APIs
  justified by official cross-file visibility (exporting CheckStack /
  Poscall, ldo.h:41 + ldo.h:78; new SetTopUnfilled, lvm.c:1741) +
  TestSetTopUnfilledRaw. Dependency-graph adjustment recorded in
  overview.md §2: internal/vm → internal/bytecode (execution needs the full
  *bytecode.Proto; bytecode depends on token only — no cycle). Golden
  discipline: every expectation derived by hand from the official sources
  FIRST (luaD_precall full text / prepCallInfo / luaV_execute skeleton /
  OP_RETURN / adjustvarargs / getcurrentline+pcRel) and verified against
  actual output; two test-fixture defects (NewABC C/k argument order,
  unwind-assertion baseline) were caught by the tests and fixed per official
  semantics — the implementation was never bent to fit a test. Verification:
  30 internal/vm test nodes (frame layout 5, RETURN 8, boundaries 5, message
  format 1, entry invariants 3, native observation 1); coverage internal/vm
  96.4%, internal/runtime 98.6%, global 95.6% (targets ≥90% / ≥85% met);
  full suite, vet, gofmt, race, CGO_ENABLED=0 CLI build all green
  (commit c66736e).
- Phase 4: Arithmetic/comparison/jump/table opcode execution
  (`internal/vm`, VM-002) — the opcode-execution layer of the official
  VM, re-derived from the fixed official sources (lvm.c per-case bodies,
  ltm.c metamethod dispatch, ldebug.c varinfo, ldo.c poscall/precall) —
  nothing ported. `exec.go` carries the dispatch (load/table/arith/
  compare/concat/return families; every unimplemented opcode still
  reports `runtime.ErrUnimplemented` by name), the boundary helpers, the
  25 metamethod event constants and `maxTagLoop = 2000` (the official
  MAXTAGLOOP, lvm.c:49). Arithmetic (`exec_arith.go`) mirrors the lvm.c
  arithmetic cases on the value primitives already differential-verified
  in Phase 3: a fast-path success skips the paired MMBIN word
  (x.next = pc+2, lvm.c:1518-1546) while a failure falls through to the
  MMBIN lookup; MOD/IDIV raise the zero-divisor error directly (the
  official savestate, lvm.c:1481/1490); bitwise ops without an integer
  representation fall into MMBIN and re-derive the luaG_tointerror text
  (ltm.c:152-158). Comparison (`exec_compare.go`) implements the k-bit
  polarity via the official doCondJump/doNextJump (lvm.c:1096-1107) and
  both order paths (lvm.c:1021-1056: int∧int→opint, number∧number→opnum,
  else→TM). Tables (`exec_table.go`) mirror luaV_finishget/finishset
  (lvm.c:289-375) with the chain walk and the official error texts,
  NEWTABLE consumes (but ignores — the Go table grows on demand) the size
  hints while still validating EXTRAARG, and `#` goes through the
  luaV_objlen path (lvm.c:698-724). Concatenation (`exec_concat.go`)
  mirrors luaV_concat (lvm.c:651-692: single-part shortcut, in-place
  numeric tostring conversion, right-to-left part collection); the
  official "string length overflow" guard is unreachable in Go (KI-021).
  Metamethods (`tmmeta.go`): getTMByObj is tables-only — the string
  default metatable is a Phase 8 stdlib boundary (KI-020; the official
  lstrlib.c:257-299 coercions like `"1"+1 == 2` and the
  "attempt to <op> a '<t1>' with a '<t2>'" family are probe-documented)
  — non-function metamethods raise the call error with the event name of
  the instruction that reached them, and a cyclic `__call` chain is
  capped at MAXTAGLOOP where the official `goto retry` (ldo.c:615-641)
  runs unbounded until it hangs (probe: timeout SIGTERM, exit 143,
  KI-019). Error naming (`objname.go`) re-derives the official varinfo
  machinery (ldebug.c:735-745: getupvalname → instack → getobjname, with
  findsetreg/filterpc, basicgetobjname, kname, rname, isEnv); the Go side
  locates registers by value instead of the official slot address — a
  documented divergence (KI-022: shadowing on shared values, NaN never
  matches). The differential caught a real gap: OP_RETURN0/OP_RETURN1
  (re-added in 5.4, lopcodes.h:289-291 — the initial "removed in 5.3"
  assumption was wrong): the compiler emits B = nret+1 for single-value
  returns (luaK_ret, lcode.c:208-216) and luaK_finish promotes
  RETURN0/1 only for vararg/needclose frames (lcode.c:1847-1866), so the
  compiled invariants are C=0/k=0/non-vararg; the official inlined fast
  paths (lvm.c:1746-1791) are branch-for-branch equivalent to
  moveResults/Poscall, and both opcodes now route through execReturn.
  Golden discipline: every expectation derived by hand from the official
  sources FIRST (per-case lvm.c/ltm.c/ldo.c/lcode.c/ldebug.c citations)
  and probe-verified; two implementation defects were caught by tests and
  adjudicated against the official sources (NOT used the wrong negation —
  lvm.c:1574-1582 uses `if (l_isfalse(rb))` — and tmExec reported the
  metamethod lookup event instead of the reached one), four
  test-fixture defects were fixed per the suite convention, and one
  first probe was wrong (`t.__add = t` sets a plain field, not a
  metamethod — corrected to setmetatable semantics) — the implementation
  was never bent to fit a test. Verification: internal/vm 395 test nodes
  pass (189 new subtests across six files + the RETURN0/RETURN1 blocks +
  the VM-001 suite); coverage internal/vm 91.0%, global 94.7% (≥90% /
  ≥85% targets met — the new implementation enlarged the denominator,
  still above the target line); differential TestVMExecDifferential runs
  the 150 value_diff expressions through compile + PrecallLua + Execute
  and compares against official `print(expr)` output line by line (48
  tonumber + 15 '!' lines skipped with documented boundaries); full
  suite, vet, gofmt, race, CGO_ENABLED=0 CLI build all green
  (commit 5e94d9d).
- Phase 4: Call opcode execution + runtime wiring (`internal/vm`, VM-003) —
  the call/loop/closure/upvalue/vararg/list-store execution layer:
  OP_CALL/OP_TAILCALL (precall → recursive Execute for Lua callees or
  inline precallC for natives; B=0 counts arguments from top, C=0 takes
  all results via the moveresults four-way adjustment, ldo.c:459-504;
  TAILCALL rewrites the caller frame in place — arguments moved down,
  missing fixed params nil-padded, no frame growth (ldo.c:577-594) —
  with the vararg delta nextraargs+C restoring the func slot and k=1
  closing open upvalues first, lvm.c:1710-1715); FORPREP/FORLOOP with
  the integer and float branches (forlimit/floatforloop, lvm.c:178-281,
  "'for' step is zero" and the bad-'for'-operand error family) and the
  generic for TFORPREP/TFORCALL/TFORLOOP (the lvm.c:1818-1852 layout:
  three slots memcpy'd into the call area, top = ra+7, luaD_call(ra+4,
  C = nvars); TFORLOOP checks the first result R[A+4] and saves it into
  the control variable R[A+2]); CLOSURE/GETUPVAL/SETUPVAL/CLOSE
  (pushclosure with the instack/inherit upvalue branches, lvm.c:801-816;
  self-referencing closures anchored after upvalue resolution);
  VARARG/VARARGPREP (luaT_getvarargs' copy + nil-completion loops and
  luaT_adjustvarargs' frame shift with updatebase, ltm.c:238-271,
  verbatim); SETLIST (B=0 counts from top, k=1 concatenates the
  following OP_EXTRAARG word and consumes it, lvm.c:1853-1876).
  The runtime.Precall Lua branch now routes through the registered VM
  seam (wire.go: write-once init registration, the driver-registry
  pattern) — the ErrUnimplemented boundary is gone for wired builds and
  stays explicit for an embedder that links runtime without vm. nCcalls
  counts only C entry points (VM-internal OP_CALL/OP_TAILCALL never
  touch it; TFORCALL and the host API do), and Lua errors leak the
  count to the protection boundary, which restores it (faithful to
  longjmp). table.SetList lands the OP_SETLIST table side (exact-size
  growth + rehash equivalent, KI-024). RETURN/TAILCALL k=1
  open-upvalue closing is implemented (tbc closing stays Phase 5,
  KI-025). KI-015 rechecked: two million tail calls run in ONE frame in
  0.06s; non-tail recursion is bounded by the stack budget (~10K
  levels, "stack overflow", the boundary restores frame chain/top/
  nCcalls). Tests: five new internal/vm test files, 76 RUN nodes (call
  14 / for 26 / closure 12 / vararg 9 / setlist 15), plus runtime
  upvalue tests, the rewritten call-contract regression tests, and
  table SetList tests — internal/vm 471 nodes pass. New differential
  TestVMCallDifferential: eight complete programs (factorial/fib
  recursion, a 100k-iteration tail-call accumulator, 100k mutual tail
  recursion, a closure counter, vararg forwarding, numeric for, generic
  for with a closure iterator) compiled and run END TO END as main
  chunks — the first — against the official interpreter's print goldens
  (3628800 / 6765 / 5000050000 / true / 4 / 123 / 5050 / 1275), all
  PASS; the execution differential deferred by CMP-005/CMP-006 is done
  here. Golden discipline: one implementation defect was caught by a
  test and fixed per the official sources — exec_vararg.go clamped the
  wanted count, making luaT_getvarargs' nil-completion loop dead code
  (`local a, b = ...` with one extra argument left b holding the
  register's old content instead of nil; ltm.c:265-268, pinned by the
  [100, nil] case) — and two opcodes.md transcription errors were
  corrected against the official sources (TFORCALL C = the
  visible-control-variable count, lparser.c:1561, not "results + 1";
  TFORLOOP per lvm.c:1847-1849 — the lopcodes.h:299 comment is stale).
  Coverage internal/vm 90.7%, runtime 98.4%, table 99.6% (≥90% targets
  met); full suite, vet, gofmt, race, CGO_ENABLED=0 CLI build all green
  (commit cdc9208). Deviations KI-023..025.
- Phase 4: Error unwinding and decoration (`internal/vm`,
  `internal/runtime`, VM-004) — error decoration over REAL frames. The
  decoration chain was verified complete against the official sources and
  the p50/p52 probe batches (2026-12-14): SavedPc is stamped per
  instruction (vm.go), Proto.LineInfo/SourceName come from the compiler,
  and raiseRunError's isLua rule mirrors luaG_runerror (ldebug.c:848-860).
  The single implementation gap was found and closed: runtime.callError
  lacked the funcnamefromcall/varinfo operand description (its own comment
  carried the "arrives with Phase 4" note; probes p52b-e/q prove the
  official appends it). New third wiring seam: runtime.callExtraNamer +
  SetCallExtraNamer (the same write-once registry pattern as
  luaFramePrep/luaExecute), consulted by callError; internal/vm/callerr.go
  registers the namer — C frames stay bare (funcnamefromcall returns NULL
  for non-Lua frames, ldebug.c:676-677; probes p39/p52k), OP_CALL/
  OP_TAILCALL name the function operand via getObjName (the official
  getobjname, ldebug.c:575-611 — probe-verified "(local 'f')", "(upvalue
  'f')", "(field 'nofunc')", "(global 'nosuchglobal')" forms), OP_TFORCALL
  hard-codes "(for iterator 'for iterator')" (ldebug.c:628-630), and an
  unresolved operand falls back to varinfo (ldebug.c:776) through the
  VM-002 objname machinery. The namer resolves non-panicking (frameClosure
  panics on contract violations; the namer runs on error paths).
  CIST_HOOKED/CIST_FIN namer branches arrive with Phase 5/7/8; the
  funcnamefromcode metamethod opcodes belong to the Phase 5 tmExec path
  (the VM's own tmmeta callError already carries the "(metamethod 'Y')"
  suffix since VM-002). Tests: internal/vm/exec_error_test.go — a
  compiled-source harness (parser -> lexer -> compiler.CompileMain ->
  PrecallLua + Execute inside L.Pcall; the synthetic runtime fixtures stay
  as unit fixtures per the task line) with 24 RUN nodes: 12 decoration-line
  goldens with real line numbers (arithmetic/index/SET-index/call
  local/upvalue/field/global/for-iterator/for-limit/for-step/compare/
  concat), callee-frame and tail-frame-reuse decoration (p52m shape),
  stack-overflow decoration over a controlled self-recursive proto
  ("deco.lua:7: stack overflow"), protected-call boundary restoration
  (frames/top/nCcalls), error object identity through the boundary,
  boundary CloseUpvalues (a stored closure keeps its captured value),
  errfunc over real frames (handler receives the DECORATED object and its
  result replaces it; a failing handler bottoms out at "error in error
  handling" via the nCcalls window), and Where over a real frame.
  Differential: tests/differential/vm_error_diff_test.go — 19 programs
  (error levels/objects/nested frames/level 2, call
  local/upvalue/field/global/for-iterator, index/SET on nil, for limit/
  step, compare/concat, xpcall handler replace/passthrough/fail, nested
  pcall, tail-frame reuse, uncaught arithmetic, uncaught stack overflow)
  compared against official 5.4.9 stdout / first-stderr-line + exit code,
  all PASS (harness natives print/error/pcall/xpcall mirror the official
  builtins — lb_error level semantics, finishpcall layout, errfunc via
  SetErrfunc — test scaffolding for the Phase 8 stdlib). One harness
  defect was caught by the differential and fixed per the official
  sources: the first xpcall native called f in place, so f's frame
  registers clobbered the handler slot (f's R[0] held the error function)
  and the errfunc channel re-entered error() until the nCcalls window
  forced "error in error handling" — the official luaB_xpcall
  (lbaselib.c:487-501) rearranges the stack to <f, err, true, f-copy> and
  runs the protected call on the COPY, keeping the handler below the call
  region where no callee frame can reach it (finishpcall's extra=2 then
  returns [true, results...]). Corpus constraints: no string arithmetic
  (KI-020 string-metatable path is a Phase 8 boundary); print refuses
  reference kinds (address-based rendering is not comparable). Coverage
  internal/vm 90.9%, runtime 97.6%, global 94.4% (targets met); full
  suite, vet, gofmt, race, CGO_ENABLED=0 CLI build all green (commit
  2b4e0e8). Deviation KI-026 (stack-overflow depth: official ~500K
  levels vs golua54 ~333K — the compiled frame size is 3 slots vs the
  official 2; message and exit class identical).
- Phase 4: End-to-end Lua program corpus (`tests/harness`,
  `tests/integration`, `tests/differential`, VM-005) — real Lua programs
  compiled and executed through the REAL compiler + VM and compared
  against official 5.4.9. New shared `tests/harness` package: a `Run`
  helper (parser -> lexer -> compiler.CompileMain -> _ENV upvalue
  assertion -> PrecallLua + Execute inside L.Pcall) and a test `_ENV`
  registering the natives the corpus needs (print/type/error/pcall/xpcall),
  each mirroring the official builtin (print's tostring rendering + loud
  refusal of reference kinds; type -> value.TypeName; error's level
  semantics + luaL_where decoration, lbaselib.c:114-124; pcall/xpcall's
  finishpcall layout + the xpcall copy-call arrangement that keeps the
  handler below the call region, lbaselib.c:462-501). corpus.go holds 18
  programs + their official goldens as the single source of truth,
  generated from a probe batch (/tmp/vm005) run with the interpreter's own
  binary invoked on the BARE file name so the chunk name matches the
  golua54 side. The corpus covers all eight task areas + type (int
  wraparound / float mix / right-assoc ^ / bitwise / inf / NaN sign,
  truthiness / while / repeat / numeric for / generic for with a
  hand-built closure iterator, table constructors / # / nested / nil
  deletion / SETLIST multi-flush, string concat / # / compare / escapes /
  long strings, closure upvalue sharing, vararg packing / forwarding /
  multi-return, deep + mutual tail calls, pcall / xpcall / uncaught /
  partial-output errors), aggregating the per-instruction VM-001..004 unit
  tests into execution-level goldens across every major opcode family.
  Tests: tests/integration/e2e_test.go (18 subtests, self-contained fixed
  official goldens — no reference implementation needed) and
  tests/differential/vm_prog_diff_test.go (18 subtests, live comparison:
  exit 0 -> byte-exact stdout, uncaught -> first stderr line + exit class)
  — golua54 output is byte-identical to official 5.4.9 (float %.14g
  rendering, NaN sign, error decoration, exit code).
  tests/differential/vm_error_diff_test.go was refactored to reuse the
  shared harness natives (single source of truth, preventing drift between
  the two copies; its 19 error programs still all PASS). Coverage:
  internal/vm 90.9%, compiler 91.6%, bytecode 100%, value 96.4%, table
  99.6%, lexer 98.6%, parser 96.7% (all targets met); production-only
  global 94.4% (raw 92.7% — tests/harness is a test-support package with
  no own test files, so the per-package profile shows 0%; measured from
  the consuming corpora with -coverpkg it is 77.6%, the remainder being
  defensive error paths no corpus program triggers). Full suite, vet,
  gofmt, race (./tests/...), and the CGO_ENABLED=0 CLI build all green
  (commit 9a1f514). Corpus constraints documented in the harness package
  doc: no string arithmetic (KI-020, a Phase 8 boundary), no goto/label or
  <close> (Phase 5), no pairs/ipairs/next/select (Phase 8 stdlib — generic
  for hand-builds its iterator), print refuses reference kinds. No new
  KNOWN_ISSUES.
- Phase 4: Acceptance sign-off (VM-006) — Phase 4 closed: CMP-001..006 +
  VM-001..006 all DONE; the phase acceptance "per-instruction tests,
  basic programs end-to-end (including closure/vararg/tail-call programs)"
  is met. Measured gates: coverage internal/compiler 91.6% (1381/1507),
  internal/vm 90.9% (1203/1324), internal/bytecode 100.0% (272/272),
  runtime 97.6%, value 96.4%, table 99.6%, lexer 98.6%, parser 96.7% —
  every CLAUDE.md §7 target met (global raw 92.7%, production-only
  94.4%); full suite, vet, gofmt, race (vm/runtime/differential/
  integration/harness), and the CGO_ENABLED=0 CLI build all green;
  differential 191 RUN nodes with 0 FAIL against official 5.4.9.
  docs/specifications/opcodes.md brought to the Phase 4-complete state:
  the stale "execution semantics unimplemented" status header/legend/§8/
  §9 rewritten to record VM-001..005 as implemented, the Phase 5
  explicit boundaries (function metamethod dispatch tmExec/tmCallBoundary
  KI-023, <close>/TBC KI-025, goto/label codegen), and new §9
  execution-model bullets for VM-003 (call/for/closure/vararg/setlist
  opcodes) and VM-004 (error decoration over real frames). TASKS/
  PROGRESS/ROADMAP synced; Phase 4 → DONE. Docs-only commit, no
  production code changes (commit c3bdea2).
- Phase 3: Runtime basics (`internal/runtime`, ADR-0008) — the official
  call machinery Go-ized with explicit error propagation (no panic on the
  normal error path): State with an explicit register stack and base
  sentinel frame, CallInfo frame chain with the CIST_C bit, the faithful
  stack budget (LUAI_MAXSTACK / ERRORSTACKSIZE growth: "stack overflow"
  then "error in error handling", ldo.c:268-300), the nCcalls C-depth
  budget (LUAI_MAXCCALLS=200 → bare "C stack overflow", with the 201..219
  overflow-handling window and ≥220 "error in error handling"), Call /
  Precall / Poscall with the moveresults four-way adjustment, error values
  as first-class citizens (`*Error` carrying any value, decorated with
  "src:line: " only from Lua frames — luaG_addinfo/chunkID rules), the
  Pcall protection boundary (luaD_pcall save/restore; Go panics converted
  to Lua errors at the boundary; nCcalls leak-then-restore faithful to
  longjmp), and the errfunc handler (luaG_errormsg semantics: the handler
  result replaces the error; an always-erroring handler is bounded by the
  C budget). Lua closure execution is an explicit ErrUnimplemented
  boundary (Phase 4 VM wires it in); __call is reserved for Phase 5.
  TestRuntimeDifferential compares a 33-op corpus (call errors, raise
  values/identity, xpcall handler semantics, C-depth 150/300, WHERE
  levels 0..10, chunkID forms, non-tail stack overflow) against official
  Lua 5.4.9 — all PASS byte-identical. Coverage 98.5% (commit 8a935e2).
  Deviations KI-015..017.
- Phase 3: Runtime property test (RTB-005) — random Push/SetTop/Call/
  Raise sequences (half wrapped in real Pcall boundaries) checked against
  a shadow model predicting top/frames/nCcalls after every operation,
  structural invariants (base sentinel, frame chain, Prev links), error
  discipline, and determinism (double-run transcript equality); 48 seeds
  × 120 operations (commit 0d73cb9).
- Phase 3: Lua 5.4 table (`internal/table`, ADR-0003) — array+hash
  hybrid with the official 5.4.9 behavioral contract (layout is Go-ized
  and unobservable; behavior is the contract). Official key
  normalization (float→int keys, -0.0≡0, `table index is nil`/NaN
  errors, nil-value delete), the newkey/finishset split (re-setting an
  existing key never re-runs sizing), computesizes-faithful array
  growth with power-of-two range counting, insertion-ordered hash nodes
  with dead-node retention (deleting the current key during pairs()
  traversal stays legal), strictly-after `Next` with positional array
  resumption and the bare `invalid key to 'next'` C-frame error, and a
  full replication of the `luaH_getn` border-hint state machine (the
  alimit hint decides which valid border `#` returns for holey tables).
  Metatable storage and reference wrapping land here; weak-table modes
  and ephemerons are reserved for the GC phase. TestTableDifferential
  compares a 24-section operation-sequence corpus (156 printing lines,
  probe-verified goldens p26–p37) against official Lua 5.4.9 — all
  PASS; differential testing found and fixed two fidelity divergences
  (the getn hint replication and the re-set sizing double-count).
  FuzzTable asserts error discipline, round-trips, border validity,
  traversal and determinism (45s campaign: 1,497,105 execs, 0 crashes).
  Coverage 100.0% (commits a802003, 697b1c6). Deviations KI-012..014.
- Phase 3: Lua 5.4 value representation (`internal/value`, ADR-0002) —
  explicit tagged Value struct (no unsafe, no NaN-boxing; TD-001), Object
  with cached string hash, and the primitive operation set verified against
  the official 5.4.9 reference (probes p1-p25): op_arith family with
  two's-complement integer wrap and luaV_idiv/luaV_mod special cases,
  logical right shifts via unsigned intop, luaV_equalobj raw equality
  (false ~= true, cross-variant numbers) and exact int-float comparison
  precision rules, luaO_str2num (hex wrap, KI-005 exponent saturation
  shared with the lexer), tostringbuff %.14g rendering, glibc NaN-sign
  normalization for pow/mod (KI-010), and both luaG_ordererror message
  forms. TestValueDifferential compares a 212-line corpus (197
  expressions + 15 error cases) against official Lua 5.4.9 with a strict
  test-local evaluator; all PASS. Coverage 96.4% (commit 48ecee9).
- Phase 2: recursive-descent Lua 5.4 parser (`internal/parser`)
  mirroring the official lparser.c structure — full statement and expression
  grammar with the official operator priority table (`^`/`..` right-associative),
  official error discipline (sticky first error, check_match simple/complex
  forms, semantic-family errors without "near"), and the official recursion-depth
  guard ("C stack overflow", LUAI_MAXCCALLS = 200) at the same three sites
  (subexpr, restassign, statement), keeping the observable depth thresholds
  verified against the official 5.4.9 reference. 17 top-level tests: 129
  golden/error/accept table entries, depth-threshold table, left-associativity
  and flat-statement non-overflow checks (commits 56d49ba, 57177aa).
- Phase 2: parser fuzz + differential coverage (PAR-007) —
  `FuzzParser` (33 seeds; no-panic, error-shape and determinism invariants;
  15s run: 1,239,542 execs, 0 crashes) and `TestParserDifferential`
  comparing the first-error Msg/Near/Line against official Lua 5.4.9 luac
  over a 28-case corpus (semantic, MAXVARS, 13 syntax-error probes, clean
  programs); all 28 PASS (commit 175dfd5).
- Phase 2: compile-time semantic analysis (`internal/semantic`,
  driven by the parser at the official check points per ADR-0011) — lexical
  scope/local tracking with shadowing and lifetime, read-only `<const>`/`<close>`
  assignment checks (including const upvalues across nested functions), the
  MAXVARS=200 local limit (errorlimit message carrying the official "near"
  token), label duplication / goto visibility / jump-into-local-scope checks,
  `break` resolution across while/repeat/for loop blocks, and repeat-until
  condition scoping. Error Msg/Near/Line match official Lua 5.4.9 exactly,
  verified case-by-case against the reference; parser coverage 96.7%, semantic
  94.2% (commits e7289fb, 7244ad2). Known deviations: for-loop hidden "(for
  state)" locals are codegen internals not modeled (MAXVARS undercount at the
  200-local boundary, KI-009); consecutive-label greedy-skip omitted (dup-label
  line number, KI-008).
- Phase 2: AST node set (`internal/ast`) covering the full
  Lua 5.4 grammar — every statement and expression kind verified against
  the official parser and reference probes, source positions, pre-order
  `Walk` with inspector pruning, and deterministic single-line S-expression
  `Dump` for golden testing (100% statement coverage).
- Phase 1: Lua 5.4.9 lexer (`internal/lexer`) and token set (`internal/token`)
  — full token vocabulary, position tracking with official line-break rules,
  names/keywords, numerals (decimal/hex integers, floats, hex floats with
  saturating exponent handling), short strings with all escapes, long
  strings/comments with level delimiters, and the complete official lexical
  error set with txtToken/lexerror near-fragment semantics (differential-
  verified against the official 5.4.9 reference; coverage: lexer 98.6%,
  token 100%).
- `tests/fuzz`: FuzzLexer with determinism/error-shape invariants and a
  15-seed regression corpus (20s run: 2,428,708 execs, no crashes).
- `tests/differential`: lexer differential harness comparing error
  Msg/Near/Line against official Lua 5.4.9 luac output over a 26-case
  corpus; SKIPs honestly when the reference build is absent.

### Fixed

- Examples/CI/Package — PRJ-019 (Windows native observation round,
  2026-12-20): three Windows-compatibility fixes from the first
  native Windows host replay. (1) examples/sandbox embedded the
  jail path raw into a Lua string literal — a Windows backslash
  path is an invalid escape (`\U` in C:\Users\...), failing the
  self-verifying demo on every Windows host; the probe now embeds
  the slash form (the jail gate normalizes through
  filepath.Abs/Clean; the Windows file APIs accept "/";
  6de09b4). (2) The package library hardcoded the Unix path
  constants (LUA_DIRSEP "/", /usr/local .so defaults) with no
  Windows branch — the official luaconf.h v5.4.9 splits on
  _WIN32 (`\` + `!\`-root .dll templates) and loadlib.c
  setprogdir expands "!" with the executable directory at
  library open; both branches are now mirrored build-tagged
  (paths_windows.go/paths_other.go + setprogdir_windows.go/
  setprogdir_other.go, ADR-0009 discipline). The Windows branch
  is pinned by source-derived tests (lua.org ships no Windows
  binary — empirical capture UNVERIFIED; KI-054); POSIX golden
  captures embedding default templates skip on Windows via
  windowsHostPathSkip (0cf55a3). (3) ci.yml's test-job multi-line
  steps ran under pwsh on windows-latest, where only the LAST
  command's exit code decides the step — the examples step
  masked the failing sandbox example; the job now defaults every
  step to bash (the masking mechanism reproduced locally:
  mid-failure rc=0, last-failure rc=5; f208f8a). Verified on two
  hosts: native Windows (suite 30 pkgs, examples 9/9, cross ×6)
  and WSL Linux (suite, race 0 reports, conformance EXIT 0
  against the official 5.4.9 reference built in WSL, live
  differential; §7 union global 93.0%, package 85.28%).

- Compiler/Parser — CMP-009: line attribution now mirrors the
  official ls->lastline — the line the last consumed token's LEXING
  COMPLETED on. luaX_next captures ls->linenumber before advancing
  (llex.c:566), and read_long_string advances it per embedded
  newline (inclinenumber), so a multi-line long string stamps its
  END line: LOADK/value materializations, funcargs fixline (the
  STRING sugar entry line), block-exit RETURN inheritance, and
  error-message lines (syntaxError/checkMatch/spos) all carried the
  start line before; the official carries the closing line.
  Mechanism source-verified (llex.c/lparser.c/lcode.c); 18
  instruction-level listings MATCH the reference, errA/errB/km
  error output identical (1e47519).
- Bytecode — CMP-010: the disassembler rendered LOADK/LOADKX
  constant comments through fmt as a format string — a constant
  containing '%' printed as garbage ("%d|%x|%%" → "%!d(MISSING)").
  The official addcomment path (luac.c printcode) appends the
  quoted text verbatim; the constant now prints with %s. Golden
  regression pins the official rendering (3eafbe3).
- String — STD-013: bounded two resource-amplification paths found
  by the CI-002 fuzz replay. `string.pack` 'c<N>' padding appended
  byte-by-byte (geometric realloc chain with GC-kept generations:
  6.03×-field TotalAlloc; a ~1GB field peaked 4.19GB vs the
  official 0.98GB); it now grows once to the exact size and fills
  in place (CLI probe 0.57s / 981MB — official parity, 0.77s /
  978MB). `string.rep("", n)` ran the full O(n) copy loop for
  empty inputs (2.27s for n=10^9; the official's zero-length memcpy
  loop: 1.22s); a semantically exact fast path now returns ""
  immediately — huge non-empty reps keep the O(n) shape, mirroring
  the official. Semantics unchanged: differential/conformance
  green; regression tests pin the resource bounds (0b08389). The
  FuzzPack corpus also guards 'c' fields ≥ 100MB (resource-bomb
  class — legitimate official-parity allocation aggregated across
  fuzz workers; pinned elsewhere by golden t03, the allocation
  test, and conformance; 768ebd2).
- CI/release — the publish checksum step enumerated `dist/` with
  `sha256sum *`, which fails on the per-target binary directories
  the merge-multiple download leaves behind ("Is a directory",
  rc=1 under bash -e — the job could never succeed); now enumerates
  files only (self-excluded, sorted, relative names). Latent — the
  release workflow had never run (no tag/remote); found by CI-002
  local verification (376e5b2).
- Stdlib/base — STD-012 data race fixed (fb57a14, discovered by the
  FIN-006 full-suite race re-verification): the package-level canonical
  ipairsaux/next values (f10b7b0, CONF-001/B6 era) were GC-tracked ref
  objects shared across lua_State groups — two gc.Group mark traversals
  raced on the same Header (8+ DATA RACE reports under -race from
  lua.TestMultiStateParallel; latent since f10b7b0). Fix: a
  group-private libValues cache on runtime.State (eager create in the
  main branch, pointer inheritance in coroutines — the
  interrupt/budget/caps group-sharing pattern) behind a LibValue
  get-or-create accessor; the base library's three call sites
  (PairsNative/IpairsNative/OpenBase) now cache one canonical ref
  object per group. This mirrors the official VLCF light-C-function
  caliber (lua.h:382: lua_pushcfunction = lua_pushcclosure(L, f, 0), a
  bare non-GC pointer compared by fvalue at lvm.c:597) and restores the
  GC ownership invariant (one object per group). Within-group identity
  is unchanged (ipairs{} == ipairs{}; select(1, pairs(t)) == next);
  new battery internal/stdlib/base/canonical_test.go (within-group /
  cross-group / coroutine arms).
- VM — VM-010 KI-028 disposition (874498c + 2bcf4fe): the
  funcnamefromcode naming channel — method-call argument errors (the
  "calling 'x' on bad self" arm closed), local-alias calls, metamethod
  and tail-call-site names, the utf8-iterator Lua-frame arm; new KI-052
  registration (math.fmod/package.searchpath zero-arg check-order
  artifact); remaining registered residuals: the atan2 process-level
  nondeterminism (both official outputs legal) and the
  unnamed-register call-site topology. CLI differential battery
  (n01-n10) against official 5.4.9 goldens.
- Stdlib — STD-011 type-name convergence (1657c98): the five
  per-package type-name helpers delegate to runtime.TypeArgName
  (single source of truth; zero behavior change for base/debug/
  coroutine). The scope-extension scan of the io/os copies found the
  missing official light-userdata arm (upvalueid tokens rendered
  'userdata' where the official renders 'light userdata',
  lauxlib.c:199-200) — fixed toward the official; new pins
  TestIOLightUserdataArm/TestOSLightUserdataArm (official goldens
  captured first; red before, green after).
- Io — STD-010 popen fd placement fixed (d2e8938): the r-mode child
  now inherits the process stdin (fd 0 was unwired — reads landed on
  /dev/null); the KI-035 "fd placement matches the official" claim
  corrected; CLI differential battery TestPopenCLIDifferential (five
  process-level forms).
- Gc — GC-008..011 string billing and key retention family
  (2853849 + 502abf0 + c970718 + fd8de55 + 16bed46 + dbf1095 +
  35c5528 + 8167659): every string creation charged against GC debt
  (GC-008 — the official luaC_newobj caliber; exactly-once billing
  behind the IsLinked guard; KI-046 registered); string-key objects
  retained and marked like the official (GC-009 — node-key semantics
  via the hkeysObj parallel slice; weak tables never clear string
  keys; KI-047 registered); the remaining string-creation sites wired
  through the charged NewString (GC-010 — the wiring diff is the
  authoritative site list) plus the OP_VARARG top-raise-before-step
  fix and the ADR-0012 caliber research (unified conservative estimate
  maintained; four re-evaluation triggers registered); the Step/Raise
  site matrix full re-walk (GC-011 — ADR-0012 trigger 4; no missing
  sites; three pacing-level divergence families registered). Related:
  the GC-012 interning evaluation (13af36b) keeps interning deferred
  and corrects the KI-050 mechanism text.
- Conformance — CONF-001 (ab7717a harness + 1ce8bdd record): the
  official Lua 5.4.9 test-suite harness (scripts/test-conformance.sh —
  unmodified upstream tests in a scratch copy; PASS/FAIL/SKIP/
  UNSUPPORTED/INFRA-ERROR classification) surfaced the CONF-era fix
  family: goto/label scoping and line attribution (6b5247f); the
  blamed register threaded through table-access varinfo (d1e6b56); an
  explicit null-source sentinel (260bca0); the glibc stdio buffering
  model mirrored for file handles (d1fcd4f); the gsub trymt
  re-dispatch stack geometry (5603cc9); C99 precision-zero and
  alternate-form rules in string.format (23e6968); the
  binary-after-comment signature check in the loader (4e73755); the
  official callk continuation for dofile (45be838); TFORCALL/TFORLOOP
  line attribution (c4dc7ca).
- Runtime — KI-017 closed (06b58d9): protection boundaries now shrink
  the stack after overflow errors (stackInUse/shrinkStack mirror
  ldo.c:302-314 / luaD_shrinkstack) — "repeated stack overflows"
  (errors.lua:504-506) reports "stack overflow" on the second overflow
  instead of "error in error handling". The Known-deviations entry is
  removed with this fix.
- Base/string/runtime — value identity and closure shape family
  (f10b7b0 + 88cedd5 + d639f8b, CONF-001/B6 era): ipairs/next value
  identity and the pairs lua_callk continuation (the canonical
  light-C-function values — re-scoped per group by STD-012 above); the
  gmatch iterator shaped as the official 3-upvalue closure;
  pcall-boundary upvalues closed at the protected function slot.
- Naming channels — error-name family (a1df10b + 83945f5 + 0ee02e5 +
  971b1d5 + 0c4c832 + f7432ec): argument checks routed through the
  official name channels; the __name arm in ObjTypeName plus the
  TypeArgName probe; uvIdx threaded through the upvalue-cell naming
  chain; one-shot interrupt sentinel reset with errfunc suppression;
  lexer errors decorated with the chunkID composition; coroutine
  argument errors through the A1 name channel.
- Smaller fixes: the loadlib boundary error wording "open" →
  "absent" (57d7138, CONF-001 finding — loadlib.c:531-532 mirror);
  the bare-return freereg slot escaping the register window check
  (ba23019).

- Runtime: error decoration gate removed (3d2be75) — raiseRunError
  carried an extra `line > 0` condition where the official
  luaG_runerror (ldebug.c:848-860) has none: a Lua frame's runtime
  error is decorated with the resolved line verbatim (-1 when the
  proto carries no lineinfo, luaG_getfuncline ldebug.c:86-88; NULL
  source renders "?", ldebug.c:827-828), so a stripped chunk's
  runtime error decorates "?:-1: " on both sides (probe 2026-12-18).
  The condition was an unprobed over-application of the luaL_where
  (lauxlib.c) currentline rule to the raise path; Where() keeps its
  gate (it mirrors luaL_where exactly). Discovered by the BC-006
  interop battery's stripped arms; internal/vm hand-built-proto
  goldens tightened to the "?:-1: " prefix (77 arms across 10 files),
  differential and integration suites unaffected (real compiled
  chunks carry lineinfo — the gate never fired for line >= 1).

- Loader: streamed reader — KI-031 closed (f822dfb). The old
  drain-then-parse LoadReader deviated from the official ZIO
  geometry: the reader was drained fully before parsing, so a parse
  error never stopped the reader (a never-nil reader hung golua54;
  registered 2026-12-17, STD-006 docs batch). Fix: verbatim mirror
  of the official lazy streaming — lexer.NewPumped fill callback with
  sticky EOZ (lzio.h:20 zgetc fills only when the buffer is
  exhausted; lzio.c:23-34 maps nil and empty-string results to EOZ;
  the parser stops pulling at TK_EOS), the LoadReader pump closure
  (one generic_reader call per fill inside a per-call boundary — the
  p31 stack-balance discipline; empty string = EOZ; numbers coerced
  as lua_tolstring does; any other kind raises "reader function must
  return a string", lbaselib.c:381; a reader raise becomes the load
  error object; a Go-level failure is recorded and given priority
  over the truncated parse result), a single outer protection
  boundary mirroring luaD_protectedparser (ldo.c:1009-1052), and a
  protectedRun *Error pass-through convention (a panic carrying a
  Lua error value unwinds with the object intact — mirroring the
  official longjmp from the lua_call inside luaZ_fill; string
  panics still convert). Parse errors now stop the reader at once.
  Batteries: p36_stream official capture on both channels (s1-s6:
  EOF call count / ""=EOZ / parse error with text left in the chunk /
  a token split across chunks / a chunk-end parse error with a
  never-nil reader / the bare object of a pcall-wrapped reader
  raise); p22_interleave captured into testdata but stays unwired —
  its case-2 golden carries the CLI msghandler traceback
  (lua.c:135-165), which the test harness cannot reproduce (Phase
  10/KI-026 family); its geometries are pinned by p36 s5/s6. Units:
  TestPumpedLexer (4 arms), TestLoadReaderStreamed (10 arms, incl.
  the 201-locals codegen decoration byte-identical to the official
  capture), TestPanicLuaErrorPassesThroughBoundary. Coverage
  (union): loader 85.2% (109/128) ≥ 85% target; cross-union 92.7%.
- Loader + io: strerror fidelity for the rare-errno set — KI-032
  closed (f645632). The official errfile (lauxlib.c:750-759/833)
  renders file open/read failures through C strerror(errno);
  golua54 mapped only the common errnos to the glibc strings and
  fell back to Go error text on rare ones (ELOOP/ENOTDIR/
  ENAMETOOLONG/... — registered 2026-12-17, STD-006 docs batch).
  Fix: strerror extracts the syscall.Errno from the error chain
  (errors.As — every open/read failure is a PathError wrapping an
  Errno, probe-verified for ENOENT/EISDIR/ELOOP/ENOTDIR/
  ENAMETOOLONG/EACCES) and renders through a host-glibc C-locale
  table (1-40, the authoritative strings captured via a C
  strerror(3) probe); outside the table, glibc's own "Unknown
  error %d" fallback. A synthetic Go error (no Errno) keeps its Go
  text — the loader's file operations always carry an errno, so
  there is no official counterpart (documented caliber). Also
  corrected the io errnoMessages table: entries 5 (EIO) and 18
  (EXDEV) carried musl-style strings; now the host glibc's
  authoritative renderings. Batteries: p35_fserrno — the official
  capture taken first (md5-guarded, read-only arms:
  ENAMETOOLONG/ENOTDIR/EISDIR/ENOENT), wired into the integration
  golden battery (25) and the live differential (comparable 25);
  the ELOOP/permission arms live in the loader unit battery
  (t.TempDir fixtures), which grew to 14 arms (TestStrerror 8 +
  TestLoadFileErrorArms 6). Loader union coverage 85.4% (76/89)
  ≥85%.

- Stdlib (math) + runtime: the RNG state now lives in the official's
  shape — a FULL userdata shared as upvalue 1 by the random/randomseed
  C closures (3e5c968 — KI-030 closure). The official setrandfunc
  (lmathlib.c:653-659) allocates the RanState via lua_newuserdatauv and
  registers both natives with luaL_setfuncs n=1, so the debug family
  observes the state; golua54 carried it in a Go closure capture
  instead, and debug.getupvalue reported nups=0 with NULL for every
  index. Fix: Function.Upvals — the official CClosure.upvalue[] plain
  slots (not shared UpVal boxes) — with the VCCL arms of
  GetUpvalue/SetUpvalue/UpvalueID (lapi.c:1356-1452: the (name, value)
  two-result protocol, the "" VCCL name, the NULL zero-result arm keyed
  on found, the per-slot lightuserdata id token cached per
  closure+index — the official slot address, distinct across closures
  because the official allocates one upvalue[] per closure), the
  GetInfo 'u' count (ldebug.c:345-356 — math.random reports nups=1),
  and the GC traverse (traverseCclosure, lgc.c:599-604 marks each
  slot). The math registration mirrors setrandfunc verbatim; the RNG
  stream is bit-identical (m06/m07 goldens byte-invariant). Registered
  divergence (UB crusade): after debug.setupvalue corrupts the RNG
  upvalue the official dereferences lua_touserdata's NULL and
  SEGFAULTS (exit 139, verified 2026-12-18 — no official message
  exists); golua54 raises a clear Lua error for every corrupted shape.
  Verified FIRST against the official 5.4.9: the m09 probe battery
  (md5-guarded) — including the type-name finding that
  type(debug.upvalueid(...)) is "userdata" on BOTH sides (the official
  5.4 type table maps light userdata to "userdata", ltm.c:30 —
  "lightuserdata" is a LuaJIT name). Regression: TestUpvalueVCCLArms
  (bare geometry) + the math structure/stream/corruption battery + the
  m09 integration and differential runs.

- Stdlib (string): gsub's table replacement is now metamethod-aware
  (f989e9f — KI-027 closure). The official add_value indexes the
  replacement table via lua_gettable (lstrlib.c:916-918): luaV_gettable
  takes the raw hit first and follows the __index chain on a miss — but
  golua54 read the raw table, so an __index-carrying replacement was
  silently ignored. Fix: addValue's table arm rides
  State.GetIndexed(3, key) — the lua_geti/luaV_finishget mirror (the
  STD-003 seam) — addressing the replacement as gsub's arg 3
  (frame-relative); GetIndexed restores top, so the match loop's stack
  geometry is untouched, and the defensive AsTable payload arm goes
  with it (the official has no such check). Verified FIRST against the
  official 5.4.9 (the probe goldens captured before the fix): the
  function/table/false/number/raise arms, raw-hit-wins-over-__index and
  the missing-key keep. Also corrected the KI-027 registration's number
  example — a __index returning 42 stringifies to "42" (lua_isstring
  counts numbers), it does NOT raise "invalid replacement value".
  Regression: TestGsubTableMetamethod (bare geometry) + the s09 e2e
  probe (the official-captured golden pins the Lua-frame decorated
  raise end to end).

- Stdlib (base): rawset's key errors are now catchable Lua errors
  (d8c52eb). The official luaB_rawset ends in lua_rawset →
  luaH_newkey → luaG_runerror — a nil/NaN key raises as a Lua VALUE,
  so pcall catches it. golua54's RawsetNative returned a bare
  *table.Error (a Go error, not *runtime.Error) which escaped pcall's
  asLuaError check and leaked past the protection boundary (the
  official catches it, golua54 exited uncaught). Fix: raise via
  L.RaiseRunError — the same channel as the VM's rawSet
  (exec_table.go) — so the message rides the Lua error channel with
  the correct frame geometry: the C frame (the rawset call) stays
  BARE (the official's raise-time luaL_where(L,1) is "" for a C
  frame), while OP_SETTABLE inside a Lua frame decorates
  ("rk2.lua:1: table index is nil"). Probe-verified the decoration
  asymmetry on both sides. Regression: TestRawsetNativeKeyErrors
  (bare caliber — nil/NaN keys raise, a nil VALUE passes) + the s02
  integration golden "false\ttable index is nil" (byte-exact against
  the official).

- Runtime: the dead-marking raise-site copy survives the library
  error xmove (COR-007 probe n09 — the one real divergence the matrix
  battery found). The official dead thread keeps the error object at
  `top-1`: `luaD_seterrorobj`'s default arm copies `top-1` via
  `setobjs2s` (copies do not move, ldo.c:104-107), and the library
  error xmove (`lua_xmove(co, L, 1)`, lcorolib.c:50) removes only the
  TOP copy — so `luaE_resetthread`'s `top-1` read (lstate.c:342-343)
  still finds the object, and `coroutine.close` after a LIBRARY resume
  error returns the DECORATED message ("chunk:line: z"). golua54's
  `*Error` channel (ADR-0008) discards the raise-site push, leaving
  stale garbage at `top-1` — close returned the bare "z" instead.
  (COR-005's p4b drove Resume directly — no xmove — so the gap never
  showed; COR-006's auxwrap bridge compensated the wrap path but
  `CloseNative` had none.) Fix: `Resume`'s dead-marking branch now
  writes the error value to `top-1` before `seterrorobj`'s Push
  (`if L.top >= 1 { L.Set(L.top-1, luaErr.Value) }`), and COR-006's
  "duplicate unread by any live path" registration is corrected — the
  duplicate IS read, by the close pass. Regression:
  `TestDeadMarkingRaiseSiteCopySurvivesXmove` (runtime: stub error →
  Resume → XMove → CloseThread, the decorated object all the way) +
  corpus p86-close-status (e2e, official golden).

- Runtime: open upvalues now dereference the OWNING thread's stack.
  The official `UpVal`'s `v` pointer targets the stack of the thread
  that captured the local (lstate.h UpVal union), so a closure running
  on another thread reads and writes the owner's slot. golua54's open
  `Upvalue` stored only the slot index and dereferenced it against the
  READING thread — a coroutine body capturing a main-thread local saw
  garbage at the same index of its own stack (surfaced by COR-006
  probe p06: `bad argument #1 to 'coroutine.resume' (thread expected,
  got function)` where the official returns the non-suspended precheck
  message as a RETURN, never a raise). `Upvalue` gains `Owner *State`
  (set by `FindUpvalue` on the capturing thread; `L.openupvals` is
  owner-local by construction, so the official identity check
  `up->v == s2v(level)` reduces to slot equality); `UpvalueValue`,
  `SetUpvalue` and `CloseUpvalues` follow the owner, mirroring the
  pointer chase; closed upvalues keep `Owner` nil. Regression:
  `TestUpvalueCrossThreadOwnerDeref` (cross-thread read/write/close
  with a decoy slot) + integration probes x10/x11 (official goldens:
  the body mutating a main-thread local across resumes, and a capture
  outliving its frame — closed into the UpVal — still read on the
  coroutine). Commit b05aa97.

- Compiler: `removeVars` now truncates the shared actvar array like the
  official removevars (lparser.c:329 `dyd->actvar.n -= (nactvar -
  tolevel)`). Pre-existing bug surfaced while wiring CMP-006 function
  bodies: after a block closed, stale Vardesc entries accumulated, so a
  later `newLocalVar` (appends at the array tail) and `adjustLocalVars`
  (indexes by nactvar) disagreed about which entry a new local owned —
  the new local inherited the stale entry's name in the debug info
  (probe: `do local x = 1 end; local y = 2` listed both locals as "x"),
  and the MAXVARS check counted dead variables. The truncation lives at
  the end of `leaveBlock` rather than inside `removeVars` because the
  official movegotosout then reads the removed variables' (still
  allocated in C) ridx values to decide the close bit — the Go slice
  must stay readable until those reads are done; observationally
  identical. Regression test: TestActvarTruncationRegression (golden
  listing verified byte-exact against the reference luac).

### Changed

- Platform-compatibility code consolidated into `internal/platform`
  (PRJ-020, user instruction 2026-12-20): the os.clock CPU channel moves
  from the stdlib/os two-arm split to `platform/cpu_unix.go` /
  `cpu_windows.go` / `cpu_other.go` (exported `CPUSeconds`), and the
  package library's path constants + setprogdir mirror move from
  `stdlib/package` to `platform/lua_paths_windows.go` /
  `lua_paths_other.go` (`LuaDirSep` / `LuaPathDefault` /
  `LuaCpathDefault`) + `platform/execdir_windows.go` /
  `execdir_other.go` (`ExpandExecDir` / `ErrModuleFileName`);
  `package.go` aliases the constants and calls `platform.ExpandExecDir`
  at the setpath tail. Zero behavior change — values and mechanics move
  verbatim (ADR-0009 discipline: platform branches live in
  internal/platform only). The `cpu_other.go` arm (!unix && !windows → 0)
  closes the latent GOOS=js build gap the two-arm split left
  ("undefined: cpuSeconds"; js/wasm build verified rc=0 — plan9 keeps
  its pre-existing lauxlib/sys/io syscall gap, registered in
  compatibility/platform.md «矩阵外目标»). Verified on two hosts: native
  Windows (suite 30 pkgs, cross ×6, platform unit tests) and WSL Linux
  (suite 30 pkgs against the official 5.4.9 reference, unix-arm
  platform tests).

- Module path renamed to `github.com/huism/golua54` (PRJ-009, user
  instruction 2026-12-20): the go.mod module line and all 312 Go
  files now carry the GitHub-style import path (`golua54/lua` →
  `github.com/huism/golua54/lua`, likewise every internal package).
  Embedders must update their import paths; no runtime behavior
  change. Verified: full build/vet/test green; `go list -m` reports
  the new path.

- CI — fuzz execution speedup (CI-003, user instruction
  2026-12-20): the weekly fuzz workflow runs its 10 targets as
  parallel matrix cells (`fail-fast: false`) instead of one
  sequential loop — wall ≈ a single cell instead of 10x, and the
  old loop's first-failure abort no longer skips the remaining
  targets. The local `ci-local.sh fuzz` replay mirrors the
  parallelism with a worker budget (total ≈ logical cores;
  `CI_LOCAL_FUZZ_PARALLEL` knob: 10 default / 4 staged /
  1 sequential-faithful) — measured 10/10 clean in 119s wall vs
  ~21 min sequential (10.6x); per-target exec counts drop
  proportionally (behavioral-gate tier), coverage depth stays with
  the weekly CI cells.
- Shebang/BOM handling clarified as a loader-layer concern (official
  lauxlib.c skipBOM/skipcomment): the lexer emits raw tokens for `#!` and
  BOM bytes, matching official lexer behavior (docs/TASKS.md LEX-007).

### Known deviations

- Windows host-caliber registrations (PRJ-024, 2026-12-21): the os.date
  caliber family (C89-era strftime option set, representability windows,
  gmtime standard-offset quirk, tmpnam form, rename EEXIST caliber;
  !%Z display name and TZ env non-mirrorable — KI-058), the frexp
  non-finite exponent caliber (KI-059), the MSVC CRT artifact family
  (not mirrored — KI-060), io.popen text-mode conversion pending
  (KI-057), and the official suite's Windows host-dependency family —
  the official MSVC build fails identically on the POSIX-bound surfaces
  (attrib/main/files; the helper cells need gcc/make, CI-ubuntu only —
  KI-061; KI-055 Windows supplement) — user-facing environment/usage/
  differences: docs/guide tools-debugging + compatibility/official-
  tests.md §8.

- "lexical element too long" buffer cap not implemented (unreachable in
  practice; KI-004). Hex-float exponent overflow handled with a documented
  saturating strategy matching the reference build's measured behavior
  (KI-005). Parser recursion depth starts at 1 (CLI parity; direct embedders
  would officially start at 0 — one-level deviation at extreme nesting,
  KI-006). Constructor item caps ("too many items in a constructor") not
  implemented — unreachable in practice (KI-007). Official labelstat's greedy
  skip of `;`/`::` no-op statements omitted — AST-observationally equivalent,
  differs only in depth for 199+ consecutive labels (KI-008). Official
  `return f()` tail calls are unbounded (OP_TCALL); stack-overflow probes
  must use non-tail recursion (KI-015). CLI nCcalls base offset observed
  (p41b fires at script n=197 vs static prediction); differential tests
  use thresholds away from the boundary (KI-016). "then ; break" takes
  the special break path in
  golua54 (empty statements are AST-invisible) where the official takes
  the regular one — semantically identical, instruction shapes differ
  (KI-018).

- Phase 0: project skeleton, engineering rules (CLAUDE.md), ROADMAP, TASKS,
  PROGRESS, KNOWN_ISSUES, 10 architecture ADRs, MIT LICENSE, CI/benchmark/
  release workflows, Makefile, upstream verification record for Lua 5.4.9.
- `cmd/lua`, `cmd/luac` stub entry points that fail loudly until implemented
  (tracked in docs/TASKS.md) — superseded by the CLI-001/CLI-002 entries
  above (2026-12-20).

<!-- No remote repository is configured yet; add the compare link once a
     remote exists (remote pushes require explicit authorization). -->