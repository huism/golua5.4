package vm

import (
	"testing"

	"github.com/huism/golua54/internal/table"
	"github.com/huism/golua54/internal/value"
)

// GC-001 end-to-end checks through the real VM: tables created by
// OP_NEWTABLE join the group (design D wiring in exec_table.go) and their
// contents are reachable through stack roots; literals survive via the
// LOADK->stack path and via the closure->GCProto->k[] traversal arm.

func TestVMTableJoinsGroupAndContentsSurvive(t *testing.T) {
	src := "local t = {a = \"v\"}\nreturn t\n"
	L, idx, err := runCompiled(t, "@gcvm.lua", src, nil)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	tv := L.Get(idx)
	tbl, ok := table.AsTable(tv)
	if !ok {
		t.Fatal("chunk did not return a table")
	}
	if !tbl.GCAccounted() {
		t.Error("VM table not chained (OP_NEWTABLE must Join the group, GC-001 design D)")
	}
	// The table object is rooted by its stack slot; the value "v" must
	// survive the collect through the table arm (lazy net chains it on
	// first sighting).
	L.Collect()
	got := tbl.Get(value.Str("a"))
	if !got.IsString() || got.Str() != "v" {
		t.Fatalf("t.a = %v, want \"v\"", got.Kind())
	}
	if !got.Object().GC.IsLinked() {
		t.Error("table value collected while the table itself is rooted")
	}
	// Ledger stability across a second collect (the string-key
	// reconstruction churn nets out: last cycle's reconstruction is swept
	// as this cycle's is linked).
	before := L.GCGroup().Ledger.Total()
	L.Collect()
	if after := L.GCGroup().Ledger.Total(); after != before {
		t.Errorf("ledger unstable across collects: %d -> %d", before, after)
	}
}

func TestVMLoadkLiteralSurvivesCollect(t *testing.T) {
	// The literal object IS the proto's K entry (OP_LOADK copies the
	// value, not a fresh string): the result slot roots it, so the lazy
	// net chains the K object itself.
	L, idx, main := compileChunk(t, "@gclit.lua", "return \"hello\"\n", nil)
	var litObj *value.Object
	for _, kv := range main.K {
		if kv.IsString() && kv.Str() == "hello" {
			litObj = kv.Object()
		}
	}
	if litObj == nil {
		t.Fatal(`literal "hello" not found in the main proto's K`)
	}
	if err := runChunk(L, idx); err != nil {
		t.Fatalf("run: %v", err)
	}
	L.Collect()
	if !litObj.GC.IsLinked() {
		t.Error("chunk literal collected while the result is rooted (LOADK -> stack -> lazy net)")
	}
}

func TestVMClosureProtoLiteralsTraversed(t *testing.T) {
	// The returned closure is rooted by its result slot; the collector's
	// function arm walks Closure.Proto through runtime.GCProto (the real
	// bytecode.Proto — traverseproto's k[] arm, lgc.c:570-590).
	L, idx, main := compileChunk(t, "@gcfun.lua", "return function() return \"inner\" end\n", nil)
	var inner *value.Object
	for _, sub := range main.P {
		for _, kv := range sub.K {
			if kv.IsString() && kv.Str() == "inner" {
				inner = kv.Object()
			}
		}
	}
	if inner == nil {
		t.Fatal(`literal "inner" not found in a nested proto`)
	}
	if err := runChunk(L, idx); err != nil {
		t.Fatalf("run: %v", err)
	}
	L.Collect()
	if !inner.GC.IsLinked() {
		t.Error("nested-proto literal collected (closure arm must traverse GCProto literals)")
	}
}
