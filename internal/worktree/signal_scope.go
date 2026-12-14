package worktree

import (
	"context"
	"os"
	"sync"
)

// Signal ownership scopes.
//
// A scope gives a bounded piece of work (for example a CLI trace or log
// preparation whose rollback runs in defers) sole ownership of SIGINT /
// SIGTERM. Every signal is read once, by the one package dispatcher, and is
// decided once under signalScopesMu: while any scope is registered the signal
// cancels the registered scopes and is consumed; it never also reaches the
// cleanup-and-exit path. A scope therefore cannot observe a signal and then
// release before the dispatcher has decided it, which is the race a separate
// signal.NotifyContext subscriber plus a suppression flag had: the flag was
// read when the dispatcher goroutine was scheduled, not when the signal was
// delivered, so a signal the scope had already handled could still exit the
// process after the scope cleared the flag.
//
// A signal the dispatcher reads after the last scope released was not seen by
// any scope; it takes the normal path (REPL suppression, else cleanup and
// exit), after the scope's own work and defers have completed.
var (
	signalScopesMu  sync.Mutex
	signalScopes    = map[uint64]context.CancelFunc{}
	signalScopeNext uint64
)

// ClaimSignalScope returns a context that is canceled when SIGINT or SIGTERM
// arrives while the scope is registered, and a release function the caller
// must call (typically deferred) once its work, including any rollback, has
// returned. release is idempotent and also cancels the context.
//
// ClaimSignalScope installs the package signal handler if it is not installed
// yet, so the scope's signals always come from the one dispatcher.
func ClaimSignalScope(parent context.Context) (context.Context, func()) {
	if parent == nil {
		parent = context.Background()
	}
	InstallSignalHandler()
	ctx, cancel := context.WithCancel(parent)
	signalScopesMu.Lock()
	signalScopeNext++
	id := signalScopeNext
	signalScopes[id] = cancel
	signalScopesMu.Unlock()
	var once sync.Once
	return ctx, func() {
		once.Do(func() {
			signalScopesMu.Lock()
			delete(signalScopes, id)
			signalScopesMu.Unlock()
			cancel()
		})
	}
}

// signalOwnedElsewhere decides one signal read by the package dispatcher. It
// returns true when the signal belongs to a registered scope (which it cancels)
// or to the REPL (suppression), and false when the caller must run cleanup and
// terminate.
func signalOwnedElsewhere(_ os.Signal) bool {
	signalScopesMu.Lock()
	defer signalScopesMu.Unlock()
	if len(signalScopes) > 0 {
		for _, cancel := range signalScopes {
			cancel()
		}
		return true
	}
	// When the REPL is alive it owns the signal disposition (one Ctrl+C =
	// cancel current Run, double-tap = exit) and drives worktree cleanup on
	// its own exit paths via CleanActiveSessions.
	return signalHandlerSuppressed.Load()
}
