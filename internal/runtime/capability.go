package runtime

// Capability trimming (SEC-003, ADR-0010's capability surface): the
// restricted-mode policy that trims the host-facing library surface —
// whole libraries (io/os/debug/package), individual functions, filesystem
// path access (the jail), process spawning (disabled by default under the
// surface), and environment reads.
//
// The policy is a GROUP property, like the budget cell: installed on the
// main thread before any user code runs (ApplyCapabilities) and inherited
// by every coroutine through newState — a coroutine runs under its
// creator's policy exactly. The policy is IMMUTABLE after installation
// (the same contract as the configured ceilings: no seam mutates it
// afterwards, so group sharing needs no synchronization).
//
// Default compatibility mode pays nothing: L.caps stays nil and every
// gate below is a single nil check (ADR-0010's near-zero-overhead
// discipline — SEC-001 pattern).
//
// Enforcement placement (registered in docs/compatibility/security.md):
//   - whole-library and per-function trims are SURFACE trims — the library
//     constructors consult TrimFunc/TrimLib at table build and install
//     raising stubs (TrimmedFuncValue/TrimmedLibValue), so a trimmed
//     name either is absent (whole library: the global never carries the
//     real table) or raises the registered message on access;
//   - the path jail is an ARGUMENT trim — CheckPath gates the path-taking
//     natives at call time (io.open, io.lines, os.remove, os.rename,
//     loadfile, dofile, require's file arm), because the path is a runtime
//     argument the surface trim cannot see.
//
// Error channel: every gate raises through raiseInterrupt — the typed
// *CapabilityError rides the Go cause channel (errors.As reaches kind and
// name) and the Lua-visible message follows the official decoration
// split: the caller Lua frame's line decorates from a native C frame
// (the luaL_where(L, 1) caliber), frame-less states stay bare (the
// stdlib budget-test geometry).

import (
	"path/filepath"
	"strings"

	"github.com/huism/golua54/internal/value"
)

// CapabilityKind classifies a *CapabilityError — the registered message
// families of the capability surface (docs/compatibility/security.md).
type CapabilityKind int

const (
	// CapabilityFunc: the named function is explicitly disabled
	// (Capabilities.DisabledFuncs, e.g. "debug.getregistry").
	CapabilityFunc CapabilityKind = iota
	// CapabilityLib: the whole library is disabled (Capabilities.
	// DisabledLibs — "io", "os", "debug", "package").
	CapabilityLib
	// CapabilityProcess: process spawning is off under the capability
	// surface (os.execute / io.popen — disabled by default per ADR-0010;
	// AllowProcessSpawn opts in).
	CapabilityProcess
	// CapabilityEnv: environment reads are disabled (os.getenv under
	// DisableEnvRead).
	CapabilityEnv
	// CapabilityPath: the path falls outside every jail root
	// (Capabilities.FileRoots). The fixed message carries no path —
	// the host logs its own requests if it needs the argument.
	CapabilityPath
)

// capability messages (the registry — golua54's own; the official has no
// capability machinery to mirror). Registered in
// docs/compatibility/security.md.
const (
	capabilityMsgPrefix = "capability disabled: "
	pathMsg             = "file access outside capability roots"
)

// CapabilityError is the typed error a capability gate raises (ADR-0008's
// cause channel): errors.As reaches the Kind, and Name carries the
// qualified function ("io.open"), the library ("io"), or the empty string
// for the path family.
type CapabilityError struct {
	Kind CapabilityKind
	Name string
}

func (e *CapabilityError) Error() string {
	if e.Kind == CapabilityPath {
		return pathMsg
	}
	return capabilityMsgPrefix + e.Name
}

// Capabilities is the runtime-side policy input (the lua package's public
// Capabilities maps onto it after option-surface validation): the trim
// lists, the process/env posture, and the jail roots. FileRoots arrive
// ABSOLUTE (the option surface resolves them; ApplyCapabilities cleans).
type Capabilities struct {
	DisabledLibs      []string // "io", "os", "debug", "package"
	DisabledFuncs     []string // qualified "<lib>.<fn>" ("_G.dofile" for base)
	AllowProcessSpawn bool     // opt-in os.execute/io.popen (default off)
	DisableEnvRead    bool     // opt-out os.getenv reads
	FileRoots         []string // resolved absolute jail roots; empty = no jail
}

// capabilityPolicy is the installed, immutable policy. A nil *State.caps
// means the default compatibility mode — every gate short-circuits.
type capabilityPolicy struct {
	disabledLibs      map[string]bool
	disabledFuncs     map[string]bool
	allowProcessSpawn bool
	disableEnvRead    bool
	fileRoots         []string // cleaned absolute roots
}

// ApplyCapabilities installs the capability-trimming policy on the state
// (the SEC-003 sibling of ApplyLimits: called on the main thread before
// any user code; coroutines inherit through newState). The zero Capabilities
// activates the surface with the ADR's default posture: process spawning
// DISABLED, environment reads allowed, no jail, no trims.
func (L *State) ApplyCapabilities(c Capabilities) {
	p := &capabilityPolicy{
		allowProcessSpawn: c.AllowProcessSpawn,
		disableEnvRead:    c.DisableEnvRead,
	}
	if len(c.DisabledLibs) > 0 {
		p.disabledLibs = make(map[string]bool, len(c.DisabledLibs))
		for _, lib := range c.DisabledLibs {
			p.disabledLibs[lib] = true
		}
	}
	if len(c.DisabledFuncs) > 0 {
		p.disabledFuncs = make(map[string]bool, len(c.DisabledFuncs))
		for _, fn := range c.DisabledFuncs {
			p.disabledFuncs[fn] = true
		}
	}
	for _, root := range c.FileRoots {
		if root == "" {
			continue // the option surface rejects empties; defensive skip
		}
		p.fileRoots = append(p.fileRoots, filepath.Clean(root))
	}
	L.caps = p
}

