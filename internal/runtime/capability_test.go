package runtime

// SEC-003 capability-trimming mechanism battery: the policy resolution
// order, the message family (wording pinned — the registry lives in
// docs/compatibility/security.md), the jail semantics, and the group
// inheritance (a coroutine runs under its creator's policy).
//
// Geometry: frame-less states (the stdlib budget convention) — Where(1)
// resolves to nothing, so the raised messages arrive bare and the pins
// are exact. Script-context decoration is pinned by the commit-2
// integration battery.

import (
	"errors"
	"path/filepath"
	stdruntime "runtime"
	"testing"

	"github.com/huism/golua54/internal/value"
)

// capErrOf extracts the typed capability cause from a gate error (the
// ADR-0008 channel: the *Error carries the cause for errors.As).
func capErrOf(t *testing.T, err error) *CapabilityError {
	t.Helper()
	var capErr *CapabilityError
	if !errors.As(err, &capErr) {
		t.Fatalf("err = %v (%T), want a *CapabilityError cause", err, err)
	}
	return capErr
}

func TestCapabilityDefaultInactive(t *testing.T) {
	// The default compatibility mode: no policy, every gate idle.
	L := NewState()
	if L.TrimLib("io") {
		t.Error("TrimLib fired in default mode")
	}
	if L.TrimFunc("os", "execute") || L.TrimFunc("io", "open") || L.TrimFunc("os", "getenv") {
		t.Error("TrimFunc fired in default mode")
	}
	if err := L.CheckPath("/etc/passwd"); err != nil {
		t.Errorf("CheckPath fired in default mode: %v", err)
	}
	if err := L.CheckPath("relative/x"); err != nil {
		t.Errorf("CheckPath fired in default mode: %v", err)
	}
}

func TestCapabilityPolicyResolution(t *testing.T) {
	L := NewState()
	L.ApplyCapabilities(Capabilities{
		DisabledLibs:  []string{"debug"},
		DisabledFuncs: []string{"io.open", "_G.dofile"},
		// AllowProcessSpawn false = the ADR's default-off posture.
		DisableEnvRead: true,
	})

	// Whole library.
	if !L.TrimLib("debug") {
		t.Error("TrimLib(debug) = false, want true")
	}
	if L.TrimLib("io") {
		t.Error("TrimLib(io) = true, want false")
	}

	// Function resolution: explicit > library > process default > env.
	cases := []struct {
		lib, name string
		want      bool
		why       string
	}{
		{"io", "open", true, "explicit function disable"},
		{"_G", "dofile", true, "explicit base-function disable"},
		{"debug", "gethook", true, "library disable covers its functions"},
		{"debug", "traceback", true, "library disable covers its functions"},
		{"os", "execute", true, "process-spawn default"},
		{"io", "popen", true, "process-spawn default"},
		{"os", "getenv", true, "env-read disable"},
		{"os", "exit", false, "not in the trim posture"},
		{"_G", "print", false, "base functions other than the named ones"},
		{"io", "read", false, "io library open, function not named"},
		{"string", "rep", false, "core library never trimmed"},
	}
	for _, c := range cases {
		if got := L.TrimFunc(c.lib, c.name); got != c.want {
			t.Errorf("TrimFunc(%q, %q) = %v, want %v (%s)", c.lib, c.name, got, c.want, c.why)
		}
	}

	// The raised kinds and names follow the resolution order (frame-less:
	// the messages arrive bare — exact pins).
	err := L.raiseTrimmed("io", "open")
	if e := capErrOf(t, err); e.Kind != CapabilityFunc || e.Name != "io.open" {
		t.Errorf("raiseTrimmed(io.open) = %+v, want func/io.open", e)
	}
	if got := bareMessage(t, err); got != "capability disabled: io.open" {
		t.Errorf("raiseTrimmed(io.open) message = %q", got)
	}
	err = L.raiseTrimmed("debug", "gethook")
	if e := capErrOf(t, err); e.Kind != CapabilityLib || e.Name != "debug" {
		t.Errorf("raiseTrimmed(debug.*) = %+v, want lib/debug", e)
	}
	err = L.raiseTrimmed("os", "execute")
	if e := capErrOf(t, err); e.Kind != CapabilityProcess || e.Name != "os.execute" {
		t.Errorf("raiseTrimmed(os.execute) = %+v, want process/os.execute", e)
	}
	err = L.raiseTrimmed("os", "getenv")
	if e := capErrOf(t, err); e.Kind != CapabilityEnv || e.Name != "os.getenv" {
		t.Errorf("raiseTrimmed(os.getenv) = %+v, want env/os.getenv", e)
	}
}

// bareMessage asserts the raise channel shape (the *Error the gates must
// produce) and returns the Lua-visible message (frame-less geometry: bare).
func bareMessage(t *testing.T, err error) string {
	t.Helper()
	var luaErr *Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want *Error", err, err)
	}
	return luaErr.Value.Str()
}

