package lua

// SEC-003 option-surface battery: the programmer-error contract at
// WithCapabilities (the option surface cannot return errors — the same
// shape as TestWithLimitsNegativePanics), the composition story with the
// other options, and the zero-value default posture. Enforcement behavior
// (stubs, jail, process/env gates) is pinned by the integration battery
// that lands with the library wiring.

import (
	"os"
	"path/filepath"
	stdruntime "runtime"
	"strings"
	"testing"
)

// newCapped builds a state with the capability policy installed (the
// newLimited sibling: OpenLibs + cleanup).
func newCapped(t *testing.T, caps Capabilities) *State {
	t.Helper()
	s := NewState(WithCapabilities(caps))
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	return s
}

func TestWithCapabilitiesInvalidPanics(t *testing.T) {
	cases := []struct {
		name string
		caps Capabilities
	}{
		// DisabledLibs: the trimmable set is io/os/debug/package only.
		{"lib core library", Capabilities{DisabledLibs: []string{"string"}}},
		{"lib base", Capabilities{DisabledLibs: []string{"_G"}}},
		{"lib case", Capabilities{DisabledLibs: []string{"IO"}}},
		{"lib empty", Capabilities{DisabledLibs: []string{""}}},
		{"lib unknown", Capabilities{DisabledLibs: []string{"sys"}}},
		// DisabledFuncs: qualified <lib>.<fn> over the trimmable set.
		{"func unqualified", Capabilities{DisabledFuncs: []string{"dofile"}}},
		{"func no name", Capabilities{DisabledFuncs: []string{"io"}}},
		{"func empty name", Capabilities{DisabledFuncs: []string{"io."}}},
		{"func double dot", Capabilities{DisabledFuncs: []string{"io.open.x"}}},
		{"func empty lib", Capabilities{DisabledFuncs: []string{".open"}}},
		{"func core library", Capabilities{DisabledFuncs: []string{"string.rep"}}},
		{"func coroutine", Capabilities{DisabledFuncs: []string{"coroutine.create"}}},
		// FileRoots: no empty entries.
		{"roots empty entry", Capabilities{FileRoots: []string{""}}},
		{"roots mixed empty", Capabilities{FileRoots: []string{"/srv", ""}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			defer func() {
				r := recover()
				if r == nil {
					t.Fatal("the invalid capability entry did not panic")
				}
				msg, ok := r.(string)
				if !ok || !strings.HasPrefix(msg, "golua54: WithCapabilities: ") {
					t.Errorf("panic = %v, want the option-surface friendly shape", r)
				}
			}()
			s := NewState(WithCapabilities(c.caps))
			s.Close()
		})
	}
}

func TestWithCapabilitiesValidEntries(t *testing.T) {
	// The valid names install without panic and the state stays usable
	// (the enforcement wiring pins behavior in the integration battery).
	s := newCapped(t, Capabilities{
		DisabledLibs:  []string{"io", "os", "debug", "package"},
		DisabledFuncs: []string{"io.open", "_G.dofile", "os.execute", "debug.gethook", "package.require"},
		FileRoots:     []string{"/srv/app", "./data"}, // relative resolves at install
	})
	if err := s.DoString(`result = 1 + 1`); err != nil {
		t.Fatalf("the capped state does not run: %v", err)
	}
	if got := globalString(t, s, "result"); got != "2" {
		t.Errorf("result = %q, want 2", got)
	}
}

func TestCapabilitiesDefaultPosture(t *testing.T) {
	// The zero value under the surface: the ADR's default posture — the
	// state constructs, libraries open, pure computation runs (the
	// posture's enforcement — process spawning off — is pinned by the
	// integration battery).
	s := newCapped(t, Capabilities{})
	if err := s.DoString(`result = ("x"):rep(3)`); err != nil {
		t.Fatalf("the zero-capability state does not run: %v", err)
	}
	if got := globalString(t, s, "result"); got != "xxx" {
		t.Errorf("result = %q, want xxx", got)
	}
}

func TestCapabilitiesComposeWithLimitsAndContext(t *testing.T) {
	// The options compose: budgets, capability policy, and cancellation
	// install independently (separate seams on the state).
	s := NewState(
		WithContext(t.Context()),
		WithLimits(Limits{InstructionBudget: 1 << 16}),
		WithCapabilities(Capabilities{DisabledFuncs: []string{"os.execute"}}),
	)
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	if err := s.DoString(`result = #("abc")`); err != nil {
		t.Fatalf("the composed state does not run: %v", err)
	}
	if got := globalString(t, s, "result"); got != "3" {
		t.Errorf("result = %q, want 3", got)
	}
}

