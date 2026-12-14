package worktree

import (
	"context"
	"os"
	"sync"
)

// Signal ownership.
//
// Every SIGINT/SIGTERM is read once, by the one package dispatcher, and is
// decided once under signalScopesMu. Two kinds of owner register under that
// lock:
//
//   - A scope (ClaimSignalScope) gives a bounded piece of work (for example a
//     CLI trace or log preparation whose rollback runs in defers) ownership
//     until it releases: the signal cancels every registered scope.
//   - The lifetime owner (ClaimSignalOwner, the REPL) receives every signal
//     for the rest of the process and implements its own cancel / exit paths.
//
// A signal that reaches neither runs cleanup hooks, discards active worktree
// sessions and terminates the process. Because the decision and the
// registrations share one lock, an owner can neither miss a signal read after
// it registered nor see one the dispatcher already decided differently. This
// replaces a suppression flag plus separate signal.NotifyContext subscribers,
// where the flag was read when the dispatcher goroutine was scheduled, not
// when the signal was delivered: a signal a scope had already handled could
// still exit the process after the scope cleared the flag, and a signal
// delivered as the REPL set the flag could be consumed by no one.
//
// A signal the dispatcher reads after the last scope released was not seen by
// any scope; it takes the normal path, after the scope's own work and defers
// have completed. The exit decision is latched under the same lock: once the
// dispatcher has chosen cleanup-and-exit it never reads another signal, so a
// scope claimed after that decision is returned already canceled and starts
// no owned work the termination would cut off (the window lasts as long as
// the cleanup hooks run).
var (
	signalScopesMu    sync.Mutex
	signalScopes      = map[uint64]context.CancelFunc{}
	signalScopeNext   uint64
	signalOwner       chan<- os.Signal
	signalExitDecided bool
)

// ClaimSignalOwner makes ch the lifetime owner of SIGINT/SIGTERM: every
// signal the dispatcher reads from now on is forwarded to ch (a non-blocking
// send, as os/signal does; size ch for the expected rate) instead of running
// cleanup-and-exit; registered scopes are still canceled as well. The owner
// implements its own exit paths and runs RunSignalCleanupHooks and
// CleanActiveSessions on them. A later claim replaces the owner. It returns
// false, registering nothing, when the process is already terminating on an
// earlier signal.
func ClaimSignalOwner(ch chan<- os.Signal) bool {
	InstallSignalHandler()
	signalScopesMu.Lock()
	defer signalScopesMu.Unlock()
	if signalExitDecided {
		return false
	}
	signalOwner = ch
	return true
}

// ClaimSignalScope returns a context that is canceled when SIGINT or SIGTERM
// arrives while the scope is registered, and a release function the caller
// must call (typically deferred) once its work, including any rollback, has
// returned. release is idempotent and also cancels the context. When the
// process is already terminating on an earlier signal the context is returned
// canceled.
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
	if signalExitDecided {
		signalScopesMu.Unlock()
		cancel()
		return ctx, func() {}
	}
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
// cancels every registered scope and forwards the signal to the lifetime
// owner, and returns true when either exists; otherwise it latches the exit
// decision (later claims start canceled) and returns false: the caller runs
// cleanup and terminates.
func signalOwnedElsewhere(sig os.Signal) bool {
	signalScopesMu.Lock()
	defer signalScopesMu.Unlock()
	owned := false
	for _, cancel := range signalScopes {
		cancel()
		owned = true
	}
	if signalOwner != nil {
		select {
		case signalOwner <- sig:
		default:
		}
		owned = true
	}
	if !owned {
		signalExitDecided = true
	}
	return owned
}
