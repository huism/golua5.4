package runtime

import (
	"github.com/huism/golua54/internal/gc"
	"github.com/huism/golua54/internal/value"
)

// Function is a callable object — the Go analog of the official closure
// family (lobject.h): a C closure (CClosure), a light C function (the
// VLCF tag), or a Lua closure (LClosure). Exactly one of Native/Closure
// is set; the value wraps a *Function as the payload of a KindFunction
// object (value.NewRefObject), so reference identity is the pointer —
// the ADR-0002 one-object-per-Lua-object rule.
type Function struct {
	// Native is the Go function to run (official CClosure.f / VLCF value).
	// Results are pushed on the stack; nres counts them; a non-nil error
	// aborts the call with the Lua error value it carries (ADR-0008
	// explicit propagation replaces the official longjmp channel).
	Native NativeFunc

	// Closure is the Lua function state (official LClosure: prototype +
	// upvalues). Set from Phase 4/5 onward; Phase 3 never creates one, so
	// a Call on a Closure-valued function reports the unimplemented
	// boundary rather than faking success (CLAUDE.md §6).
	Closure *Closure

	// Upvals is the C-closure upvalue array — the official CClosure
	// .upvalue[] (lobject.h): PLAIN values, NOT shared UpVal boxes.
	// debug.setupvalue replaces the slot in place (no reference semantics
	// through the closure); the official math random family carries the
	// shared RanState userdata across the random/randomseed closures
	// (lmathlib.c setrandfunc: lua_newuserdatauv + luaL_setfuncs n=1 —
	// KI-030 closure, 2026-12-18). nil = the native carries no upvalues
	// (the common case — every other native). The GC traverses the slots
	// like the official traverseCclosure (lgc.c:599-604).
	Upvals []value.Value

	// upvalIDs caches the lightuserdata tokens State.UpvalueID mints for
	// the Upvals slots. The official lua_upvalueid returns the slot
	// address &f->upvalue[n-1] (lapi.c:1438-1441) — stable per closure;
	// golua54 mints ONE LightUserData object per slot so repeated calls
	// compare EQUAL (value.Equal is pointer identity for reference kinds).
	// Like the Upvalue idObj token it is never chained into the Lua-layer
	// GC (Go reachability via the cache suffices).
	upvalIDs []value.Value
}

// NativeFunc is a Go function callable from the runtime (the official
// lua_CFunction shape, lapi.c): on entry the frame's function slot holds
// the Function value and the arguments sit above it up to Top; results are
// pushed on the stack (L.Push) and counted in nres. The call machinery
// moves the results down to the function slot (luaD_poscall/moveresults)
// when the call returns.
//
// err != nil aborts the call: the *Error's value becomes the Lua error
// object at the enclosing protection boundary. A Go panic inside a native
// function is caught at the boundary and converted to a Lua error
// (ADR-0008 native-panic rule) — it never crosses into the host.
type NativeFunc func(L *State) (nres int, err error)

// Closure is a Lua function (Phase 4/5): prototype plus upvalue chain
// (official LClosure). The runtime only needs the debug-info view of the
// prototype for error decoration (luaG_addinfo); the full prototype type
// lives in internal/bytecode and is wired by the VM without adding a
// runtime -> bytecode dependency (docs/architecture/overview.md §2).
type Closure struct {
	Proto    ProtoInfo
	Upvalues []*Upvalue
}

