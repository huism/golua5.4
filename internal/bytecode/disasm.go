package bytecode

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/huism/golua54/internal/value"
)

// EventNames lists the metamethod event names in official TMS enum
// order (ltm.h:18-44, luaT_eventname in ltm.c:39-47). The MMBIN family
// comments print these names; Phase 5 metamethod dispatch reuses the
// same order.
var EventNames = [...]string{
	"__index", "__newindex",
	"__gc", "__mode", "__len", "__eq",
	"__add", "__sub", "__mul", "__mod", "__pow",
	"__div", "__idiv",
	"__band", "__bor", "__bxor", "__shl", "__shr",
	"__unm", "__bnot", "__lt", "__le",
	"__concat", "__call", "__close",
}

// EventName returns the metamethod name for an event index; out of
// range indices print "?<n>" (the official reads tmname[event] without
// a check — undefined for bad indices; golua54 stays defined).
func EventName(event int) string {
	if event >= 0 && event < len(EventNames) {
		return EventNames[event]
	}
	return "?" + strconv.Itoa(event)
}

// Disassemble writes the full luac -l -l style listing of p and its
// nested protos (depth-first, official PrintFunction order: header,
// code, debug sections, children).
//
// Format parity with the official luac (luac.c PrintCode:334 /
// PrintHeader:668 / PrintDebug:688): mnemonics (lopnames.h), operand
// fields and semantic comments, line info via luaG_getfuncline
// (Proto.LineAt), constant printing (PrintConstant/PrintString), and
// the constants/locals/upvalues debug sections.
//
// Documented deviations (ADR-0007: listings need not be identical,
// mnemonic and operand field names must):
//
//   - Host pointers are not reproducible: the header omits the
//     " at 0x..." address; CLOSURE comments and the debug-section
//     headers use the deterministic identity "<src:linedefined,
//     lastlinedefined>" instead of %p.
//   - The official EXTRAARG reads (code[pc+1] for LOADKX/NEWTABLE/
//     SETLIST) assume compiler-emitted layout; golua54 bounds-checks
//     and reads 0 past the end instead of running off the array.
//   - Constant kinds outside {nil, bool, int, float, string} print
//     "?" (official "?<tag>", "cannot happen" for well-formed protos).
func Disassemble(p *Proto, w io.Writer) error {
	return DisassembleListing(p, w, true)
}

// DisassembleListing writes the listing of p and its nested protos with
// the official full flag (PrintFunction, luac.c:716-723): the debug
// sections (constants/locals/upvalues) print only when full — the plain
// `luac -l` listing carries the headers and code alone.
func DisassembleListing(p *Proto, w io.Writer, full bool) error {
	d := &disassembler{w: w, full: full}
	d.printFunction(p)
	return d.err
}

// DisassembleString returns the full listing as a string (golden tests
// and diagnostics).
func DisassembleString(p *Proto) string {
	var b strings.Builder
	// errors never occur writing to a strings.Builder.
	_ = Disassemble(p, &b)
	return b.String()
}

type disassembler struct {
	w    io.Writer
	err  error
	full bool // official PrintFunction full flag: print the debug sections
}

func (d *disassembler) printf(format string, args ...any) {
	if d.err != nil {
		return
	}
	if _, err := fmt.Fprintf(d.w, format, args...); err != nil {
		d.err = err
	}
}

// printFunction mirrors the official PrintFunction (luac.c:716-723):
// header, code, debug sections (full form only — the plain `luac -l`
// listing stops at the code), children — depth-first in proto order.
func (d *disassembler) printFunction(p *Proto) {
	d.printHeader(p)
	d.printCode(p)
	if d.full {
		d.printDebug(p)
	}
	for _, sub := range p.P {
		d.printFunction(sub)
	}
}

// printHeader mirrors PrintHeader (luac.c:668-687).
func (d *disassembler) printHeader(p *Proto) {
	kind := "function"
	if p.Linedefined == 0 {
		kind = "main"
	}
	d.printf("\n%s <%s:%d,%d> (%d instruction%s)\n",
		kind, displaySource(p.SourceName, p.sourceNil), p.Linedefined, p.Lastlinedefined,
		len(p.Code), plural(len(p.Code)))
	d.printf("%d%s param%s, %d slot%s, %d upvalue%s, ",
		p.NumParams, varargMark(p.IsVararg), plural(p.NumParams),
		p.MaxStacksize, plural(p.MaxStacksize),
		len(p.Upvalues), plural(len(p.Upvalues)))
	d.printf("%d local%s, %d constant%s, %d function%s\n",
		len(p.LocVars), plural(len(p.LocVars)),
		len(p.K), plural(len(p.K)),
		len(p.P), plural(len(p.P)))
}

