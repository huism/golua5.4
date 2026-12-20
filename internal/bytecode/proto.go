package bytecode

import (
	"sort"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// AbslineInfoSentinel marks a lineinfo entry as "absolute line info at
// this instruction" (official ABSLINEINFO = -0x80, ldebug.h:27). The
// compiler stores it where the line delta does not fit in a byte and at
// the periodic MAXIWTHABS (128, ldebug.h:35) anchor points that make line
// lookup fast (lobject.h:532-541 comment).
const AbslineInfoSentinel int8 = -0x80

// Upvaldesc describes one upvalue of a prototype (official Upvaldesc,
// lobject.h:513-518).
type Upvaldesc struct {
	Name    string // debug name (official TString *name)
	InStack bool   // official lu_byte instack: captured from an enclosing frame's register
	Idx     int    // official lu_byte idx: register index (InStack) or upvalue index in the enclosing proto
	Kind    int    // official lu_byte kind: variable kind for debug info (CMP-006 fills the values)
}

// LocVar describes one local variable's debug scope (official LocVar,
// lobject.h:525-529).
type LocVar struct {
	Name    string // official TString *varname
	StartPc int    // first pc where the variable is active
	EndPc   int    // first pc where the variable is dead
}

// AbsLineInfo associates an absolute source line with an instruction
// (official AbsLineInfo, lobject.h:542-545).
type AbsLineInfo struct {
	Pc   int
	Line int
}

// Proto is the official Prototype (lobject.h:550-573): one compiled
// function body. Go-ized representation: the official size fields are
// slice lengths, the constant TValue array is []value.Value, and the
// source TString is a Go string keeping the official naming convention
// ('@' file name, '=' chunk name, or plain string — runtime.chunkID
// processes the prefix exactly as luaO_chunkid does).
//
// A Proto is immutable once emitted by the compiler; the VM reads it
// concurrently-safe per frame state but never mutates it.
type Proto struct {
	NumParams    int // official lu_byte numparams: number of fixed (named) parameters
	IsVararg     int // official lu_byte is_vararg: 1 when (...) is used (lparser.c:955), else 0
	MaxStacksize int // official lu_byte maxstacksize: registers the function needs

	Code     []Instruction // official Instruction *code
	K        []value.Value // official TValue *k: constants
	P        []*Proto      // official Proto **p: functions defined inside
	Upvalues []Upvaldesc   // official Upvaldesc *upvalues

	LineInfo    []int8        // official ls_byte *lineinfo: per-instruction line deltas
	AbsLineInfo []AbsLineInfo // official AbsLineInfo *abslineinfo: sorted anchors
	LocVars     []LocVar      // official LocVar *locvars

	Linedefined     int // official int linedefined
	Lastlinedefined int // official int lastlinedefined

	// SourceName is the official Proto->source (raw chunk name before
	// chunkid formatting). Exposed under a different name because the
	// runtime.ProtoInfo interface requires the Source() method.
	SourceName string

	// sourceNil mirrors the official p->source == NULL (a TString* the
	// renderers substitute for (funcinfo "=?" ldebug.c:269-276, addinfo
	// bare "?" ldebug.c:828-829, PrintHeader "=?" luac.c:670). It is NOT the
	// empty-string source — "" is a valid (interned) TString the official
	// renders as [string ""] (lobject.c luaO_chunkid's string arm with
	// srclen 0; probe dbprobe2 case 5: short_src and the error decoration
	// both carry the empty rendering, db.lua:73). NULL arises only from a
	// stripped dump's top-level chunk (lundump.c:259-261/330) and
	// inherits to its nested protos. Unexported: the compiler never
	// produces a nil source (every chunk carries its chunkname TString),
	// only the bytecode loader sets it.
	sourceNil bool
}

// Source implements runtime.ProtoInfo (internal/runtime/function.go):
// the official Proto->source, raw before chunkid formatting.
func (p *Proto) Source() string { return p.SourceName }

// SourceNil implements runtime.ProtoInfo: whether the proto carries no
// source at all (the official p->source == NULL). Distinct from an
// empty-string source (Source() == "" with SourceNil() false), which
// renders as [string ""] everywhere the official does.
func (p *Proto) SourceNil() bool { return p.sourceNil }

// LineAt implements runtime.ProtoInfo: the source line of instruction
// pc (official luaG_getfuncline, ldebug.c:86-98). Returns -1 when the
// prototype carries no line info (official lineinfo == NULL) or when pc
// is out of range — the runtime treats any line <= 0 as "no decoration"
// (luaL_where currentline > 0 rule), matching the official stripped
// chunks.
//
// Safety note: the official release build adds the raw delta at anchor
// positions mid-walk (the lua_assert is compiled out); golua54 skips
// sentinel entries instead of producing garbage. Well-formed protos
// (compiler output; validator-rejected chunks) never hit this path.
// The official walk `while (basepc++ < pc) baseline += lineinfo[basepc]`
// accumulates lineinfo[basePc+1 .. pc] inclusive of pc itself
// (lineinfo[i] is the delta from instruction i-1 to i; lineinfo[0] from
// linedefined).
func (p *Proto) LineAt(pc int) int {
	if len(p.LineInfo) == 0 {
		return -1 // official: no debug information
	}
	if pc < 0 || pc >= len(p.Code) {
		return -1 // out of range: no decoration
	}
	basePc, baseline := p.getBaseline(pc)
	for basePc++; basePc <= pc && basePc < len(p.LineInfo); basePc++ {
		d := p.LineInfo[basePc]
		if d == AbslineInfoSentinel {
			continue // defensive; unreachable for well-formed protos
		}
		baseline += int(d)
	}
	return baseline
}

// getBaseline mirrors the official getbaseline (ldebug.c:63-78): the
// line and pc of the last anchor with Pc <= pc, or (−1, Linedefined)
// when there is no anchor at or before pc. The official estimate
// (i = pc/MAXIWTHABS - 1, then a forward walk) is an optimization that
// relies on compiler-placed anchor density; anchors are sorted by pc,
// so binary search computes the identical result (the official
// AbsLineInfo comment at lobject.h:537-540 itself notes binary search
// is valid on the absolute-line array).
func (p *Proto) getBaseline(pc int) (basePc, baseline int) {
	if len(p.AbsLineInfo) == 0 || pc < p.AbsLineInfo[0].Pc {
		return -1, p.Linedefined
	}
	i := sort.Search(len(p.AbsLineInfo), func(i int) bool {
		return p.AbsLineInfo[i].Pc > pc
	}) - 1
	return p.AbsLineInfo[i].Pc, p.AbsLineInfo[i].Line
}

// --- runtime.ProtoInfo debug view (STD-009: the hook machinery and the
// debug library's introspection read these; Source/LineAt above serve the
// error decoration since Phase 4) ---

// SizeCode implements runtime.ProtoInfo: the official p->sizecode
// (luaG_traceexec's oldpc-validity bound, ldebug.c:954).
func (p *Proto) SizeCode() int { return len(p.Code) }

// ParamCount implements runtime.ProtoInfo: the official p->numparams —
// the call hook's ntransfer (ldo.c:402) and rethook's vararg correction
// (ldo.c:418-421).
func (p *Proto) ParamCount() int { return p.NumParams }

// HasVararg implements runtime.ProtoInfo: the official p->is_vararg
// (lobject.h:553: lu_byte, 0/1).
func (p *Proto) HasVararg() bool { return p.IsVararg != 0 }

// NumUpvalues implements runtime.ProtoInfo: the official p->sizeupvalues
// (len of the upvalue descriptor array).
func (p *Proto) NumUpvalues() int { return len(p.Upvalues) }

// UpvalueName implements runtime.ProtoInfo: p->upvalues[n-1].Name
// (1-based). Out-of-range n returns "" — the debug library range-checks
// before calling (aux_upvalue, lapi.c), so the arm is defensive only.
func (p *Proto) UpvalueName(n int) string {
	if n < 1 || n > len(p.Upvalues) {
		return ""
	}
	return p.Upvalues[n-1].Name
}

// FirstLineDefined implements runtime.ProtoInfo: p->linedefined (0 marks a
// main chunk — funcinfo, called by auxgetinfo's 'S' arm (ldebug.c:337-
// 340), maps linedefined == 0 to what "main", ldebug.c:279).
func (p *Proto) FirstLineDefined() int { return p.Linedefined }

// LastLineDefined implements runtime.ProtoInfo: p->lastlinedefined.
func (p *Proto) LastLineDefined() int { return p.Lastlinedefined }

// LocalVars implements runtime.ProtoInfo: a copy of the local-variable
// debug table (official f->locvars) in the runtime-side shape
// (luaF_getlocalname scans it, lfunc.c:283-294). The method name differs
// from the official field because Proto's LocVars field occupies it. The
// copy keeps the immutable-proto contract (proto.go package comment) —
// callers cannot write back into the compiler's table.
func (p *Proto) LocalVars() []runtime.LocVarInfo {
	out := make([]runtime.LocVarInfo, len(p.LocVars))
	for i, lv := range p.LocVars {
		out[i] = runtime.LocVarInfo{Name: lv.Name, StartPc: lv.StartPc, EndPc: lv.EndPc}
	}
	return out
}
