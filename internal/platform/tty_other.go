//go:build !unix && !windows

package platform

import "os"

// IsTTY is the ISO C fallback arm of the official lua_stdin_is_tty
// (lua.c:424-427: "assume stdin is a tty"). The ADR-0009 target matrix is
// linux/darwin/windows only; a GOOS outside the matrix inherits the
// official's permissive assumption so the CLI still reaches its REPL
// instead of silently downgrading every interactive session to stdin
// script mode.
func IsTTY(f *os.File) bool { return true }