func TestCapabilityMessageWording(t *testing.T) {
	// The registered message family — wording pinned (the registry in
	// docs/compatibility/security.md). Frame-less: bare messages.
	L := NewState()
	L.ApplyCapabilities(Capabilities{
		DisabledLibs:  []string{"package"},
		DisabledFuncs: []string{"os.setlocale"},
	})
	cases := []struct {
		lib, name string
		want      string
	}{
		{"os", "setlocale", "capability disabled: os.setlocale"},
		{"package", "searchpath", "capability disabled: package"},
		{"os", "execute", "capability disabled: os.execute"},
		{"io", "popen", "capability disabled: io.popen"},
	}
	for _, c := range cases {
		err := L.raiseTrimmed(c.lib, c.name)
		if got := bareMessage(t, err); got != c.want {
			t.Errorf("raiseTrimmed(%q, %q) message = %q, want %q", c.lib, c.name, got, c.want)
		}
	}
	// os.getenv is NOT trimmed here (DisableEnvRead unset) — the gate
	// stays idle (the ADR: env reads allowed unless opted out).
	if L.TrimFunc("os", "getenv") {
		t.Error("os.getenv trimmed without DisableEnvRead")
	}
}

func TestCapabilityAllowProcessSpawn(t *testing.T) {
	L := NewState()
	L.ApplyCapabilities(Capabilities{AllowProcessSpawn: true})
	if L.TrimFunc("os", "execute") || L.TrimFunc("io", "popen") {
		t.Error("process spawning trimmed despite AllowProcessSpawn")
	}
	if L.TrimFunc("os", "getenv") {
		t.Error("env read trimmed by default (must be opt-out)")
	}
	// The explicit disable still wins over the opt-in.
	L.ApplyCapabilities(Capabilities{AllowProcessSpawn: true, DisabledFuncs: []string{"os.execute"}})
	if !L.TrimFunc("os", "execute") {
		t.Error("explicit os.execute disable lost to AllowProcessSpawn")
	}
}

func TestCapabilityPathJail(t *testing.T) {
	cwd, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	// The root literal is POSIX-only: "/srv/app/data" is not absolute on
	// Windows (no drive letter), so CheckPath's Abs + prefix comparison
	// would never match it there. Pin the platform-native absolute root;
	// the outside literals below stay POSIX — they resolve against the
	// cwd drive and fall outside every root on every host (KI-053).
	root := "/srv/app/data"
	if stdruntime.GOOS == "windows" {
		root = `C:\srv\app\data`
	}
	L := NewState()
	L.ApplyCapabilities(Capabilities{FileRoots: []string{root, cwd}})

	inside := []string{
		root + "/x.lua",             // under the root
		root,                        // the root itself is inside
		root + "/./y",               // Clean folds the self-reference
		filepath.Join(cwd, "z.lua"), // the resolved relative root covers cwd
	}
	for _, p := range inside {
		if err := L.CheckPath(p); err != nil {
			t.Errorf("CheckPath(%q) = %v, want allowed (inside a root)", p, err)
		}
	}
	outside := []string{
		"/etc/passwd",
		"/srv/app",                // a prefix of the root is NOT the root
		"/srv/app/data/../secret", // Clean resolves out before the check
		"/srvx/other",
	}
	for _, p := range outside {
		err := L.CheckPath(p)
		if err == nil {
			t.Errorf("CheckPath(%q) = nil, want the jail rejection", p)
			continue
		}
		if e := capErrOf(t, err); e.Kind != CapabilityPath {
			t.Errorf("CheckPath(%q) kind = %v, want CapabilityPath", p, e.Kind)
		}
		if got := bareMessage(t, err); got != "file access outside capability roots" {
			t.Errorf("CheckPath(%q) message = %q, want the registered fixed wording", p, got)
		}
	}

	// Empty roots = no jail (the posture when the host trims nothing
	// path-wise); inactive policy = no jail.
	L2 := NewState()
	L2.ApplyCapabilities(Capabilities{})
	if err := L2.CheckPath("/anything"); err != nil {
		t.Errorf("empty roots jailed: %v", err)
	}
}

func TestCapabilityGroupInheritance(t *testing.T) {
	// The root literal is POSIX-only (not absolute on Windows — no drive
	// letter); pin the platform-native absolute form. The "/etc/passwd"
	// probe below stays POSIX: it resolves against the cwd drive and
	// falls outside every root on every host (KI-053).
	root := "/srv"
	if stdruntime.GOOS == "windows" {
		root = `C:\srv`
	}
	parent := NewState()
	parent.ApplyCapabilities(Capabilities{
		DisabledLibs: []string{"io"},
		FileRoots:    []string{root},
	})
	co := NewThread(parent)
	// The pointer identity: the group shares one immutable policy.
	if co.caps != parent.caps {
		t.Fatal("the coroutine did not inherit the creator's capability policy")
	}
	if !co.TrimLib("io") || !co.TrimFunc("os", "execute") {
		t.Error("the inherited policy does not resolve on the coroutine")
	}
	if err := co.CheckPath("/etc/passwd"); err == nil {
		t.Error("the inherited jail does not fire on the coroutine")
	}
	if err := co.CheckPath(filepath.Join(root, "x")); err != nil {
		t.Errorf("inherited jail rejected an inside path: %v", err)
	}
}

func TestCapabilityStubValues(t *testing.T) {
	// The stub constructors wrap raising natives — the shape the library
	// constructors install. The call path is exercised by the commit-2
	// integration battery; here the wrapper shape is pinned (a function
	// value, not nil, not the real native).
	fn := TrimmedFuncValue("io", "open")
	if fn.IsNil() || fn.Kind() != value.KindFunction {
		t.Errorf("TrimmedFuncValue = %v (kind %v), want a function value", fn, fn.Kind())
	}
	lib := TrimmedLibValue("io")
	if lib.IsNil() || lib.Kind() != value.KindFunction {
		t.Errorf("TrimmedLibValue = %v (kind %v), want a function value", lib, lib.Kind())
	}
}
