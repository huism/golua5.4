package bytecode

import (
	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/internal/value"
)

// GC-001: *Proto is the runtime's GC-facing prototype view (runtime.GCProto).
// The import direction bytecode -> runtime is the allowed one (runtime never
// imports bytecode — see runtime.ProtoInfo's comment), so the collector
// reaches a prototype's constant table and nested prototypes through this
// interface instead of the concrete type.
var (
	_ runtime.ProtoInfo = (*Proto)(nil)
	_ runtime.GCProto   = (*Proto)(nil)
)

// GCLiterals returns the prototype's constant table — the official k[] arm
// of traverseproto (lgc.c:570-590: the literals are marked values; the
// proto object itself is not chained in GC-001, a registered deviation).
func (p *Proto) GCLiterals() []value.Value { return p.K }

// GCChildProtos returns the nested prototypes — the official p[] arm
// (lgc.c:580-586: traverseproto recurses into every nested proto).
func (p *Proto) GCChildProtos() []runtime.ProtoInfo {
	out := make([]runtime.ProtoInfo, len(p.P))
	for i, sub := range p.P {
		out[i] = sub
	}
	return out
}
