package runtime

import (
	"golua54/internal/value"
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
}

// ProtoInfo is the debug-info view of a Prototype that the runtime needs
// for official error decoration (luaG_addinfo, ldebug.c:823: "src:line: "
// from the prototype's source and the current instruction's line).
// *bytecode.Proto implements it from Phase 4; keeping the interface here
// preserves the dependency direction runtime -> {value,table,gc,memory}.
type ProtoInfo interface {
	// Source returns the chunk source name (official Proto->source, raw
	// before chunkid formatting).
	Source() string
	// LineAt returns the source line of instruction index pc (official
	// getlinetable; -1 when unknown).
	LineAt(pc int) int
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
// open upvalues dereference their stack slot (official upval->v lives in
// the stack, ADR-0005), closed upvalues return the stored value. Exported
// for the VM (VM-002); the open/closed distinction itself is filled by the
// Phase 5 upvalue machinery — Phase 4 closures carry closed upvalues only.
func (L *State) UpvalueValue(uv *Upvalue) value.Value {
	if uv.StackIdx != slotNone {
		return L.Get(uv.StackIdx)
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