// TrimLib reports whether a whole library is disabled — the OpenLibs
// surface decision (stub table instead of the real library; an explicit
// open request for a disabled library is a host error).
func (L *State) TrimLib(name string) bool {
	return L.caps != nil && L.caps.disabledLibs[name]
}

// TrimFunc reports whether the named function of the named library is
// trimmed — the library constructors' build-time decision. Resolution
// order (the message kind follows it): explicit function disable, whole
// library, process-spawn default, env-read disable.
func (L *State) TrimFunc(lib, name string) bool {
	p := L.caps
	if p == nil {
		return false
	}
	return p.trimmed(lib, name) != nil
}

// trimmed resolves the policy decision for one function: nil when allowed,
// the CapabilityError when trimmed. The single resolution point keeps
// TrimFunc (bool) and raiseTrimmed (message) in lockstep.
func (p *capabilityPolicy) trimmed(lib, name string) *CapabilityError {
	key := lib + "." + name
	if p.disabledFuncs[key] {
		return &CapabilityError{Kind: CapabilityFunc, Name: key}
	}
	if p.disabledLibs[lib] {
		return &CapabilityError{Kind: CapabilityLib, Name: lib}
	}
	// The ADR's default posture under the capability surface: process
	// spawning off, environment reads on (DisableEnvRead opts out).
	if !p.allowProcessSpawn && (key == "os.execute" || key == "io.popen") {
		return &CapabilityError{Kind: CapabilityProcess, Name: key}
	}
	if p.disableEnvRead && key == "os.getenv" {
		return &CapabilityError{Kind: CapabilityEnv, Name: key}
	}
	return nil
}

// CheckFunc raises the resolved capability error when (lib, name) is
// trimmed — the native-wiring gate for the call-time families (the base
// FS entries loadfile/dofile consult it for their per-function trims;
// the path natives gate their arguments through CheckPath). nil when the
// policy is inactive or the name is allowed.
func (L *State) CheckFunc(lib, name string) error {
	if p := L.caps; p != nil {
		if capErr := p.trimmed(lib, name); capErr != nil {
			return L.raiseInterrupt(capErr)
		}
	}
	return nil
}

// raiseTrimmed raises the resolved capability error for (lib, name)
// through the official decoration split (raiseInterrupt: the caller Lua
// frame's line decorates from the native C frame; frame-less stays bare).
func (L *State) raiseTrimmed(lib, name string) error {
	capErr := L.caps.trimmed(lib, name)
	if capErr == nil {
		// Not trimmed: the stub was installed for a policy that no longer
		// holds — impossible under the immutability contract, but the
		// fail-safe is the official-shaped nil call, never a silent pass.
		return L.Raise(L.NewString("attempt to call a nil value")) // GC-010
	}
	return L.raiseInterrupt(capErr)
}

// TrimmedFuncValue builds the raising stub for one trimmed function — the
// library constructors install it in place of the real native when
// TrimFunc says the name is trimmed (the function stays visible in the
// table shape; every call raises the registered message).
func TrimmedFuncValue(lib, name string) value.Value {
	return WrapFunction(&Function{Native: func(L *State) (int, error) {
		return 0, L.raiseTrimmed(lib, name)
	}})
}

// TrimmedLibValue builds the raising __index body for a disabled
// library's stub table — OpenLibs installs the stub as the library global
// (the table shape mirrors the official: a table whose every field access
// raises "capability disabled: <lib>"; calling the table itself stays the
// official's "attempt to call a table value").
func TrimmedLibValue(lib string) value.Value {
	return WrapFunction(&Function{Native: func(L *State) (int, error) {
		return 0, L.raiseInterrupt(&CapabilityError{Kind: CapabilityLib, Name: lib})
	}})
}

// CheckPath gates a filesystem path argument against the jail roots — the
// argument-trim family (registered exemptions: io.tmpfile/os.tmpname
// create OS-managed temp objects with no host path exposure; the loadfile/
// dofile stdin arm reads the host-provided stream, not a path).
//
// Semantics: inactive policy or empty roots = no jail (nil). Otherwise
// the path resolves against the process cwd (filepath.Abs — the official
// paths are cwd-relative) and must be the root itself or sit under one
// (Clean + separator-boundary prefix; the root directory itself is
// inside). An unresolvable path fails CLOSED (the jail rejects rather
// than passes an uncheckable path). The comparison is byte-exact — the
// registered Windows caveat (case-insensitive filesystems can bypass;
// strict isolation means process level, per ADR-0010's boundary).
func (L *State) CheckPath(path string) error {
	p := L.caps
	if p == nil || len(p.fileRoots) == 0 {
		return nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = "" // fail closed below
	} else {
		abs = filepath.Clean(abs)
		for _, root := range p.fileRoots {
			if abs == root || strings.HasPrefix(abs, root+string(filepath.Separator)) {
				return nil
			}
		}
	}
	return L.raiseInterrupt(&CapabilityError{Kind: CapabilityPath})
}
