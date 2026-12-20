package differential

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/bytecode"
	"github.com/huism/golua54/internal/value"
)

// CMP-002 disassembly differential.
//
// Two layers:
//
//  1. TestDisasmD1Parity — the official `luac -l -l` output for a fixed
//     probe script, normalized for the documented %p deviations (host
//     addresses → deterministic proto identity), must equal golua54's
//     DisassembleString of the hand-built prototype pair byte for byte.
//     This pins the full listing format: header, instruction lines
//     (pc/line/mnemonic/operands/comments), and the constants/locals/
//     upvalues debug sections.
//
//  2. TestDisasmFormatParity — a corpus of scripts compiled by the
//     official luac: every output line must match the documented format
//     (header/summary/instruction/debug-section shapes, %-9s mnemonic
//     field padding), every mnemonic must be one of the 83 official
//     names, every MMBIN* event name one of the 25 TMS names, and the
//     header instruction counts must agree with the line counts.
//
// The corpus cannot be disassembled by golua54 yet (no compiler until
// CMP-003), so layer 2 validates the format contract the disassembler
// implements; layer 1 validates the disassembler itself against real
// official output. SKIPs honestly when the reference is absent
// (refLuac, scripts/setup-reference.sh).

const disasmD1Source = `local x = 1 + 2
local function f(a, b)
  return a * b - 1
end
print(f(x, 3))
`

// d1Proto builds the prototype pair the official compiler produces for
// disasmD1Source (mirrors internal/bytecode/disasm_test.go d1Proto —
// the fixture is test data, deliberately duplicated across packages).
func d1Proto() *bytecode.Proto {
	nested := &bytecode.Proto{
		SourceName:      "@d1.lua",
		NumParams:       2,
		MaxStacksize:    3,
		Linedefined:     2,
		Lastlinedefined: 4,
		Code: []bytecode.Instruction{
			bytecode.NewABC(bytecode.OpMul, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpMmBin, 0, 1, 8, 0),
			bytecode.NewABC(bytecode.OpAddi, 2, 2, -1+bytecode.OffsetSC, 0),
			bytecode.NewABC(bytecode.OpMmBinI, 2, 1+bytecode.OffsetSC, 7, 0),
			bytecode.NewABC(bytecode.OpReturn1, 2, 0, 0, 0),
			bytecode.NewABC(bytecode.OpReturn0, 0, 0, 0, 0),
		},
		LineInfo: []int8{1, 0, 0, 0, 0, 1},
		LocVars: []bytecode.LocVar{
			{Name: "a", StartPc: 0, EndPc: 6},
			{Name: "b", StartPc: 0, EndPc: 6},
		},
	}
	return &bytecode.Proto{
		SourceName:   "@d1.lua",
		IsVararg:     1, // official main chunk: lparser.c:955
		MaxStacksize: 6,
		Code: []bytecode.Instruction{
			bytecode.NewABC(bytecode.OpVarargprep, 0, 0, 0, 0),
			bytecode.NewAsBx(bytecode.OpLoadi, 0, 3),
			bytecode.NewABx(bytecode.OpClosure, 1, 0),
			bytecode.NewABC(bytecode.OpGettabup, 2, 0, 0, 0),
			bytecode.NewABC(bytecode.OpMove, 3, 1, 0, 0),
			bytecode.NewABC(bytecode.OpMove, 4, 0, 0, 0),
			bytecode.NewAsBx(bytecode.OpLoadi, 5, 3),
			bytecode.NewABC(bytecode.OpCall, 3, 3, 0, 0),
			bytecode.NewABC(bytecode.OpCall, 2, 0, 1, 0),
			bytecode.NewABC(bytecode.OpReturn, 2, 1, 1, 0),
		},
		K:        []value.Value{value.Str("print")},
		P:        []*bytecode.Proto{nested},
		LineInfo: []int8{1, 0, 3, 1, 0, 0, 0, 0, 0, 0},
		LocVars: []bytecode.LocVar{
			{Name: "x", StartPc: 2, EndPc: 10},
			{Name: "f", StartPc: 3, EndPc: 10},
		},
		Upvalues: []bytecode.Upvaldesc{{Name: "_ENV", InStack: true, Idx: 0}},
	}
}

var disasmAddrRe = regexp.MustCompile(`at (` + protoAddrAlt + `)`)

