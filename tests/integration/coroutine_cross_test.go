package integration

// COR-003 — a yield crossing a protected call, end-to-end through the REAL
// compiler + VM + harness pcall/xpcall (lua_pcallk path 2, the CIST_YPCALL
// frame, the finishpcall continuation, and lua_resume's precover recovery).
// Each program is the coroutine body of an official probe (/tmp/cor003
// p01/p02/p03/p08/p09/p11, captured 2026-12-14 with the reference 5.4.9
// build), with `coroutine.yield` replaced by the harness `yield` native and
// the create/wrap wrapper removed (harness.NewCoroutine provides the
// create+resume geometry, which is what carries the suspension status).
//
// Goldens are the official stdout / resume results, re-captured verbatim:
//
//	p01 xpcall yield crossing        resume#1=(YIELD,1); resume#2(42)=(OK,1,[true])
//	p02 nested pcall(pcall(f))       resume#1=(YIELD,1,[7]);   resume#2(9)=(OK,2,[true,true])
//	p03 precover error recovery      resume#1=(OK,1,["done"]); pcall caught (ok=false)
//	p08 deep pcall x3                resume#1=(YIELD,1,["deep"]); resume#2=(OK,3,[true,true,true])
//	p09 xpcall handler on error      resume#1=(OK,2,[false,"handled:...bad"])
//	p11 pcall multi-results yield    resume#1=(YIELD,3,[1,2,3]); resume#2=(OK,1,[true])
//
// The p03/p09 error MESSAGE decoration (chunk:line:) is source-layout
// dependent (the extracted body's line numbers differ from the probe file's),
// so those tests pin the recovery MECHANISM — the error is caught at its
// protected boundary, the handler/pcall result is produced, and the body runs
// on — not the exact line number (which the corpus error tests pin).

import (
	"bytes"
	"strings"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
	"github.com/huism/golua54/tests/harness"
)

// resumeStep pushes the resume arguments (the auxresume xmove shape,
// lcorolib.c:44) and resumes; it returns the status, the result count, and the
// values sitting at the top of the stack (the yielded values for a suspension,
// the coroutine's return values for a completion). A Go-level error fails the
// test — these programs all recover or suspend, never fail outright.
func resumeStep(t *testing.T, co *runtime.State, args ...value.Value) (runtime.ThreadStatus, int, []value.Value) {
	t.Helper()
	for _, a := range args {
		if err := co.Push(a); err != nil {
			t.Fatalf("push resume arg: %v", err)
		}
	}
	st, n, err := co.Resume(nil, len(args))
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	vals := make([]value.Value, n)
	for i := range n {
		vals[i] = co.Get(co.Top() - n + i)
	}
	return st, n, vals
}

// newCrossCoroutine compiles body over the harness env (+yield) into a
// coroutine, failing the test on a compile error.
func newCrossCoroutine(t *testing.T, chunkName, body string, out *bytes.Buffer) *runtime.State {
	t.Helper()
	co, err := harness.NewCoroutine(chunkName, body, out)
	if err != nil {
		t.Fatalf("NewCoroutine %s: %v", chunkName, err)
	}
	return co
}

func TestCrossXcallYield(t *testing.T) {
	// Probe p01: xpcall's protected function yields; resume#2 re-enters it
	// through the finishpcall continuation (lua_pcallk path 2). The bare
	// `yield(1)` statement discards the resume argument, so f returns nothing
	// and xpcall yields (true) — the official prints `true\t1` then `true\ttrue`.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "p01.lua",
		`return xpcall(function() yield(1) end, function(e) return "h:" .. e end)`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusYield || n != 1 || vals[0].Int() != 1 {
		t.Fatalf("resume#1 = (%d, %d, %v), want (StatusYield, 1, [1])", st, n, vals)
	}
	st, n, vals = resumeStep(t, co, value.Int(42))
	if st != runtime.StatusOK || n != 1 || !vals[0].IsBool() || !vals[0].IsTrue() {
		t.Fatalf("resume#2 = (%d, %d, %v), want (StatusOK, 1, [true])", st, n, vals)
	}
}

func TestCrossNestedPcallYield(t *testing.T) {
	// Probe p02: pcall(pcall(f)) — two CIST_YPCALL frames; the yield crosses
	// both. resume#2 unwinds through both finishpcall continuations. The inner
	// bare `yield(7)` discards the resume argument; each pcall wraps with true,
	// so the body returns (true, true) — the official prints `7` then `true\ttrue`.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "p02.lua",
		`return pcall(function() return pcall(function() yield(7) end) end)`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusYield || n != 1 || vals[0].Int() != 7 {
		t.Fatalf("resume#1 = (%d, %d, %v), want (StatusYield, 1, [7])", st, n, vals)
	}
	st, n, vals = resumeStep(t, co, value.Int(9))
	if st != runtime.StatusOK || n != 2 || !vals[0].IsTrue() || !vals[1].IsTrue() {
		t.Fatalf("resume#2 = (%d, %d, %v), want (StatusOK, 2, [true, true])", st, n, vals)
	}
}

