package repl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/loginput"
	"github.com/hanchaoqun/codrax/internal/worktree"
)

const replLogSignalHelperEnv = "CODRAX_TEST_REPL_LOG_SIGNAL_HELPER"
const replLogSignalDirEnv = "CODRAX_TEST_REPL_LOG_SIGNAL_DIR"

// replLogSignalRunner can be canceled, as the production runner can, so the
// REPL arms its own signal handler.
type replLogSignalRunner struct {
	materialAwareRunner
	canceled atomic.Bool
}

func (r *replLogSignalRunner) Cancel(string)    { r.canceled.Store(true) }
func (r *replLogSignalRunner) IsCanceled() bool { return r.canceled.Load() }

// /log as the first REPL command, before any turn has armed the REPL's own
// signal handler. The REPL contract must hold there too: one Ctrl+C cancels
// /log and the REPL stays up; SIGTERM exits 143; a double tap exits 130. The
// helper holds preparation until the signal has canceled it, so no timing
// guess decides the outcome.
func TestPrepareAttachedLogFileFirstCommandSignals(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process SIGINT/SIGTERM acceptance is Unix-only")
	}
	if mode := os.Getenv(replLogSignalHelperEnv); mode != "" {
		replLogSignalHelper(t, mode, os.Getenv(replLogSignalDirEnv))
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		mode string
		exit int
	}{{"interrupt", 0}, {"terminate", 143}, {"double-interrupt", 130}} {
		t.Run(test.mode, func(t *testing.T) {
			command := exec.Command(executable, "-test.run=^TestPrepareAttachedLogFileFirstCommandSignals$", "-test.count=1", "-test.timeout=20s")
			// The helper may be ended by the signal exit, so it cannot clean
			// up its own temporary files: the parent owns the directory.
			command.Env = append(os.Environ(), replLogSignalHelperEnv+"="+test.mode, replLogSignalDirEnv+"="+t.TempDir())
			output, err := command.CombinedOutput()
			if strings.Contains(string(output), "DATA RACE") {
				t.Fatalf("race report in helper\n%s", output)
			}
			code := 0
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code = exitErr.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if code != test.exit {
				t.Fatalf("exit %d, want %d\n%s", code, test.exit, output)
			}
			if test.exit == 0 && !strings.Contains(string(output), "REPL LOG SIGNAL SURVIVED") {
				t.Fatalf("one Ctrl+C during the first /log did not leave the REPL running\n%s", output)
			}
		})
	}
}

func replLogSignalHelper(t *testing.T, mode, dir string) {
	worktree.InstallSignalHandler() // as initApp does
	path := filepath.Join(dir, "first.log")
	if err := os.WriteFile(path, []byte("first line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	canceled := false
	prepareREPLLogCatalog = func(ctx context.Context, _ []loginput.Input, _ loginput.Options) (*loginput.Catalog, error) {
		first := os.Signal(os.Interrupt)
		if mode == "terminate" {
			first = syscall.SIGTERM
		}
		if err := self.Signal(first); err != nil {
			return nil, err
		}
		<-ctx.Done()
		canceled = errors.Is(ctx.Err(), context.Canceled)
		if mode == "double-interrupt" {
			if err := self.Signal(os.Interrupt); err != nil {
				return nil, err
			}
		}
		if mode != "interrupt" {
			// Still preparing: SIGTERM or the double tap must exit now.
			<-time.After(10 * time.Second)
			return nil, fmt.Errorf("%s did not exit the REPL while /log was preparing", mode)
		}
		return nil, ctx.Err()
	}
	// The REPL signal goroutine writes to the same output (os.Stdout in
	// production), so the test output must be safe for concurrent writes.
	out := &hmc17ScriptOutput{changed: make(chan struct{}, 1)}
	r := New(Config{Runner: &replLogSignalRunner{}, In: strings.NewReader(""), Out: out, Language: "en"})
	r.prepareAttachedLogFile(path, false)
	if mode != "interrupt" {
		t.Fatalf("%s during /log did not exit the REPL: %q", mode, out.String())
	}
	if !canceled || !strings.Contains(out.String(), "context canceled") {
		t.Fatalf("Ctrl+C did not cancel /log preparation: canceled=%t out=%q", canceled, out.String())
	}
	fmt.Println("REPL LOG SIGNAL SURVIVED")
}
