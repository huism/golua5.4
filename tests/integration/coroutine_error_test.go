package integration

// COR-004 — coroutine error propagation, end-to-end through the REAL
// compiler + VM + harness error/pcall/xpcall: the dead marking (ldo.c:
// 883-888: status = errcode, seterrorobj, ci->top = top), the error-object
// identity passthrough (probe e02), the error-in-error-handling interaction
// (e03/e03b — the failing xpcall handler recursion ceiling, luaD_errerr
// ldo.c:200-211), and the re-resume messages (e01/e05).
//
// Goldens are the official stdout / resume results, captured 2026-12-14 with
// the reference 5.4.9 build (/tmp/cor004 e01/e02/e03/e03b/e05):
//
//	e01  uncaught body error      resume -> dead-marked error, the object
//	                              "e01.lua:2: boom" at the top; status dead;
//	                              re-resume "cannot resume dead coroutine"
//	e02  error object identity    table/boolean/number objects pass through
//	                              AS-IS (no stringification on the resume path)
//	e03  failing handler, result  the body COMPLETES — the error rides xpcall's
//	     discarded                 own YPCALL frame recovery (precover)
//	e03b failing handler, returned xpcall result = (false, "error in error
//	                              handling") — the bare luaD_errerr message
//	e05  re-resume shapes         completed+drained -> dead for ANY nargs
//	                              (0 and 99); the dead check is literally
//	                              top - (func+1) == nargs (ldo.c:868)
//
// The library functions (coroutine.resume's false+message layout, auxwrap's
// closethread+decoration, xmove) are COR-006; these tests drive
// runtime.State.Resume directly with the create+resume geometry
// harness.NewCoroutine provides. The error-object decoration (error()'s own
// luaL_where prefix — the base library's ErrorNative mirrors luaB_error) uses the
// body layouts below, which place error() on the same chunk lines as the
// probe files, so the e01/e03b goldens pin verbatim.

import (
	"bytes"
	"errors"
	"testing"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

func TestErrorDeadMarking(t *testing.T) {
	// Probe e01: an uncaught body error. The official prints
	// `false\te01.lua:2: boom` / `dead` / `false\tcannot resume dead
	// coroutine`. The body layout puts error() on chunk line 2, matching the
	// probe file, so the decoration pins verbatim.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "e01.lua",
		"-- e01 layout: error() on line 2\nerror(\"boom\")", &out)
	st, _, err := co.Resume(nil, 0)
	if st != runtime.StatusErrRun {
		t.Fatalf("Resume status = %d, want StatusErrRun (the dead marking, ldo.c:884)", st)
	}
	var luaErr *runtime.Error
	if !errors.As(err, &luaErr) {
		t.Fatalf("err = %v (%T), want a Lua error value", err, err)
	}
	if got, want := luaErr.Value.Str(), "e01.lua:2: boom"; got != want {
		t.Errorf("error object = %q, want %q (the official golden)", got, want)
	}
	// The object sits at the top (seterrorobj, ldo.c:91-109) — the library's
	// one-value xmove source (lcorolib.c:50) — and the channel carries the
	// same value (identity).
	placed := co.Get(co.Top() - 1)
	if placed != luaErr.Value {
		t.Errorf("object at top = %v, want the error object (identity)", placed)
	}
	// coroutine.status -> "dead" (auxstatus's error branch, lcorolib.c:142-143).
	if got := runtime.CoroutineStatus(nil, co); got != runtime.CosDead {
		t.Errorf("CoroutineStatus = %d, want CosDead (the dead marking)", got)
	}
	// Re-resume: the status branch (ldo.c:870-871) reports
	// "cannot resume dead coroutine" for ANY nargs.
	st2, _, err2 := co.Resume(nil, 0)
	if st2 != runtime.StatusErrRun || err2 != nil {
		t.Fatalf("re-Resume = (%d, %v), want (StatusErrRun, nil)", st2, err2)
	}
	if got, want := co.Get(co.Top()-1).Str(), "cannot resume dead coroutine"; got != want {
		t.Errorf("re-resume message = %q, want %q", got, want)
	}
}