// --- enforcement battery (the acceptance criterion: 每项裁剪触发明确错误) ---
//
// Script-level pins through the public surface: the whole-library stub
// tables, the per-function raising stubs, the process/env posture, the
// path jail across every gated native, the exemption family, and the
// default-mode regression. The decoration shape (caller Lua frame's line
// via the luaL_where(1) caliber) rides the messages; the bare-form pins
// live in the runtime mechanism battery.

func TestDisabledLibStubs(t *testing.T) {
	// A disabled library's global becomes the stub table: every field
	// access raises the registered library message (the official table
	// shape — the stub call itself stays the official table-call error).
	cases := []struct{ lib, access string }{
		{"io", `local f = io.read`},
		{"os", `local f = os.clock`},
		{"debug", `local f = debug.traceback`},
		{"package", `local f = package.searchpath`},
	}
	for _, c := range cases {
		t.Run(c.lib, func(t *testing.T) {
			s := newCapped(t, Capabilities{DisabledLibs: []string{c.lib}})
			err := s.DoString(c.access)
			if err == nil {
				t.Fatalf("accessing a %s field did not raise", c.lib)
			}
			want := "capability disabled: " + c.lib
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), want)
			}
		})
	}

	// require is the package library's global-owned surface: the disabled
	// library takes it down with the registered stub too.
	s := newCapped(t, Capabilities{DisabledLibs: []string{"package"}})
	err := s.DoString(`require("anything")`)
	if err == nil {
		t.Fatal("require did not raise under a disabled package library")
	}
	if !strings.Contains(err.Error(), "capability disabled: package") {
		t.Errorf("error = %q, want the library message on require", err.Error())
	}
}

func TestDisabledFuncStubs(t *testing.T) {
	s := newCapped(t, Capabilities{DisabledFuncs: []string{
		"io.open", "os.execute", "os.getenv", "debug.gethook",
		"package.searchpath", "_G.dofile",
	}})
	cases := []struct{ name, script, want string }{
		{"io.open", `io.open("/etc/hostname")`, "capability disabled: io.open"},
		{"os.execute", `os.execute("true")`, "capability disabled: os.execute"},
		{"os.getenv", `os.getenv("PATH")`, "capability disabled: os.getenv"},
		{"debug.gethook", `debug.gethook()`, "capability disabled: debug.gethook"},
		{"package.searchpath", `package.searchpath("x", "y")`, "capability disabled: package.searchpath"},
		// The base gate fires BEFORE the file access: the nonexistent
		// path proves the ordering (a file error would mean the gate
		// ran late).
		{"_G.dofile", `dofile("/nonexistent-capability-probe.lua")`, "capability disabled: _G.dofile"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := s.DoString(c.script)
			if err == nil {
				t.Fatalf("%s did not raise", c.name)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %q, want it to contain %q", err.Error(), c.want)
			}
		})
	}
}

func TestProcessSpawnPosture(t *testing.T) {
	// The ADR's default posture under the surface: process spawning off.
	s := newCapped(t, Capabilities{})
	err := s.DoString(`io.popen("echo hi")`)
	if err == nil || !strings.Contains(err.Error(), "capability disabled: io.popen") {
		t.Errorf("io.popen under the default posture = %v, want the registered raise", err)
	}
	// Env reads stay allowed unless opted out.
	if err := s.DoString(`result = type(os.getenv("PATH"))`); err != nil {
		t.Errorf("env read under the default posture: %v", err)
	}

	// The opt-in re-enables spawning (a harmless command runs).
	s2 := newCapped(t, Capabilities{AllowProcessSpawn: true})
	if stdruntime.GOOS == "windows" {
		// KI-035/KI-039 (registered): golua always spawns "sh -c" and
		// Windows hosts have no sh — the spawn itself fails: os.execute
		// answers the falsy failure shape and io.popen returns nil
		// (interop ground truth 2026-12-20). The opt-in's contract is
		// that the gate lifts: neither call may raise "capability
		// disabled" here.
		if err := s2.DoString(`os.execute("true")`); err != nil &&
			strings.Contains(err.Error(), "capability disabled") {
			t.Errorf("os.execute with AllowProcessSpawn still gated on Windows: %v", err)
		}
		if err := s2.DoString(`result = io.popen("echo ok")`); err != nil &&
			strings.Contains(err.Error(), "capability disabled") {
			t.Errorf("io.popen with AllowProcessSpawn still gated on Windows: %v", err)
		}
	} else {
		if err := s2.DoString(`os.execute("true")`); err != nil {
			t.Errorf("os.execute with AllowProcessSpawn: %v", err)
		}
		if err := s2.DoString(`result = io.popen("echo ok"):read("a")`); err != nil {
			t.Errorf("io.popen with AllowProcessSpawn: %v", err)
		} else if got := globalString(t, s2, "result"); !strings.Contains(got, "ok") {
			t.Errorf("popen result = %q, want it to contain ok", got)
		}
	}

	// The env opt-out.
	s3 := newCapped(t, Capabilities{DisableEnvRead: true})
	err = s3.DoString(`os.getenv("PATH")`)
	if err == nil || !strings.Contains(err.Error(), "capability disabled: os.getenv") {
		t.Errorf("os.getenv under DisableEnvRead = %v, want the registered raise", err)
	}
}

