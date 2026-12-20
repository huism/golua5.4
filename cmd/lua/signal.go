package main

import (
	"os"
	"os/signal"
	"sync"

	"github.com/huism/golua54/internal/runtime"
	"github.com/huism/golua54/lua"
)

// installInterrupt mirrors docall's setsignal(SIGINT, laction) pair
// (lua.c:157-159): inside the window the first SIGINT installs the
// official lstop-equivalent hook — the runtime.InterruptedError sentinel
// through the group's interrupt cell (interrupt.go's seam, the CLI's
// counterpart of lua_sethook(globalL, lstop, ...)) — and a second SIGINT
// unregisters the channel so the Go runtime's default disposition
// (process death by signal) takes over. That is the official SIG_DFL
// mirror: laction resets SIGINT to SIG_DFL immediately (lua.c:120-125),
// so a second Ctrl-C kills the official interpreter too.
//
// The returned teardown closes the window: it stops the channel and
// clears the hook. Outside the window — the REPL prompt reads, the gaps
// between docalls — no Notify is registered, so SIGINT falls through to
// the runtime default, exactly the official SIG_DFL caliber outside
// docall (a Ctrl-C at an empty prompt kills both interpreters).
//
// The mutex serializes the signal goroutine's hook install against the
// teardown's clear: when the goroutine wins the lock it installs the
// sentinel while the call is still live; when the teardown wins, the
// goroutine returns without touching the cell (the official SIG_DFL
// window is closed and laction can no longer run).
//
// Registered divergence (ADR-0010's group-shared cell): the official hook
// lands on the main thread only (globalL), so a coroutine's own infinite
// loop is not interruptible in the official while it runs; golua54's cell
// is group-wide and reaches coroutines as well.
func installInterrupt(s *lua.State) func() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt)
	done := make(chan struct{})
	var mu sync.Mutex
	finished := false
	go func() {
		select {
		case <-ch:
			mu.Lock()
			defer mu.Unlock()
			if finished {
				return // teardown won: the official SIG_DFL window is closed
			}
			// One shot, like laction's SIG_DFL reset: further SIGINTs
			// reach the runtime default disposition.
			signal.Stop(ch)
			s.L.SetInterrupt(func() error { return runtime.InterruptedError{} })
		case <-done:
		}
	}()
	return func() {
		mu.Lock()
		finished = true
		mu.Unlock()
		close(done)
		signal.Stop(ch)
		s.L.SetInterrupt(nil)
	}
}