func TestErrorObjectIdentity(t *testing.T) {
	// Probe e02: non-string error objects pass through AS-IS — the official
	// prints `false\ttable` / `1` (the table's field survives; reading it is
	// the table API's business — the resume path only moves the object) /
	// `false\ttrue` / `false\t42`. No stringification, no decoration (the
	// base ErrorNative decorates only strings, mirroring luaB_error).
	t.Run("table", func(t *testing.T) {
		var out bytes.Buffer
		co := newCrossCoroutine(t, "e02.lua", `error({tag=1})`, &out)
		st, _, err := co.Resume(nil, 0)
		if st != runtime.StatusErrRun {
			t.Fatalf("status = %d, want StatusErrRun", st)
		}
		var luaErr *runtime.Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("err = %v (%T), want a Lua error value", err, err)
		}
		if luaErr.Value.Kind() != value.KindTable {
			t.Fatalf("error object kind = %v, want table (as-is)", luaErr.Value.Kind())
		}
		if placed := co.Get(co.Top() - 1); placed != luaErr.Value {
			t.Errorf("object at top != the raised table (identity)")
		}
	})
	t.Run("boolean", func(t *testing.T) {
		var out bytes.Buffer
		co := newCrossCoroutine(t, "e02.lua", `error(true)`, &out)
		st, _, err := co.Resume(nil, 0)
		if st != runtime.StatusErrRun {
			t.Fatalf("status = %d, want StatusErrRun", st)
		}
		var luaErr *runtime.Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("err = %v (%T), want a Lua error value", err, err)
		}
		if !luaErr.Value.IsTrue() {
			t.Errorf("error object = %v, want true (as-is)", luaErr.Value)
		}
	})
	t.Run("number", func(t *testing.T) {
		var out bytes.Buffer
		co := newCrossCoroutine(t, "e02.lua", `error(42)`, &out)
		st, _, err := co.Resume(nil, 0)
		if st != runtime.StatusErrRun {
			t.Fatalf("status = %d, want StatusErrRun", st)
		}
		var luaErr *runtime.Error
		if !errors.As(err, &luaErr) {
			t.Fatalf("err = %v (%T), want a Lua error value", err, err)
		}
		if luaErr.Value.Kind() != value.KindInt || luaErr.Value.Int() != 42 {
			t.Errorf("error object = %v, want 42 (as-is)", luaErr.Value)
		}
	})
}