func TestCrossPrecoverErrorRecovery(t *testing.T) {
	// Probe p03: a protected error inside the coroutine (error("boom") under a
	// plain pcall). The throw skips the YPCALL clear; lua_resume's precover
	// walks to the pcall frame (findpcall), stores the error (RecvErr) and
	// unrolls into finishpcallk, which places the object — pcall returns
	// (false, msg), the body runs on and returns "done". The official prints
	// `false\t<deco>: boom` then `true\tdone`.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "p03.lua",
		`local ok, msg = pcall(function() error("boom") end)
print(ok, msg)
return "done"`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusOK || n != 1 || !vals[0].IsString() || vals[0].Str() != "done" {
		t.Fatalf("resume#1 = (%d, %d, %v), want (StatusOK, 1, [\"done\"])", st, n, vals)
	}
	// The recovery mechanism: pcall caught the error (ok=false) and the message
	// carries the error object. The exact chunk:line: decoration is source-layout
	// dependent (pinned by the corpus error tests), so pin the mechanism here.
	if !strings.Contains(out.String(), "false\t") {
		t.Errorf("print output = %q, want it to contain \"false\\t\" (pcall caught the error)", out.String())
	}
	if !strings.Contains(out.String(), "boom") {
		t.Errorf("print output = %q, want it to contain \"boom\" (the error object)", out.String())
	}
	if !strings.HasPrefix(strings.SplitN(out.String(), "\n", 2)[0], "false\tp03.lua:") {
		t.Errorf("print output = %q, want the first line to start with \"false\\tp03.lua:\" (decoration)", out.String())
	}
}

func TestCrossDeepPcallYield(t *testing.T) {
	// Probe p08: pcall(pcall(pcall(f))) — three CIST_YPCALL frames. The bare
	// `yield("deep")` discards the resume argument; each pcall wraps with true,
	// so the body returns (true, true, true) — the official prints `deep` then
	// `true\ttrue\ttrue`.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "p08.lua",
		`return pcall(function() return pcall(function() return pcall(function() yield("deep") end) end) end)`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusYield || n != 1 || !vals[0].IsString() || vals[0].Str() != "deep" {
		t.Fatalf("resume#1 = (%d, %d, %v), want (StatusYield, 1, [\"deep\"])", st, n, vals)
	}
	st, n, vals = resumeStep(t, co, value.Str("back"))
	if st != runtime.StatusOK || n != 3 || !vals[0].IsTrue() || !vals[1].IsTrue() || !vals[2].IsTrue() {
		t.Fatalf("resume#2 = (%d, %d, %v), want (StatusOK, 3, [true, true, true])", st, n, vals)
	}
}

func TestCrossXcallHandlerOnError(t *testing.T) {
	// Probe p09: xpcall with an error handler, no yield. error("bad") raises;
	// the handler (installed as the errfunc) replaces the error at the raise
	// site (applyErrfunc <- luaG_errormsg); precover recovers at the xpcall
	// frame; xpcall returns (false, handler-result). The official prints
	// `false\thandled:<deco>: bad`.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "p09.lua",
		`return xpcall(function() error("bad") end, function(e) return "handled:" .. tostring(e) end)`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusOK || n != 2 {
		t.Fatalf("resume#1 = (%d, %d, %v), want (StatusOK, 2, [false, \"handled:...\"])", st, n, vals)
	}
	if !vals[0].IsFalse() {
		t.Errorf("result[0] = %v, want false (xpcall caught the error)", vals[0])
	}
	if !vals[1].IsString() {
		t.Fatalf("result[1] = %v (%T), want a string (the handler result)", vals[1], vals[1])
	}
	got := vals[1].Str()
	if !strings.HasPrefix(got, "handled:") || !strings.Contains(got, "bad") {
		t.Errorf("result[1] = %q, want it to start with \"handled:\" and contain \"bad\" (the handler result)", got)
	}
}

func TestCrossPcallMultiResultYield(t *testing.T) {
	// Probe p11: pcall(f) where f yields THREE values. resume#1 delivers all
	// three; the bare `yield(1,2,3)` discards the resume arguments, so f returns
	// nothing and pcall yields (true) — the official prints `true\t1\t2\t3` then
	// `true\ttrue`.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "p11.lua",
		`return pcall(function() yield(1, 2, 3) end)`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusYield || n != 3 || vals[0].Int() != 1 || vals[1].Int() != 2 || vals[2].Int() != 3 {
		t.Fatalf("resume#1 = (%d, %d, %v), want (StatusYield, 3, [1, 2, 3])", st, n, vals)
	}
	st, n, vals = resumeStep(t, co, value.Str("a"), value.Str("b"))
	if st != runtime.StatusOK || n != 1 || !vals[0].IsTrue() {
		t.Fatalf("resume#2 = (%d, %d, %v), want (StatusOK, 1, [true])", st, n, vals)
	}
}
