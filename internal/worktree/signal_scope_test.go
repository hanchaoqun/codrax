package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func signalScopeCount() int {
	signalScopesMu.Lock()
	defer signalScopesMu.Unlock()
	return len(signalScopes)
}

// A signal decided while a scope is registered cancels the scope and is
// consumed; after release the same decision falls back to the normal path.
func TestClaimSignalScopeDecidesEachSignalOnce(t *testing.T) {
	restoreSignalOwnerState(t)
	signalScopesMu.Lock()
	signalOwner, signalExitDecided = nil, false
	signalScopesMu.Unlock()

	ctx, release := ClaimSignalScope(context.Background())
	if ctx.Err() != nil {
		t.Fatalf("scope canceled before any signal: %v", ctx.Err())
	}
	if !signalOwnedElsewhere(syscall.SIGINT) {
		t.Fatal("signal read while a scope is registered must be consumed by the scope")
	}
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatalf("scope not canceled by its signal: %v", ctx.Err())
	}
	release()
	release() // idempotent
	if n := signalScopeCount(); n != 0 {
		t.Fatalf("release left %d scope(s) registered", n)
	}
	if signalOwnedElsewhere(syscall.SIGTERM) {
		t.Fatal("signal read after release must take the cleanup-and-exit path")
	}
	late, releaseLate := ClaimSignalScope(context.Background())
	defer releaseLate()
	if !errors.Is(late.Err(), context.Canceled) || signalScopeCount() != 0 {
		t.Fatalf("scope claimed after the exit decision must start canceled and unregistered: err=%v scopes=%d", late.Err(), signalScopeCount())
	}
}

// Releasing one scope leaves the other registered and uncanceled.
func TestClaimSignalScopeReleaseIsPerScope(t *testing.T) {
	a, releaseA := ClaimSignalScope(context.Background())
	b, releaseB := ClaimSignalScope(context.Background())
	defer releaseB()
	releaseA()
	if !errors.Is(a.Err(), context.Canceled) {
		t.Fatalf("released scope context still live: %v", a.Err())
	}
	if b.Err() != nil {
		t.Fatalf("releasing one scope canceled another: %v", b.Err())
	}
	if n := signalScopeCount(); n != 1 {
		t.Fatalf("scopes registered = %d, want 1", n)
	}
}

// The dispatcher is held after it has read the signal and before it decides
// it — the window in which a separate subscriber could already have canceled
// the scope and released. The scope must not see the signal on its own, and
// once the dispatcher decides, the process must not exit.
func TestClaimSignalScopeLateDispatcherDoesNotExit(t *testing.T) {
	runSignalScopeHelper(t, "late-dispatch", func(out string, err error) {
		if err != nil || !strings.Contains(out, "SIGSCOPE RELEASED") {
			t.Fatalf("late dispatcher exited the process after the scope consumed its signal: %v\n%s", err, out)
		}
	})
}

// A scope claimed while the dispatcher is already running cleanup for an
// unowned signal could never be canceled (the dispatcher reads no further
// signal) and would be cut off by the termination; it must start canceled.
func TestClaimSignalScopeAfterExitDecisionStartsCanceled(t *testing.T) {
	runSignalScopeHelper(t, "claim-after-exit", func(out string, err error) {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.Success() || !strings.Contains(out, "SIGSCOPE BORN CANCELED") {
			t.Fatalf("scope claimed after the exit decision was granted live: %v\n%s", err, out)
		}
	})
}

// A signal nobody owns still runs cleanup hooks and terminates.
func TestClaimSignalScopeUnownedSignalStillExits(t *testing.T) {
	runSignalScopeHelper(t, "after-release", func(out string, err error) {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.Success() || !strings.Contains(out, "SIGSCOPE CLEANUP") {
			t.Fatalf("unowned signal did not run cleanup and terminate: %v\n%s", err, out)
		}
	})
}

const signalScopeHelperKey = "CODRAX_TEST_SIGNAL_SCOPE_HELPER"

func runSignalScopeHelper(t *testing.T, mode string, check func(string, error)) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("self-signal subprocess regression is Unix-only")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(executable, "-test.run=^TestSignalScopeHelperProcess$", "-test.count=1", "-test.timeout=20s")
	command.Env = append(os.Environ(), signalScopeHelperKey+"="+mode)
	var out bytes.Buffer
	command.Stdout, command.Stderr = &out, &out
	runErr := command.Run()
	if strings.Contains(out.String(), "DATA RACE") {
		t.Fatalf("race report in helper\n%s", out.String())
	}
	check(out.String(), runErr)
}

func TestSignalScopeHelperProcess(t *testing.T) {
	mode := os.Getenv(signalScopeHelperKey)
	if mode == "" {
		t.Skip("helper process only")
	}
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	switch mode {
	case "late-dispatch":
		entered, gate := make(chan struct{}), make(chan struct{})
		beforeSignalDispatch = func() {
			close(entered)
			<-gate
		}
		InstallSignalHandler()
		ctx, release := ClaimSignalScope(context.Background())
		if err := self.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		<-entered
		// While the dispatcher is held, nothing else may cancel the scope.
		// A separate subscriber would do so within this window; the wait can
		// only miss such a subscriber under extreme load, never fail the
		// one-dispatcher design.
		select {
		case <-ctx.Done():
			t.Fatalf("scope saw the signal before the dispatcher decided it: %v", ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
		close(gate)
		<-ctx.Done()
		release()
		fmt.Println("SIGSCOPE RELEASED")
	case "after-release":
		RegisterSignalCleanupHook(func() { fmt.Println("SIGSCOPE CLEANUP") })
		_, release := ClaimSignalScope(context.Background())
		release()
		if err := self.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		<-time.After(10 * time.Second) // the dispatcher terminates the process first
		t.Fatal("SIGSCOPE SURVIVED an unowned signal")
	case "claim-after-exit":
		entered, hold := make(chan struct{}), make(chan struct{})
		RegisterSignalCleanupHook(func() {
			close(entered)
			<-hold // cleanup still running (e.g. helper processes shutting down)
		})
		InstallSignalHandler()
		if err := self.Signal(os.Interrupt); err != nil {
			t.Fatal(err)
		}
		<-entered
		ctx, release := ClaimSignalScope(context.Background())
		if ctx.Err() == nil {
			t.Fatal("SIGSCOPE LIVE: scope granted after the exit decision")
		}
		release()
		fmt.Println("SIGSCOPE BORN CANCELED")
		close(hold)
		<-time.After(10 * time.Second) // the dispatcher terminates the process first
		t.Fatal("SIGSCOPE SURVIVED after the exit decision")
	case "owner-arm-window":
		entered, gate := make(chan struct{}), make(chan struct{})
		beforeSignalDispatch = func() {
			close(entered)
			<-gate
		}
		InstallSignalHandler()
		if err := self.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		<-entered // read by the dispatcher, not decided yet
		ch := make(chan os.Signal, 4)
		if !ClaimSignalOwner(ch) {
			t.Fatal("owner claim refused")
		}
		close(gate)
		select {
		case sig := <-ch:
			fmt.Println("SIGOWNER RECEIVED", sig)
		case <-time.After(10 * time.Second):
			t.Fatal("SIGOWNER SWALLOWED: no owner saw the SIGTERM")
		}
	default:
		t.Fatalf("unknown helper mode %q", mode)
	}
}