func TestErrorInErrorHandlingDiscarded(t *testing.T) {
	// Probe e03: a FAILING xpcall handler inside the coroutine, result
	// discarded as a statement. The official prints `true` (the body
	// COMPLETES — the handler's error recursion ends at the luaD_errerr
	// ceiling and rides xpcall's own YPCALL frame recovery: precover +
	// finishpcallk) / `dead` (completed+drained — the library shape is
	// COR-006).
	var out bytes.Buffer
	co := newCrossCoroutine(t, "e03.lua",
		`xpcall(function() error("x") end, function() error("y") end)`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusOK || n != 0 || len(vals) != 0 {
		t.Fatalf("resume = (%d, %d, %v), want (StatusOK, 0, []) — the body completed", st, n, vals)
	}
}

func TestErrorInErrorHandlingReturned(t *testing.T) {
	// Probe e03b: the same failing handler, xpcall's result RETURNED. The
	// official prints `true\tfalse\terror in error handling` — the bare
	// luaD_errerr message (ldo.c:200-211: pushed undecorated, no errfunc
	// mechanism), placed by finishpcallk at the xpcall frame's recovery.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "e03b.lua",
		`return xpcall(function() error("x") end, function() error("y") end)`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusOK || n != 2 {
		t.Fatalf("resume = (%d, %d, %v), want (StatusOK, 2, [false, msg])", st, n, vals)
	}
	if !vals[0].IsFalse() {
		t.Errorf("result[0] = %v, want false (xpcall caught the error)", vals[0])
	}
	if !vals[1].IsString() || vals[1].Str() != "error in error handling" {
		t.Errorf("result[1] = %v, want the bare \"error in error handling\" (the official golden)", vals[1])
	}

	t.Run("succeeding handler decorates", func(t *testing.T) {
		// e03b's second coroutine: the official prints
		// `true\tfalse\tH:e03b.lua:9: x` — the handler's "H:" prefix over
		// error()'s own decoration. The body layout here puts error("x") on
		// chunk line 1 (the probe file's line 9 is its own layout), so the
		// decoration pins to this layout verbatim.
		var out2 bytes.Buffer
		co2 := newCrossCoroutine(t, "e03b.lua",
			"local ok, r = xpcall(function() error(\"x\") end, function(e) return \"H:\" .. tostring(e) end)\nreturn ok, r", &out2)
		st2, n2, vals2 := resumeStep(t, co2)
		if st2 != runtime.StatusOK || n2 != 2 {
			t.Fatalf("resume = (%d, %d, %v), want (StatusOK, 2, [false, \"H:...\"])", st2, n2, vals2)
		}
		if !vals2[0].IsFalse() {
			t.Errorf("result[0] = %v, want false (xpcall caught the error)", vals2[0])
		}
		if got, want := vals2[1].Str(), "H:e03b.lua:1: x"; got != want {
			t.Errorf("result[1] = %q, want %q (the handler result over the decoration)", got, want)
		}
	})
}

func TestResumeCompletedCoroutineDead(t *testing.T) {
	// Probe e05: a COMPLETED coroutine is dead for ANY nargs — the official
	// prints `false\tcannot resume dead coroutine` for both resume(co2) and
	// resume(co2, 99). The dead check is literally top - (func+1) == nargs
	// (ldo.c:867-869): the library's drain (auxresume's xmove, lcorolib.c:46)
	// is what brings the stack back to the base — the completed results are
	// gone and the relative count equals the resume's own nargs. The message
	// is likewise xmove'd off (lcorolib.c:50) before the next resume, so the
	// test drains it too.
	var out bytes.Buffer
	co := newCrossCoroutine(t, "e05.lua", `return 1`, &out)
	st, n, vals := resumeStep(t, co)
	if st != runtime.StatusOK || n != 1 || vals[0].Int() != 1 {
		t.Fatalf("resume#1 = (%d, %d, %v), want (StatusOK, 1, [1])", st, n, vals)
	}
	// Drain the result (the auxresume xmove shape).
	if err := co.SetTop(co.Top() - n); err != nil {
		t.Fatalf("drain: %v", err)
	}
	st2, _, _ := resumeStep(t, co) // nargs=0: the relative count is 0
	if st2 != runtime.StatusErrRun {
		t.Fatalf("resume#2 = %d, want StatusErrRun (dead)", st2)
	}
	if got, want := co.Get(co.Top()-1).Str(), "cannot resume dead coroutine"; got != want {
		t.Errorf("resume#2 message = %q, want %q", got, want)
	}
	// Drain the message (the library's one-value xmove, lcorolib.c:50), then
	// the nargs=99 shape: 99 values make the relative count equal 99 — the
	// check fires for ANY nargs (probe s01/e05).
	if err := co.SetTop(co.Top() - 1); err != nil {
		t.Fatalf("drain message: %v", err)
	}
	for i := range 99 {
		if err := co.Push(value.Int(int64(i))); err != nil {
			t.Fatalf("push arg: %v", err)
		}
	}
	st3, _, _ := co.Resume(nil, 99)
	if st3 != runtime.StatusErrRun {
		t.Fatalf("resume#3 = %d, want StatusErrRun (dead)", st3)
	}
	if got, want := co.Get(co.Top()-1).Str(), "cannot resume dead coroutine"; got != want {
		t.Errorf("resume#3 message = %q, want %q", got, want)
	}
}
