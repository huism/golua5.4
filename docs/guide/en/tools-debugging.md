# Tools & Debugging

## The luac workflow

```bash
./luac -l -l script.lua       # compile + full disassembly (headers + per-instruction)
./luac -o out.luac script.lua # choose the output file
./luac -s script.lua          # strip debug information
./luac -p script.lua          # parse check only
./luac -- a.lua b.lua         # multiple files (-- ends the options)
```

Default output name = program name + `.out` (the official `PROGNAME
".out"` rule; i.e. `luac.out`). Options match official luac.c:
`-l`/`-o`/`-p`/`-s`/`-v`/`--`/`-`.

## Loading bytecode (Go side)

```go
chunk, err := L.LoadReader(r, "chunkname", "b") // "b" = bytecode / "t" = text / "bt" = both
```

The bytecode interoperates with official 5.4 luac (verified
byte-for-byte; CLI-003). On the Lua side, `string.dump` serializes a
function into a bytecode string; the dump round-trip probe lives in
examples/loading.

## Runtime hooks: SetHook

```go
err := L.SetHook(func(s *lua.State, ar *lua.Debug) error {
	switch ar.Event {
	case lua.EventLine:
		_ = ar.Currentline // current line number
	}
	return nil
}, lua.MaskLine, 0)
```

- `HookFn` = `func(s *lua.State, ar *lua.Debug) error`; a non-nil error
  surfaces on the Lua side (error-channel probe: examples/hook).
- Event constants: `EventCall`(0) / `EventReturn`(1) / `EventLine`(2) /
  `EventCount`(3) / `EventTailCall`(4) — the official `LUA_HOOK*` rules.
- Mask constants: `MaskCall` / `MaskReturn` / `MaskLine` / `MaskCount` —
  the official `LUA_MASK*` rules; `count` = 0 disables the counting hook.
- The `Debug` view: `Event` and `Currentline` fields (rules: GoDoc and
  the examples/hook golden).

## Error diagnostics

- Lua side: `pcall` / `xpcall` (with a traceback handler) / `warn`;
  `debug.traceback` and the rest of the debug library — function table in
  the manual §6.10.
- Go-side error types: `*lua.Error` (a Lua error value), `*lua.OpError`
  (operation error), `*lua.TypeError` (type error); sentinel:
  `lua.ErrStateClosed` (a closed State).

## Where to go next

- `go run ./examples/hook` — event vocabulary / Debug view / error channel
  / coroutine inheritance (self-verifying).
- `go run ./examples/loading` — the whole load family / dump round-trip /
  truncation (self-verifying).
- Manual: docs/manual/06-standard-libraries.md §6.10 (debug library),
  docs/manual/07-lua-standalone.md (the CLIs) — English translations
  under docs/manual/en/.