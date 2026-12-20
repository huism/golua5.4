package integration

// STD-006 — the two probe surfaces that harness.Run cannot express directly
// (no stdin control, no process-env control inside a probe script), pinned
// end-to-end through the REAL loader/package paths instead:
//
//   - TestStd006StdinLoadfile — the official luaL_loadfilex NULL-filename
//     path (lauxlib.c:803-806): loadfile() with no argument reads the process
//     stdin as chunkname "=stdin" (ChunkID renders "=" sources bare,
//     runtime/error.go:209-213, so parse errors decorate "stdin:LINE: ").
//     Also pins skipcomment's BOM strip (lauxlib.c:766-774) and its shebang
//     collapse to a single '\n' placeholder (loadfilex:814-815 — "add newline
//     to correct line numbers"), verified through an error LINE NUMBER: a
//     parse error on file line 2 after a shebang must report line 2.
//
//   - TestStd006EnvPath — setpath's environment resolution (loadlib.c:288-318,
//     mirrored in pkglib.setPath, read at NewLib time): the versioned variable
//     (LUA_PATH_5_4) wins over the unversioned one (LUA_PATH), a ";;" marker
//     splices the default path in at that point, and require then finds a
//     module through the env-supplied path — the p15 probe's behavior.

import (
	"bytes"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"strings"
	"testing"

	"github.com/huism/golua54/tests/harness"
)

// withStdin swaps the process stdin for a pipe carrying content, restoring it
// on cleanup. loader.LoadStdin reads os.Stdin at call time, so a harness.Run
// issued between the swap and the cleanup loads from the pipe exactly as the
// official loadfile() would (lauxlib.c:803-806: lf.f = stdin).
func withStdin(t *testing.T, content string) {
	t.Helper()
	orig := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	if _, werr := w.WriteString(content); werr != nil {
		t.Fatalf("write stdin content: %v", werr)
	}
	if cerr := w.Close(); cerr != nil {
		t.Fatalf("close stdin writer: %v", cerr)
	}
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = orig
		_ = r.Close()
	})
}

func TestStd006StdinLoadfile(t *testing.T) {
	tests := []struct {
		name  string
		stdin string
		src   string
		want  string
	}{
		{
			// The plain path: loadfile() -> "=stdin" chunk -> call -> result.
			name:  "plain",
			stdin: "return 40+2\n",
			src:   `print(loadfile()())`,
			want:  "42\n",
		},
		{
			// skipBOM (lauxlib.c:766-774): a complete UTF-8 BOM is stripped
			// before the first valid character.
			name:  "bom-stripped",
			stdin: "\xEF\xBB\xBFreturn 1\n",
			src:   `print(loadfile()())`,
			want:  "1\n",
		},
		{
			// skipcomment's line-number correction (loadfilex:814-815): the
			// shebang line collapses to a single '\n' placeholder, so the code
			// stays on its original FILE line (here line 2 — verified against
			// the official: the same source WITHOUT the shebang reports line
			// 2, and with the shebang the placeholder keeps it there). The
			// reported line is that of the <eof> token, which the lexer reads
			// after the code line's trailing newline — hence 3, exactly what
			// the official prints (luaX's currentline advances on '\n').
			// ChunkID renders "=stdin" as the bare "stdin" (error.go:209-213).
			name:  "shebang-line-number",
			stdin: "#!/usr/bin/lua\nx =\n",
			src:   `local f, msg = loadfile() print(msg)`,
			want:  "stdin:3: unexpected symbol near <eof>\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withStdin(t, tt.stdin)
			var out bytes.Buffer
			if err := harness.Run("stdin_probe.lua", tt.src, &out); err != nil {
				t.Fatalf("harness error: %v", err)
			}
			if got := out.String(); got != tt.want {
				t.Errorf("stdout = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStd006EnvPath(t *testing.T) {
	dir := t.TempDir()
	modPath := filepath.Join(dir, "envmod.lua")
	if err := os.WriteFile(modPath, []byte(`return "envmod"`), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	envPattern := filepath.Join(dir, "?.lua")

	t.Run("splice-and-require", func(t *testing.T) {
		// ";;" splices the default path in at that point (loadlib.c:300-317);
		// require then resolves envmod through the env-supplied prefix.
		t.Setenv("LUA_PATH", envPattern+";;")
		var out bytes.Buffer
		// require returns (module, loaderdata) — take the module alone (the
		// two-result shape is pinned by p02/p12/p18 in the golden battery).
		src := `local m = require("envmod") print(m) print(package.path)`
		if err := harness.Run("p15_envvar.lua", src, &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		path := strings.SplitN(out.String(), "\n", 2)
		if len(path) < 2 || path[0] != "envmod" {
			t.Fatalf("require did not resolve via LUA_PATH: stdout = %q", out.String())
		}
		got := strings.TrimRight(path[1], "\n")
		if !strings.HasPrefix(got, envPattern+";") {
			t.Errorf("package.path = %q, want the env prefix %q first", got, envPattern+";")
		}
		// The spliced default is platform-dependent (KI-054): the POSIX
		// branch carries the "/usr/local/..." templates verbatim; the
		// Windows branch expands the "!" markers with the executable's
		// directory (setprogdir) — the marker below is the first Windows
		// template entry post-expansion.
		defaultMarker := "/usr/local/share/lua/5.4/?.lua"
		if stdruntime.GOOS == "windows" {
			exe, err := os.Executable()
			if err != nil {
				t.Fatalf("executable path: %v", err)
			}
			i := strings.LastIndex(exe, `\`)
			if i < 0 {
				t.Fatalf("executable path %q has no directory separator", exe)
			}
			defaultMarker = exe[:i] + `\lua\?.lua`
		}
		if !strings.Contains(got, defaultMarker) {
			t.Errorf("package.path = %q, want the default path spliced in at the \";;\"", got)
		}
		if strings.Contains(got, ";;") {
			t.Errorf("package.path = %q, still contains the \";;\" marker", got)
		}
	})

	t.Run("versioned-wins", func(t *testing.T) {
		// setpath tries the versioned name (LUA_PATH_5_4, LUA_VERSUFFIX
		// lualib.h:15) BEFORE the unversioned one (loadlib.c:293-297).
		t.Setenv("LUA_PATH_5_4", "FIRST;;")
		t.Setenv("LUA_PATH", "SECOND;;")
		var out bytes.Buffer
		if err := harness.Run("p15_versioned.lua", `print(package.path)`, &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		got := strings.TrimRight(out.String(), "\n")
		if !strings.HasPrefix(got, "FIRST;") {
			t.Errorf("package.path = %q, want the versioned variable (FIRST) to win", got)
		}
		if strings.Contains(got, "SECOND") {
			t.Errorf("package.path = %q, the unversioned variable leaked in", got)
		}
	})

	t.Run("plain-env-no-splice", func(t *testing.T) {
		// An env value WITHOUT the ";;" marker is used verbatim — the default
		// path is NOT spliced in (setpath, loadlib.c:288-318; the official prints
		// exactly "only" for LUA_PATH=only). The ";;" placeholder is what marks
		// where the default goes; without it the env value stands alone.
		t.Setenv("LUA_PATH", "only")
		var out bytes.Buffer
		if err := harness.Run("p15_plain.lua", `print(package.path)`, &out); err != nil {
			t.Fatalf("harness error: %v", err)
		}
		if got := strings.TrimRight(out.String(), "\n"); got != "only" {
			t.Errorf("package.path = %q, want %q (no default splice without ';;')", got, "only")
		}
	})
}
