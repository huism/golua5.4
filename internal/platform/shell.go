package platform

// Proc is the spawned shell child process behind a popen handle (the
// official's FILE* pair: the pipe end and the process behind it). Wait
// blocks until the child exits and reports the status luaL_execresult
// consumes (lauxlib.c:288-301) — (stat, what): what is "exit" or, on the
// POSIX arm, "signal" (l_inspectstat, lauxlib.c:266-284 maps
// WIFEXITED/WIFSIGNALED); the Windows arm passes the exit code through
// (the no-op l_inspectstat).
type Proc interface {
	Wait() (stat int, what string, err error)
}