func TestPathJailEnforcement(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "inside.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newCapped(t, Capabilities{FileRoots: []string{root}})

	// Inside the root: the open succeeds.
	if err := s.DoString(`f = io.open("` + filepath.ToSlash(root) + `/inside.txt", "r") result = tostring(f ~= nil)`); err != nil {
		t.Fatalf("inside-root open: %v", err)
	}
	if got := globalString(t, s, "result"); got != "true" {
		t.Errorf("inside-root open result = %q, want true", got)
	}

	// Outside the root: every gated native raises the fixed message.
	outside := []string{"/etc/hostname"}
	cases := []struct{ name, script string }{
		{"io.open", `pcall(io.open, "` + outside[0] + `")`},
		{"io.lines", `pcall(io.lines, "` + outside[0] + `")`},
		{"io.input", `pcall(io.input, "` + outside[0] + `")`},
		{"io.output", `pcall(io.output, "` + outside[0] + `")`},
		{"os.remove", `pcall(os.remove, "` + outside[0] + `")`},
		{"os.rename from", `pcall(os.rename, "` + outside[0] + `", "` + filepath.ToSlash(root) + `/x")`},
		{"os.rename to", `pcall(os.rename, "` + filepath.ToSlash(root) + `/inside.txt", "/tmp/cap-jail-target")`},
		{"dofile", `pcall(dofile, "` + outside[0] + `")`},
		{"loadfile", `pcall(loadfile, "` + outside[0] + `")`},
		// Relative paths resolve against the cwd (outside the root here).
		{"io.open relative", `pcall(io.open, "../cap-jail-relative.txt")`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := s.DoString(`local ok, err = ` + c.script + ` result = ok and "allowed" or err`); err != nil {
				t.Fatalf("script: %v", err)
			}
			got := globalString(t, s, "result")
			if strings.HasPrefix(got, "allowed") {
				t.Errorf("%s passed the jail", c.name)
			}
			if !strings.Contains(got, "file access outside capability roots") {
				t.Errorf("%s error = %q, want the registered fixed message", c.name, got)
			}
		})
	}
}

func TestPathJailRequireArm(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "jailmod.lua"), []byte("return 42"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "outmod.lua"), []byte("return 1"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newCapped(t, Capabilities{FileRoots: []string{root}})

	// A module inside the root loads.
	if err := s.DoString(`package.path = "` + filepath.ToSlash(root) + `/?.lua;" .. package.path
	result = require("jailmod")`); err != nil {
		t.Fatalf("inside-root require: %v", err)
	}
	if got := globalString(t, s, "result"); got != "42" {
		t.Errorf("require result = %q, want 42", got)
	}

	// A module outside the root: the resolved file path trips the jail.
	s2 := newCapped(t, Capabilities{FileRoots: []string{root}})
	if err := s2.DoString(`package.path = "` + filepath.ToSlash(other) + `/?.lua;" .. package.path
	local ok, err = pcall(require, "outmod")
	result = ok and "allowed" or err`); err != nil {
		t.Fatalf("script: %v", err)
	}
	if got := globalString(t, s2, "result"); !strings.Contains(got, "file access outside capability roots") {
		t.Errorf("outside-root require = %q, want the jail rejection", got)
	}
}