func TestDisasmD1Parity(t *testing.T) {
	luac := refLuac(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "d1.lua")
	if err := os.WriteFile(script, []byte(disasmD1Source), 0o644); err != nil {
		t.Fatal(err)
	}
	// Run with the script as a relative path so the official source
	// display is the bare file name ("d1.lua"), matching the fixture's
	// "@d1.lua" chunk name (luac strips the '@' and echoes the name it
	// was given).
	cmd := exec.Command(luac, "-l", "-l", "d1.lua")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("official luac -l -l failed: %v", err)
	}
	official := normalizeEOL(string(out)) // host line endings (hostadapt_test.go)

	// Normalize the %p deviations: strip both headers' "at <addr>" and
	// replace each proto's address with its deterministic identity.
	addrs := disasmAddrRe.FindAllStringSubmatch(official, -1)
	if len(addrs) != 2 {
		t.Fatalf("expected 2 proto header addresses, got %d:\n%s", len(addrs), official)
	}
	mainAddr, nestedAddr := addrs[0][1], addrs[1][1]
	if mainAddr == nestedAddr {
		t.Fatalf("main and nested proto addresses collide: %s", mainAddr)
	}
	normalized := official
	normalized = strings.ReplaceAll(normalized, " at "+mainAddr, "")
	normalized = strings.ReplaceAll(normalized, " at "+nestedAddr, "")
	normalized = strings.ReplaceAll(normalized, nestedAddr, "<d1.lua:2,4>")
	normalized = strings.ReplaceAll(normalized, mainAddr, "<d1.lua:0,0>")

	got := bytecode.DisassembleString(d1Proto())
	if got != normalized {
		t.Errorf("golua54 disassembly differs from normalized official output:\n--- got ---\n%s\n--- official ---\n%s", got, normalized)
	}
}

// Corpus scripts: each must compile cleanly with the official luac and
// together exercise the opcode families the official compiler emits for
// ordinary code (jumps, numeric/generic for, closures, varargs, tail
// calls, metamethod arithmetic, comparisons, table constructors,
// method calls, <close>).
var disasmCorpus = map[string]string{
	"loops.lua": `
for i = 1, 10 do print(i) end
local t = {1, 2, 3}
for k, v in pairs(t) do print(k, v) end
for k, v in ipairs(t) do print(k, v) end
local i = 0
while i < 3 do i = i + 1 end
repeat i = i + 1 until i > 10
for _, _ in ipairs({}) do goto continue end
::continue::
do
  goto skip
  ::skip::
  local x = 1
  print(x)
end
`,
	"funcs.lua": `
local function f(a, b, ...) return a, b, ... end
local g = function(x)
  return function(y) return x + y end
end
local h = f(1, 2, 3, 4)
print(g(1)(2))
local function tail() return f(1, 2, 3) end
print(tail())
print(select("#", f(1)))
`,
	"oops.lua": `
local noop = function() return 0 end
local mt = setmetatable({}, {
  __add = noop, __sub = noop, __mul = noop, __div = noop,
  __idiv = noop, __mod = noop, __pow = noop, __band = noop,
  __bor = noop, __bxor = noop, __shl = noop, __shr = noop,
  __unm = noop, __len = function() return 0 end,
  __concat = noop, __eq = noop, __lt = noop, __le = noop,
})
local x = mt + mt
local y = mt - mt
local z = mt * 1
local w = mt / 2
local v = mt // 3
local u = mt % 4
local p = mt ^ 5
local b1 = mt & 6
local b2 = mt | 7
local b3 = mt ~ 8
local s1 = mt << 1
local s2 = mt >> 2
local n = -mt
local l = #mt
local c = mt .. "s"
if mt == mt then end
if mt ~= mt then end
if mt < mt then end
if mt <= mt then end
if x == 1 then end
if x < 2 then end
if 3 == x then end
if 3 < x then end
`,
	"tables.lua": `
local t = {1, 2, 3, x = 1, y = 2}
t[1] = 2
t.x = 3
t["y"] = 4
local o = {m = function(self, a) return self, a end}
print(o:m(1))
local s = "abc"
print(#s, s:upper(), ("z"):rep(2))
local big = {}
for i = 1, 300 do big[i] = i end
local ctor = {1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,
21,22,23,24,25,26,27,28,29,30,31,32,33,34,35,36,37,38,39,40,
41,42,43,44,45,46,47,48,49,50,51,52,53,54,55,56,57,58,59,60}
print(t, o, big, ctor)
`,
	"varargs.lua": `
local function v(...) return ... end
local function w(a, ...) return a, ... end
print(v(1, 2, 3))
print(w(1))
local close <close> = setmetatable({}, {__close = function() end})
print(close)
local t = nil
print(t)
`,
	"globals.lua": `
print(_ENV.print)
_ENV.foo = 1
foo = 2
bar = nil
baz = "str"
local a, b = 1, "s"
a, b = b, a
print(a, b)
x = 1 + 2
y = x * 3 - 4 / 2 // 1 % 2 ^ 0
print(x, y)
`,
}

var (
	instrLineRe = regexp.MustCompile(`^\t(\d+)\t(\[\d+\]|\[-\])\t(.*)$`)
	// headerRe/debugHdrRe accept both %p calibers (protoAddrAlt in
	// hostadapt_test.go): glibc's "0x…" lowercase and the MSVC CRT's
	// bare uppercase hex — the official listing renders the host's.
	headerRe     = regexp.MustCompile(`^(main|function) <([^<>]*):(\d+),(\d+)> \((\d+) instructions? at ` + protoAddrAlt + `\)`)
	summaryRe    = regexp.MustCompile(`^\d+\+? params?, \d+ slots?, \d+ upvalues?, \d+ locals?, \d+ constants?, \d+ functions?$`)
	debugHdrRe   = regexp.MustCompile(`^(constants|locals|upvalues) \(\d+\) for ` + protoAddrAlt + `:$`)
	debugConstRe = regexp.MustCompile(`^\t\d+\t[NBFIS]\t.*$`)
	debugLineRe  = regexp.MustCompile(`^\t\d+\t[^\t]*\t\d+\t\d+$`)
)

