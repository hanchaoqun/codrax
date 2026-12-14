package worktree

import (
	"context"
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
)

// restoreSignalOwnerState restores the lifetime owner and the exit latch for
// in-process tests; only the dispatcher sets the latch in production.
func restoreSignalOwnerState(t *testing.T) {
	t.Helper()
	signalScopesMu.Lock()
	owner, exit := signalOwner, signalExitDecided
	signalScopesMu.Unlock()
	t.Cleanup(func() {
		signalScopesMu.Lock()
		signalOwner, signalExitDecided = owner, exit
		signalScopesMu.Unlock()
	})
}

// The lifetime owner receives every signal, including one that also cancels a
// scope; with no owner and no scope the signal takes the exit path.
func TestClaimSignalOwnerReceivesEverySignal(t *testing.T) {
	restoreSignalOwnerState(t)
	signalScopesMu.Lock()
	signalOwner, signalExitDecided = nil, false
	signalScopesMu.Unlock()

	ch := make(chan os.Signal, 4)
	if !ClaimSignalOwner(ch) {
		t.Fatal("claim refused with no exit decision")
	}
	if !signalOwnedElsewhere(syscall.SIGINT) {
		t.Fatal("owned signal took the exit path")
	}
	// The forward is a send under the owner lock before the decision
	// returns, so the signal is already in ch.
	if got := receiveNow(ch); got != syscall.SIGINT {
		t.Fatalf("owner received %v, want SIGINT", got)
	}
	ctx, release := ClaimSignalScope(context.Background())
	defer release()
	if !signalOwnedElsewhere(syscall.SIGTERM) || !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("scope not canceled alongside the owner: %v", ctx.Err())
	}
	if got := receiveNow(ch); got != syscall.SIGTERM {
		t.Fatalf("owner did not also receive the scope's signal: %v", got)
	}

	signalScopesMu.Lock()
	signalOwner = nil
	signalScopesMu.Unlock()
	release()
	if signalOwnedElsewhere(syscall.SIGINT) {
		t.Fatal("unowned signal must take the exit path")
	}
	if ClaimSignalOwner(ch) {
		t.Fatal("owner claimed after the exit decision")
	}
}

// A signal delivered just as the REPL takes lifetime ownership, read by the
// dispatcher but not yet decided, must reach the new owner (or take the exit
// path), never be consumed by no one. A suppression flag plus a separately
// registered subscriber lost exactly this signal.
func TestClaimSignalOwnerArmWindowDoesNotSwallow(t *testing.T) {
	runSignalScopeHelper(t, "owner-arm-window", func(out string, err error) {
		if err != nil || !strings.Contains(out, "SIGOWNER RECEIVED terminated") {
			t.Fatalf("signal delivered while the owner registered was lost: %v\n%s", err, out)
		}
	})
}

func receiveNow(ch chan os.Signal) os.Signal {
	select {
	case sig := <-ch:
		return sig
	default:
		return nil
	}
}

// TestCleanActiveSessions_ExportedSurface verifies the public
// CleanActiveSessions wrapper exists for the REPL's exit-path
// cleanup. Empty active-session map → no-op (no panic). The actual
// cleanup machinery is exercised by TestDiscard / TestCreate elsewhere.
func TestCleanActiveSessions_ExportedSurface(t *testing.T) {
	clearActiveSessions(t)
	CleanActiveSessions() // no panic on empty map
}