func TestJailExemptions(t *testing.T) {
	// Registered exemptions: the OS-managed temp objects carry no host
	// path exposure (the host trims them per-function if it wants).
	root := t.TempDir()
	s := newCapped(t, Capabilities{FileRoots: []string{root}})
	if err := s.DoString(`
		result = (pcall(io.tmpfile) and "tmpfile-ok" or "tmpfile-blocked")
		local nok, nerr = pcall(os.tmpname)
		if not nok then result = "tmpname:" .. nerr end
	`); err != nil {
		t.Fatalf("exemption script: %v", err)
	}
	if got := globalString(t, s, "result"); got != "tmpfile-ok" {
		t.Errorf("exemption result = %q, want tmpfile-ok", got)
	}
}

func TestDisabledLibExplicitOpenRequest(t *testing.T) {
	// An explicit OpenLibs request for a disabled library is a host
	// error (the host asked by name); a full open stubs silently.
	s := NewState(WithCapabilities(Capabilities{DisabledLibs: []string{"io"}}))
	t.Cleanup(s.Close)
	err := s.OpenLibs("io")
	if err == nil {
		t.Fatal("explicit OpenLibs(io) under a disabled io did not error")
	}
	if !strings.Contains(err.Error(), "disabled by the capability policy") {
		t.Errorf("error = %q, want the policy wording", err.Error())
	}
	// The full open succeeds (stubs installed).
	s2 := newCapped(t, Capabilities{DisabledLibs: []string{"io"}})
	if err := s2.OpenLibs("string", "table"); err != nil {
		t.Errorf("partial open without io: %v", err)
	}
}

func TestCapabilityCoroutineInheritance(t *testing.T) {
	// The group caliber: a coroutine body runs under its creator's
	// policy — the process posture and the jail both fire inside.
	root := t.TempDir()
	s := newCapped(t, Capabilities{FileRoots: []string{root}})
	if err := s.DoString(`
		local co = coroutine.create(function() os.execute("true") end)
		local ok1, err1 = coroutine.resume(co)
		local co2 = coroutine.create(function() io.open("/etc/hostname") end)
		local ok2, err2 = coroutine.resume(co2)
		result = tostring(ok1) .. "|" .. tostring(ok2) .. "|" .. tostring(err1) .. "|" .. tostring(err2)
	`); err != nil {
		t.Fatalf("inheritance script: %v", err)
	}
	got := globalString(t, s, "result")
	if !strings.Contains(got, "capability disabled: os.execute") {
		t.Errorf("coroutine process gate = %q", got)
	}
	if !strings.Contains(got, "file access outside capability roots") {
		t.Errorf("coroutine jail gate = %q", got)
	}
}

func TestDefaultModeUntrimmed(t *testing.T) {
	// The default-mode regression: without WithCapabilities the surface
	// is exactly the official-compatible default (every gate idle).
	s := NewState()
	t.Cleanup(s.Close)
	if err := s.OpenLibs(); err != nil {
		t.Fatalf("OpenLibs: %v", err)
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "free.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The os.execute arm asserts the default posture keeps process spawn
	// functional. POSIX pins the spawn outright (sh is present on every
	// POSIX host). On Windows the spawn outcome is environment-
	// dependent: the GH runner carries sh on PATH (CI run 50631525508 —
	// os.execute("true") succeeds and answers true) while the local
	// interop host has no sh (falsy failure shape, interop ground truth
	// 2026-12-20). Pin the environment-independent contract instead:
	// default mode must not GATE the call (a raise would mean the stub
	// fired); the spawn result itself is not pinned (KI-035/039 family,
	// KI-053 registered boundary).
	execArm := `assert(os.execute("true"))`
	if stdruntime.GOOS == "windows" {
		execArm = `assert(pcall(os.execute, "true"))`
	}
	// The io.open arm closes its handle in-script: the state's Close
	// cleanup runs after the temp-dir cleanup (registration order), so
	// the finalizer pass would fire too late for Windows' RemoveAll
	// (interop ground truth 2026-12-20; the W4 handle-leak class).
	if err := s.DoString(`
		assert(type(io) == "table" and type(os) == "table")
		assert(type(debug) == "table" and type(package) == "table")
		assert(type(require) == "function")
		` + execArm + `
		local fh = io.open("` + filepath.ToSlash(root) + `/free.txt")
		assert(fh)
		fh:close()
		assert(type(os.getenv("PATH")) == "string" or os.getenv("PATH") == nil)
		result = "untrimmed"
	`); err != nil {
		t.Fatalf("default-mode script: %v", err)
	}
	if got := globalString(t, s, "result"); got != "untrimmed" {
		t.Errorf("result = %q", got)
	}
}