// officialOpcodeNames is the 83-name mnemonic set built from the
// exported golua54 opcode table (which opcodes_test.go pins against
// lopnames.h).
func officialOpcodeNames() map[string]bool {
	set := make(map[string]bool, bytecode.NumOpcodes)
	for i := 0; i < bytecode.NumOpcodes; i++ {
		set[strings.TrimPrefix(bytecode.OpCode(i).Name(), "OP_")] = true
	}
	return set
}

func TestDisasmFormatParity(t *testing.T) {
	luac := refLuac(t)
	names := officialOpcodeNames()
	events := make(map[string]bool, len(bytecode.EventNames))
	for _, e := range bytecode.EventNames {
		events[e] = true
	}
	dir := t.TempDir()
	for name, src := range disasmCorpus {
		t.Run(name, func(t *testing.T) {
			script := filepath.Join(dir, name)
			if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			// Run inside the temp dir: the official luac dumps to
			// "luac.out" in the CWD even in listing mode (dumping
			// defaults to 1, output to "luac.out", luac.c:35-38) —
			// keeping that artifact out of the package directory.
			cmd := exec.Command(luac, "-l", "-l", script)
			cmd.Dir = dir
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("official luac -l -l failed: %v", err)
			}
			lines := strings.Split(strings.TrimSuffix(normalizeEOL(string(out)), "\n"), "\n")

			eventNames := map[string]bool{}
			inBlock := false
			instrCount, headerCount := 0, -1
			for n, line := range lines {
				switch {
				case line == "":
					inBlock = false
				case headerRe.MatchString(line):
					m := headerRe.FindStringSubmatch(line)
					headerCount, _ = strconv.Atoi(m[5])
					instrCount = 0
					inBlock = true
					if m[1] == "main" && m[3] != "0" {
						t.Errorf("line %d: main chunk with linedefined %s", n+1, m[3])
					}
				case summaryRe.MatchString(line):
					if !inBlock {
						t.Errorf("line %d: summary outside a proto block: %q", n+1, line)
					}
				case debugHdrRe.MatchString(line):
					// Only the "constants" header directly follows the
					// code; locals/upvalues headers come after it.
					if debugHdrRe.FindStringSubmatch(line)[1] == "constants" &&
						instrCount != headerCount {
						t.Errorf("line %d: header says %d instructions, block has %d",
							n+1, headerCount, instrCount)
					}
					inBlock = false
					instrCount, headerCount = 0, -1
				case debugConstRe.MatchString(line):
					// constant line: type char + value (validated shape)
				case debugLineRe.MatchString(line):
					// local/upvalue line: name + two pcs/indices
				default:
					m := instrLineRe.FindStringSubmatch(line)
					if m == nil {
						t.Errorf("line %d: unrecognized output shape: %q", n+1, line)
						continue
					}
					if !inBlock {
						t.Errorf("line %d: instruction outside a proto block", n+1)
					}
					instrCount++
					// pc column must be sequential within the block.
					if pc, _ := strconv.Atoi(m[1]); pc != instrCount {
						t.Errorf("line %d: pc column %d breaks sequence (want %d)", n+1, pc, instrCount)
					}
					field := m[3]
					tab := strings.IndexByte(field, '\t')
					var mnemField string
					if tab < 0 {
						mnemField = field
						field = ""
					} else {
						mnemField, field = field[:tab], field[tab+1:]
					}
					mnem := strings.TrimRight(mnemField, " ")
					if !names[mnem] {
						t.Errorf("line %d: unknown mnemonic %q", n+1, mnem)
					}
					// %-9s padding: shorter mnemonics pad to exactly 9.
					if len(mnem) < 9 && len(mnemField) != 9 {
						t.Errorf("line %d: mnemonic field %q not padded to 9", n+1, mnemField)
					}
					// MMBIN* comments carry TMS event names:
					//   MMBIN   "; <event>"
					//   MMBINI  "; <event>[ flip]"
					//   MMBINK  "; <event> <const>[ flip]"
					// The event is the first field; the rest is the
					// MMBINK constant / the flip flag.
					if strings.HasPrefix(mnem, "MMBIN") {
						semi := strings.Index(field, "; ")
						if semi < 0 {
							t.Errorf("line %d: %s without comment", n+1, mnem)
							continue
						}
						f := strings.Fields(field[semi+len("; "):])
						if len(f) == 0 {
							t.Errorf("line %d: %s empty comment", n+1, mnem)
							continue
						}
						eventNames[f[0]] = true
						if !events[f[0]] {
							t.Errorf("line %d: unknown metamethod event %q (comment %q)", n+1, f[0], field[semi:])
						}
					}
				}
			}
			if headerCount >= 0 {
				t.Errorf("truncated block: header without matching instruction count")
			}
			t.Logf("corpus %s exercised events: %v", name, sortedKeys(eventNames))
		})
	}
}

func sortedKeys(m map[string]bool) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	// insertion-order independent, small set
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}