// Upvalue is a captured variable slot (official UpVal; open/closed
// distinction per ADR-0005/ADR-0002). The lifecycle machinery (creation,
// identity reuse, closing) lives in upvalue.go (VM-003); the to-be-closed
// bookkeeping (official tbclist, lfunc.c:150+) lives in tbc.go (VM-008) as
// an index list — the official delta-field union overlay is a C artifact.
type Upvalue struct {
	// Value is the closed value; open upvalues reference stack slots
	// (index) instead — the value field stays nil until CloseUpvalues
	// moves it out of the slot (upvalue.go).
	Value value.Value
	// StackIdx is the referenced stack slot for open upvalues (slotNone
	// when closed).
	StackIdx int
	// Owner is the thread whose stack holds an open upvalue's slot — the
	// official UpVal's v pointer targets the OWNING thread's stack
	// (lstate.h UpVal union: an open upval's v lives in the stack of the
	// thread that captured the local), so reads and writes follow the
	// owner no matter which thread runs the closure. A coroutine body
	// therefore sees the capturing frame's live locals through the same
	// UpVal (probe x10; the pre-COR-006 slot-index-only form dereferenced
	// the READING thread's stack and saw garbage across threads). Nil when
	// closed: the value lives in Value.
	Owner *State

	// GC is the object header (GC-001): upvalues are chain objects with
	// official LUA_VUPVAL parity — the official chains every UpVal from
	// birth (newupval, lfunc.c:64-80) and the collector treats them as
	// first-class (reallymarkobject's UPVAL arm, lgc.c:313-320: open upvals
	// stay gray and their CONTENT is marked; closed upvals go black and
	// their value is marked here). Chaining happens at FindUpvalue (the
	// State method that creates open upvalues); NewClosedUpvalue is a pure
	// constructor, so closures built by the harness/tests carry unchained
	// upvalues that the collector's lazy net registers on first sight
	// (registered deviation, docs/TASKS.md GC-001).
	GC gc.Header

	// idObj caches the lightuserdata identity token that debug.upvalueid
	// hands back (STD-009): the official lua_upvalueid returns the UpVal
	// POINTER as a lightuserdata (lapi.c:1432-1452), and the identity
	// contract (official suite closure.lua:253-259 — two closures sharing an
	// upvalue yield EQUAL tokens, distinct upvalues distinct tokens) needs a
	// stable token per *Upvalue. Created lazily on first request
	// (State.UpvalueID); the token is never chained into the Lua-layer GC
	// (LightUserData's no-trace contract), so reclamation rides the Go GC
	// through this owning Upvalue. The zero Value is nil — IsNil() is the
	// "not yet created" check.
	idObj value.Value
}

// GCProto is the GC-facing view of a prototype (GC-001). The runtime cannot
// import internal/bytecode (bytecode -> runtime is the allowed direction;
// see the ProtoInfo comment), so the collector reaches a prototype's
// constant table and nested prototypes through this interface, which
// *bytecode.Proto implements (lobject.h Proto's k[]/p[] arms of
// traverseproto, lgc.c:570-590: the literals and nested protos are marked;
// the proto object itself is NOT chained in GC-001 — registered deviation,
// its bytes stay unaccounted and reclamation falls to the Go GC).
type GCProto interface {
	// GCLiterals returns the prototype's constant table (official k[]).
	GCLiterals() []value.Value
	// GCChildProtos returns the nested prototypes (official p[]).
	GCChildProtos() []ProtoInfo
}

// LocVarInfo is the runtime-side view of a prototype's local-variable
// debug entry (official LocVar, lobject.h:525-529). The runtime cannot
// reference bytecode.LocVar (the dependency direction), so ProtoInfo's
// LocVars hands back this shape. Name "" stands for the official NULL
// varname.
type LocVarInfo struct {
	Name    string // official LocVar.varname
	StartPc int    // official startpc: first pc where the variable is active
	EndPc   int    // official endpc: first pc where the variable is dead
}

