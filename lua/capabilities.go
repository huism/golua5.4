package lua

// Capabilities configures the capability-trimming policy of a State
// (SEC-003, ADR-0010's capability surface). Like Limits, it installs at
// NewState before any user code runs; the option's PRESENCE activates the
// surface — the zero value is the ADR's default posture under it: process
// spawning (os.execute/io.popen) DISABLED, environment reads allowed, no
// path jail, no library/function trims.
//
// Trims are surface enforcement: a disabled library's global becomes a
// stub table whose every field access raises "capability disabled: <lib>"
// (the table shape mirrors the official — calling the stub itself stays
// the official's "attempt to call a table value"); a disabled function
// stays visible in its library table but raises "capability disabled:
// <lib>.<fn>" on every call. The path jail is argument enforcement: the
// path-taking natives (io.open, io.lines, os.remove, os.rename, loadfile,
// dofile, require's file arm) reject paths outside the roots with
// "file access outside capability roots". Every message is golua54's own
// (the official has no capability machinery); the registry lives in
// docs/compatibility/security.md.
//
// Boundary (ADR-0010, registered): these are in-process policy trims,
// not isolation. Disabling libraries is NOT a complete sandbox — the
// remaining surface (base functions, coroutines, Go natives, the host
// API) stays exactly as the host opened it, and strict isolation means a
// separate process plus OS-level protection. Registered exemptions:
// io.tmpfile/os.tmpname create OS-managed temp objects (no host path
// exposure; trim them per-function if the host wants), the loadfile/dofile
// stdin arm reads the host-provided stream (not a path), and require's
// module resolution is governed by the package library trim (the jail
// gates its file arm's resolved path).
//
// The policy is immutable after installation and group-shared: coroutines
// run under their creator's policy (the same caliber as the budgets).
type Capabilities struct {
	// DisabledLibs names whole libraries that stay closed: entries from
	// "io", "os", "debug", "package" only (the ADR's trimmable set — the
	// core libraries _G/string/table/math/coroutine/utf8 stay open; the
	// language core is not trimmable wholesale). A disabled library's
	// global becomes the raising stub table; an explicit OpenLibs request
	// for it is a host error (the Go-level message names the library).
	// nil/empty = none disabled. Unknown entries panic at NewState.
	DisabledLibs []string

	// DisabledFuncs names individual library functions, qualified
	// "<lib>.<fn>" — lib from the trimmable enforcement set (io, os,
	// debug, package, plus "_G" for the base functions: "_G.dofile",
	// "_G.loadfile"; the core libraries stay untrimmable and their names
	// panic here rather than install an inert entry). A disabled
	// function raises "capability disabled: <lib>.<fn>" on every call.
	// The resolution order against DisabledLibs and the default posture:
	// an explicit function entry wins; a whole-library entry covers its
	// functions; os.execute/io.popen are additionally gated by
	// AllowProcessSpawn, os.getenv by DisableEnvRead. Format-invalid
	// entries panic at NewState; well-formed entries naming a function
	// the library does not carry are inert (registered — the names refer
	// to the library tables). nil/empty = none disabled.
	DisabledFuncs []string

	// FileRoots is the filesystem path jail: every path argument of the
	// path-taking natives must resolve (against the process cwd) to one
	// of the roots or sit under one (the root directory itself included;
	// Clean folds self-references before the separator-boundary prefix
	// check). Relative entries resolve at NewState; an unresolvable entry
	// panics. Empty = no jail (the posture when the host trims nothing
	// path-wise — the remaining path-taking surface stays open). The
	// comparison is byte-exact: registered Windows caveat (case-
	// insensitive filesystems can bypass; strict isolation means process
	// level). Exempt from the jail: io.tmpfile/os.tmpname (OS-managed
	// temp objects), the loadfile/dofile stdin arm (the host stream).
	FileRoots []string

	// AllowProcessSpawn opts IN process spawning under the capability
	// surface: os.execute/io.popen raise "capability disabled: <name>"
	// unless this is true (ADR-0010: process spawning is disabled by
	// default under restricted mode — the one opt-in permission in the
	// family). The surface's presence is what activates the default-off
	// posture; default compatibility mode (no WithCapabilities) is
	// unaffected. An explicit DisabledFuncs entry for either name wins
	// over this opt-in. false (the zero value) = disabled.
	AllowProcessSpawn bool

	// DisableEnvRead opts OUT environment reads: os.getenv raises
	// "capability disabled: os.getenv" when true (the ADR's "环境变量
	// 读取可禁用" — reads allowed unless the host disables them). An
	// explicit DisabledFuncs entry for "os.getenv" wins over this flag.
	// false (the zero value) = reads allowed.
	DisableEnvRead bool
}

// WithCapabilities installs the capability-trimming policy on the state
// created by NewState (the SEC-003 sibling of WithLimits: the option's
// presence activates the surface, the fields adjust its posture). A
// format-invalid entry is a programmer error and panics at NewState — the
// same contract as WithLimits' negative fields.
func WithCapabilities(c Capabilities) Option {
	return func(cfg *config) { cfg.caps = &c }
}