// displaySource applies the official source display rules (luac.c:670-
// 676): "=?", the official's substitution for a NULL source, has its
// '@'/'=' prefix stripped, binary signature → "(bstring)", anything
// else → "(string)". A NULL source prints "?" (yielding "<?:line,line>"
// in the header); a genuine empty-string source is NOT NULL — it falls
// through to "(string)" exactly like the official, while the other
// renderers show [string ""] for it (db.lua:73).
func displaySource(source string, sourceNil bool) string {
	if sourceNil {
		source = "=?" // the official's NULL substitution (luac.c:670)
	}
	if len(source) > 0 && (source[0] == '@' || source[0] == '=') {
		return source[1:]
	}
	if len(source) > 0 && source[0] == 0x1B { // LUA_SIGNATURE[0]
		return "(bstring)"
	}
	return "(string)"
}

// protoIdentity is the deterministic stand-in for the official %p
// pointer (documented deviation).
func protoIdentity(p *Proto) string {
	return fmt.Sprintf("<%s:%d,%d>", displaySource(p.SourceName, p.sourceNil), p.Linedefined, p.Lastlinedefined)
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func varargMark(isVararg int) string {
	if isVararg != 0 {
		return "+"
	}
	return ""
}

// mnemonic strips the official "OP_" enum prefix (lopnames.h holds the
// bare names: "MOVE", "LOADKX", ...).
func mnemonic(op OpCode) string {
	return strings.TrimPrefix(op.Name(), "OP_")
}

// printCode mirrors PrintCode (luac.c:334-667): one line per
// instruction — 1-based pc, [line] (luaG_getfuncline via LineAt;
// "[-]" when no line), the mnemonic in a 9-column field, operands, and
// the semantic comment.
func (d *disassembler) printCode(p *Proto) {
	for pc, i := range p.Code {
		op := i.Opcode()
		line := p.LineAt(pc)
		d.printf("\t%d\t", pc+1)
		if line > 0 {
			d.printf("[%d]\t", line)
		} else {
			d.printf("[-]\t")
		}
		if int(op) < NumOpcodes {
			d.printf("%-9s\t", mnemonic(op))
			d.printOperands(p, pc, i)
		} else {
			// Malformed opcode word (validator-rejected in real
			// chunks): the official indexes opnames[] out of bounds
			// (undefined); golua54 marks it instead of panicking.
			d.printf("%-9s\t", fmt.Sprintf("??%d", int(op)))
		}
		d.printf("\n")
	}
}

// extraArg reads the Ax of the following instruction (official EXTRAARG
// macro, luac.c:330); 0 past the end (bounds-guarded deviation).
func extraArg(p *Proto, pc int) int {
	if pc+1 < len(p.Code) {
		return p.Code[pc+1].Ax()
	}
	return 0
}

// upvalName mirrors UPVALNAME (luac.c:216): the debug name or "-".
func upvalName(p *Proto, idx int) string {
	if idx >= 0 && idx < len(p.Upvalues) && p.Upvalues[idx].Name != "" {
		return p.Upvalues[idx].Name
	}
	return "-"
}

// printOperands is the official operand switch, case for case.
func (d *disassembler) printOperands(p *Proto, pc int, i Instruction) {
	op := i.Opcode()
	a, b, c := i.A(), i.B(), i.C()
	switch op {
	case OpMove:
		d.printf("%d %d", a, b)
	case OpLoadi, OpLoadf:
		d.printf("%d %d", a, i.SBx())
	case OpLoadk:
		d.printf("%d %d", a, i.Bx())
		// The rendered constant is DATA, not a format string: the official
		// addcomment path appends the quoted text verbatim, so a constant
		// containing '%' must print as-is (CLI-003 probe: a "%d|%x|%%"
		// constant rendered through fmt produced "%!d(MISSING)" garbage).
		d.comment("%s", constantString(p, i.Bx()))
	case OpLoadkx:
		d.printf("%d", a)
		d.comment("%s", constantString(p, extraArg(p, pc)))
	case OpLoadfalse, OpLfalseSkip, OpLoadtrue:
		d.printf("%d", a)
	case OpLoadnil:
		d.printf("%d %d", a, b)
		d.comment("%d out", b+1)
	case OpGetupval, OpSetupval:
		d.printf("%d %d", a, b)
		d.comment("%s", upvalName(p, b))
	case OpGettabup:
		d.printf("%d %d %d", a, b, c)
		d.comment("%s %s", upvalName(p, b), constantString(p, c))
	case OpGettable, OpGeti:
		d.printf("%d %d %d", a, b, c)
	case OpGetfield:
		d.printf("%d %d %d", a, b, c)
		d.comment("%s", constantString(p, c))
	case OpSettabup:
		d.printf("%d %d %d%s", a, b, c, iskSuffix(i))
		if i.K() != 0 {
			d.comment("%s %s %s", upvalName(p, a), constantString(p, b), constantString(p, c))
		} else {
			d.comment("%s %s", upvalName(p, a), constantString(p, b))
		}
	case OpSettable, OpSeti:
		d.printf("%d %d %d%s", a, b, c, iskSuffix(i))
		if i.K() != 0 {
			d.comment("%s", constantString(p, c))
		}
	case OpSetfield:
		d.printf("%d %d %d%s", a, b, c, iskSuffix(i))
		if i.K() != 0 {
			d.comment("%s %s", constantString(p, b), constantString(p, c))
		} else {
			d.comment("%s", constantString(p, b))
		}
	case OpNewtable:
		d.printf("%d %d %d", a, b, c)
		d.comment("%d", c+extraArg(p, pc)*(MaxArgC+1))
	case OpSelf:
		d.printf("%d %d %d%s", a, b, c, iskSuffix(i))
		if i.K() != 0 {
			d.comment("%s", constantString(p, c))
		}
	case OpAddi, OpShri, OpShli:
		d.printf("%d %d %d", a, b, i.SC())
	case OpAddk, OpSubk, OpMulk, OpModk, OpPowk, OpDivk, OpIdivk,
		OpBandk, OpBork, OpBxork:
		d.printf("%d %d %d", a, b, c)
		d.comment("%s", constantString(p, c))
	case OpAdd, OpSub, OpMul, OpMod, OpPow, OpDiv, OpIdiv,
		OpBand, OpBor, OpBxor, OpShl, OpShr:
		d.printf("%d %d %d", a, b, c)
	case OpMmBin:
		d.printf("%d %d %d", a, b, c)
		d.comment("%s", EventName(c))
	case OpMmBinI:
		d.printf("%d %d %d %d", a, i.SB(), c, i.K())
		if i.K() != 0 {
			d.comment("%s flip", EventName(c))
		} else {
			d.comment("%s", EventName(c))
		}
	case OpMmBinK:
		d.printf("%d %d %d %d", a, b, c, i.K())
		if i.K() != 0 {
			d.comment("%s %s flip", EventName(c), constantString(p, b))
		} else {
			d.comment("%s %s", EventName(c), constantString(p, b))
		}
	case OpUnm, OpBnot, OpNot, OpLen, OpConcat:
		d.printf("%d %d", a, b)
	case OpClose, OpTbc:
		d.printf("%d", a)
	case OpJmp:
		sj := i.SJ()
		d.printf("%d", sj)
		d.comment("to %d", sj+pc+2)
	case OpEq, OpLt, OpLe:
		d.printf("%d %d %d", a, b, i.K())
	case OpEqk:
		d.printf("%d %d %d", a, b, i.K())
		d.comment("%s", constantString(p, b))
	case OpEqi, OpLti, OpLei, OpGti, OpGei:
		d.printf("%d %d %d", a, i.SB(), i.K())
	case OpTest:
		d.printf("%d %d", a, i.K())
	case OpTestset:
		d.printf("%d %d %d", a, b, i.K())
	case OpCall:
		d.printf("%d %d %d", a, b, c)
		d.comment("%s %s", inCount(b), outCount(c))
	case OpTailcall:
		d.printf("%d %d %d%s", a, b, c, iskSuffix(i))
		d.comment("%d in", b-1)
	case OpReturn:
		d.printf("%d %d %d%s", a, b, c, iskSuffix(i))
		d.comment("%s", outCount(b))
	case OpReturn0:
		// no operands
	case OpReturn1:
		d.printf("%d", a)
	case OpForloop:
		bx := i.Bx()
		d.printf("%d %d", a, bx)
		d.comment("to %d", pc-bx+2)
	case OpForprep:
		bx := i.Bx()
		d.printf("%d %d", a, bx)
		d.comment("exit to %d", pc+bx+3)
	case OpTforprep:
		bx := i.Bx()
		d.printf("%d %d", a, bx)
		d.comment("to %d", pc+bx+2)
	case OpTforcall:
		d.printf("%d %d", a, c)
	case OpTforloop:
		bx := i.Bx()
		d.printf("%d %d", a, bx)
		d.comment("to %d", pc-bx+2)
	case OpSetlist:
		d.printf("%d %d %d", a, b, c)
		if i.K() != 0 {
			d.comment("%d", c+extraArg(p, pc)*(MaxArgC+1))
		}
	case OpClosure:
		bx := i.Bx()
		d.printf("%d %d", a, bx)
		// Official prints the child proto pointer (%p); the
		// deterministic identity replaces it (documented deviation).
		if bx >= 0 && bx < len(p.P) {
			d.comment("%s", protoIdentity(p.P[bx]))
		} else {
			d.comment("?%d", bx)
		}
	case OpVararg:
		d.printf("%d %d", a, c)
		d.comment("%s", outCount(c))
	case OpVarargprep:
		d.printf("%d", a)
	case OpExtraarg:
		d.printf("%d", i.Ax())
	default:
		// Unreachable: every opcode in [0, NumOpcodes) has a case.
		d.printf("not handled")
	}
}

// comment writes the official COMMENT separator ("\t; ") plus text.
func (d *disassembler) comment(format string, args ...any) {
	d.printf("\t; "+format, args...)
}

func iskSuffix(i Instruction) string {
	if i.K() != 0 {
		return "k"
	}
	return ""
}

// inCount mirrors the official CALL/TAILCALL "N in" / "all in" text.
func inCount(b int) string {
	if b == 0 {
		return "all in"
	}
	return strconv.Itoa(b-1) + " in"
}

func outCount(n int) string {
	if n == 0 {
		return "all out"
	}
	return strconv.Itoa(n-1) + " out"
}

// printDebug mirrors PrintDebug (luac.c:688-715): constants, locals and
// upvalues sections.
func (d *disassembler) printDebug(p *Proto) {
	id := protoIdentity(p)
	d.printf("constants (%d) for %s:\n", len(p.K), id)
	for i, k := range p.K {
		d.printf("\t%d\t%s\t%s\n", i, constType(k), constantString(p, i))
	}
	d.printf("locals (%d) for %s:\n", len(p.LocVars), id)
	for i, lv := range p.LocVars {
		d.printf("\t%d\t%s\t%d\t%d\n", i, lv.Name, lv.StartPc+1, lv.EndPc+1)
	}
	d.printf("upvalues (%d) for %s:\n", len(p.Upvalues), id)
	for i, uv := range p.Upvalues {
		name := uv.Name
		if name == "" {
			name = "-"
		}
		instack := 0
		if uv.InStack {
			instack = 1
		}
		d.printf("\t%d\t%s\t%d\t%d\n", i, name, instack, uv.Idx)
	}
}

// constType mirrors PrintType (luac.c:265-292): N/B/F/I/S.
func constType(k value.Value) string {
	switch k.Kind() {
	case value.KindNil:
		return "N"
	case value.KindBool:
		return "B"
	case value.KindFloat:
		return "F"
	case value.KindInt:
		return "I"
	case value.KindString:
		return "S"
	default:
		return "?" // cannot happen for well-formed constant pools
	}
}

// constantString mirrors PrintConstant (luac.c:294-332): nil/false/
// true, numbers via the official %.14g + ".0" rule (value.
// NumberToString, VAL-002 verified) and plain decimal for integers,
// strings via the PrintString escape rules.
func constantString(p *Proto, idx int) string {
	if idx < 0 || idx >= len(p.K) {
		return "?" + strconv.Itoa(idx)
	}
	k := p.K[idx]
	switch k.Kind() {
	case value.KindNil:
		return "nil"
	case value.KindBool:
		if k.IsTrue() {
			return "true"
		}
		return "false"
	case value.KindInt, value.KindFloat:
		return value.NumberToString(k)
	case value.KindString:
		return printString(k.Str())
	default:
		return "?" // cannot happen for well-formed constant pools
	}
}

// printString mirrors PrintString (luac.c:220-263): the official escape
// set, printable ASCII verbatim, every other byte as \%03d.
func printString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\a':
			b.WriteString(`\a`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\v':
			b.WriteString(`\v`)
		default:
			if c >= 0x20 && c <= 0x7E { // C locale isprint
				b.WriteByte(c)
			} else {
				fmt.Fprintf(&b, "\\%03d", c)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
