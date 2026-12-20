package compiler

import "github.com/huism/golua54/internal/bytecode"

// Line-info emission rules (official lcode.c:317-396 + ldebug.h:27-35).
//
// Every code word — including OP_EXTRAARG words — carries one lineinfo
// byte: the delta from the previously saved line when it fits, or the
// ABSLINEINFO sentinel pointing at an absolute anchor in abslineinfo.
// Anchors are forced when the delta does not fit a byte (|delta| >=
// LIMLINEDIFF = 0x80) or after MAXIWTHABS = 128 instructions, which is
// what makes the runtime line lookup O(1)-ish (luaG_getfuncline estimates
// the anchor at pc/MAXIWTHABS and walks forward — bytecode.Proto.LineAt,
// CMP-001).
const (
	limLineDiff = 0x80 // official LIMLINEDIFF (lcode.c:320)
	maxIwthabs  = 128  // official MAXIWTHABS (ldebug.h:35)
)

// saveLineInfo stamps the line info of the instruction just emitted
// (official savelineinfo, lcode.c:330-352). pc is the last instruction
// coded (fs->pc - 1).
//
// The official condition `abs(linedif) >= LIMLINEDIFF || fs->iwthabs++ >=
// MAXIWTHABS` short-circuits: the increment runs only when the delta fits.
// Because the absolute branch resets iwthabs to 1 anyway, the increment is
// unobservable there, so the plain transcription below is equivalent.
func (fs *FuncState) saveLineInfo(line int) {
	f := fs.f
	linedif := line - fs.previousline
	pc := len(f.Code) - 1 // last instruction coded
	if absInt(linedif) >= limLineDiff || fs.iwthabs >= maxIwthabs {
		f.AbsLineInfo = append(f.AbsLineInfo, bytecode.AbsLineInfo{Pc: pc, Line: line})
		f.LineInfo[pc] = bytecode.AbslineInfoSentinel // signal absolute info
		fs.iwthabs = 1                                // restart counter
	} else {
		f.LineInfo[pc] = int8(linedif)
		fs.iwthabs++
	}
	fs.previousline = line // last line saved
}

// removeLastLineInfo removes the line information of the last instruction
// (official removelastlineinfo, lcode.c:354-371). For a relative entry the
// saved previous line is rolled back and the iwthabs count undone; for an
// absolute entry the anchor is popped and iwthabs pushed above its max so
// the replacing instruction also gets absolute info.
func (fs *FuncState) removeLastLineInfo() {
	f := fs.f
	pc := len(f.Code) - 1
	if f.LineInfo[pc] != bytecode.AbslineInfoSentinel { // relative line info?
		fs.previousline -= int(f.LineInfo[pc]) // correct last line saved
		fs.iwthabs--                           // undo previous increment
	} else { // absolute line information
		// Official: lua_assert(f->abslineinfo[nabslineinfo-1].pc == pc)
		f.AbsLineInfo = f.AbsLineInfo[:len(f.AbsLineInfo)-1]
		fs.iwthabs = maxIwthabs + 1 // force next line info to be absolute
	}
}

// removeLastInstruction removes the last emitted instruction, correcting
// line info accordingly (official removelastinstruction, lcode.c:373-381).
// Officially used by codenot to cancel a previous OP_NOT (CMP-004); the
// guard below is defensive (the official would underflow).
func (c *Compiler) removeLastInstruction() {
	if c.err != nil {
		return
	}
	fs := c.fs
	if len(fs.f.Code) == 0 {
		return
	}
	fs.removeLastLineInfo()
	fs.f.Code = fs.f.Code[:len(fs.f.Code)-1]
	fs.f.LineInfo = fs.f.LineInfo[:len(fs.f.LineInfo)-1]
}

// absInt is |i| without math package round-trips.
func absInt(i int) int {
	if i < 0 {
		return -i
	}
	return i
}