// ProtoInfo is the debug-info view of a Prototype that the runtime needs
// for official error decoration (luaG_addinfo, ldebug.c:823: "src:line: "
// from the prototype's source and the current instruction's line) and,
// since STD-009, for the debug hook machinery (luaD_hookcall's ntransfer,
// rethook's vararg correction, luaG_traceexec's line tracking) and the
// debug library's introspection (auxgetinfo, luaG_findlocal).
// *bytecode.Proto implements it from Phase 4; keeping the interface here
// preserves the dependency direction runtime -> {value,table,gc,memory}.
type ProtoInfo interface {
	// Source returns the chunk source name (official Proto->source, raw
	// before chunkid formatting).
	Source() string
	// SourceNil reports whether the proto carries no source at all (the
	// official p->source == NULL — a stripped dump's top-level chunk,
	// lundump.c:259-261/330, inherited by its nested protos). The
	// renderers substitute "=?" for it (ldebug.c:273-276, ldebug.c:827-
	// 828, luac.c:670); an empty-string source is NOT nil — it renders
	// as [string ""] (lobject.c luaO_chunkid, probe dbprobe2 case 5).
	SourceNil() bool
	// LineAt returns the source line of instruction index pc (official
	// getlinetable; -1 when unknown).
	LineAt(pc int) int
	// SizeCode returns the code-array size (official p->sizecode): the
	// oldpc-validity bound of luaG_traceexec (ldebug.c:955).
	SizeCode() int
	// ParamCount returns the fixed-parameter count (official p->numparams):
	// the call hook's ntransfer (ldo.c:404) and the return hook's vararg
	// correction (ldo.c:418-421).
	ParamCount() int
	// HasVararg reports the official p->is_vararg: vararg functions defer
	// the call hook to OP_VARARGPREP (ldebug.c:907-908) and the return hook
	// corrects the virtual func slot (ldo.c:418-421).
	HasVararg() bool
	// NumUpvalues returns the captured-upvalue count (official
	// p->sizeupvalues; debug.getinfo 'u', auxgetinfo ldebug.c:352-357).
	NumUpvalues() int
	// UpvalueName returns the debug name of upvalue n (1-based; official
	// p->upvalues[n-1].name, "" for a NULL name — the Lua-closure arm of
	// aux_upvalue (lapi.c) renders NULL as "(no name)").
	UpvalueName(n int) string
	// FirstLineDefined returns the line the function body starts at
	// (official p->linedefined; 0 marks a main chunk — auxgetinfo 'S' maps
	// it to what = "main" vs "Lua", ldebug.c:340-343).
	FirstLineDefined() int
	// LastLineDefined returns the function body's last line (official
	// p->lastlinedefined; auxgetinfo 'S').
	LastLineDefined() int
	// LocalVars returns the local-variable debug table (official
	// f->locvars — the method name differs from the official field only
	// because bytecode.Proto's LocVars field occupies it):
	// luaF_getlocalname (lfunc.c:283-294) scans it for debug.getlocal.
	LocalVars() []LocVarInfo
}

// WrapFunction wraps f as a Lua function value (reference identity: the
// same *Function yields equal values, value.Equal compares payloads by
// pointer for reference kinds).
func WrapFunction(f *Function) value.Value {
	return value.Ref(value.NewRefObject(value.KindFunction, f))
}

// AsFunction extracts the callable from a function value; ok is false for
// non-function values or values whose payload is not a *Function.
func AsFunction(v value.Value) (f *Function, ok bool) {
	if v.Kind() != value.KindFunction || v.Object() == nil {
		return nil, false
	}
	f, ok = v.Object().Payload.(*Function)
	return f, ok
}

// UpvalueValue returns the value an upvalue currently refers to — the
// official 'cl->upvals[b]->v.p' read (lvm.c:1257-1324 GETTABUP/SETTABUP):
// open upvalues dereference their stack slot on the OWNING thread
// (uv.Owner — the official up->v points into the owner's stack, so the
// reading thread may differ: a coroutine body reading a main-thread
// capture, probe x10/p06), closed upvalues return the stored value.
// Exported for the VM (VM-002). L is unused on the open path (the read is
// thread-independent, mirroring the pointer chase) and reserved for the
// Phase 7 write barrier's state context.
func (L *State) UpvalueValue(uv *Upvalue) value.Value {
	if uv.StackIdx != slotNone {
		return uv.Owner.Get(uv.StackIdx)
	}
	return uv.Value
}

// NewClosedUpvalue builds a closed upvalue (official UpVal holding its
// value directly — lstate.h UpVal union). Exported for the VM and its
// tests (VM-002): slotNone is package-private, so callers outside the
// runtime cannot construct the closed shape otherwise. The capture
// machinery (open upvalues, CLOSURE wiring) lands with Phase 5.
func NewClosedUpvalue(v value.Value) *Upvalue {
	return &Upvalue{Value: v, StackIdx: slotNone}
}
