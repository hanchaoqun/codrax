package repl

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/hanchaoqun/codrax/internal/worktree"
)

const (
	tracePrepExitingHelperEnv = "CODRAX_TEST_TRACE_PREP_EXITING_HELPER"
	tracePrepExitingDirEnv    = "CODRAX_TEST_TRACE_PREP_EXITING_DIR"
	tracePrepExitingInput     = "capture.systrace.gz"
)

// Once the process is terminating on a signal, the REPL keeps reading
// commands while cleanup runs. Trace preparation creates owned output whose
// rollback the exit would cut off, so it must refuse to start. Two ways in:
//   - refused-claim: a signal arrived before the REPL took signal ownership
//     and the dispatcher decided cleanup-and-exit;
//   - owner-exit: the REPL owns signals and its own handler decided to exit
//     (SIGTERM), and is still running cleanup within its bounded wait.
func TestLoadPreparedTraceRefusesWhileProcessIsExiting(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process SIGINT/SIGTERM acceptance is Unix-only")
	}
	if mode := os.Getenv(tracePrepExitingHelperEnv); mode != "" {
		tracePrepExitingHelper(t, mode, os.Getenv(tracePrepExitingDirEnv))
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"refused-claim", "owner-exit"} {
		t.Run(mode, func(t *testing.T) {
			// The helper is ended by the signal exit, so it cannot clean up
			// its own temporary files: the parent owns the directory.
			dir := t.TempDir()
			writeGzipTraceInput(t, filepath.Join(dir, tracePrepExitingInput))
			command := exec.Command(executable, "-test.run=^TestLoadPreparedTraceRefusesWhileProcessIsExiting$", "-test.count=1", "-test.timeout=20s")
			command.Env = append(os.Environ(), tracePrepExitingHelperEnv+"="+mode, tracePrepExitingDirEnv+"="+dir)
			output, err := command.CombinedOutput()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.Success() || !strings.Contains(string(output), "TRACE PREP REFUSED") {
				t.Fatalf("trace preparation started while the process was exiting: %v\n%s", err, output)
			}
			if strings.Contains(string(output), "DATA RACE") {
				t.Fatalf("race report in helper\n%s", output)
			}
			var leftovers []string
			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err == nil && path != dir && d.Name() != tracePrepExitingInput {
					leftovers = append(leftovers, path)
				}
				return nil
			})
			if len(leftovers) != 0 {
				t.Fatalf("preparation output created while exiting: %v\n%s", leftovers, output)
			}
		})
	}
}

// A gzip input is decoded into owned output by traceinput.Begin, so a guard
// that ran only after Begin would leave files behind.
func writeGzipTraceInput(t *testing.T, path string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := gzip.NewWriter(file)
	for i := 0; i < 64; i++ {
		fmt.Fprintf(zw, "  render-%d [000] ..... 10.%06d: sched_switch: prev_comm=a prev_pid=%d prev_prio=120 prev_state=S ==> next_comm=b next_pid=%d next_prio=120\n", 100+i, i, 100+i, 200+i)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func tracePrepExitingHelper(t *testing.T, mode, dir string) {
	entered, hold := make(chan struct{}), make(chan struct{})
	worktree.InstallSignalHandler() // as initApp does
	worktree.RegisterSignalCleanupHook(func() {
		close(entered)
		<-hold // cleanup still running (e.g. MCP servers shutting down)
	})
	out := &hmc17ScriptOutput{changed: make(chan struct{}, 1)}
	r := New(Config{Runner: &replLogSignalRunner{}, Out: out, Language: "en", RuntimeAnchor: filepath.Join(dir, "runtime")})
	first := os.Signal(os.Interrupt)
	if mode == "owner-exit" {
		r.installCancelSignalHandler() // the REPL owns signals, as from Loop start
		first = syscall.SIGTERM
	}
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := self.Signal(first); err != nil {
		t.Fatal(err)
	}
	<-entered // the exit is decided and cleanup is running
	err = r.loadPreparedTrace(filepath.Join(dir, tracePrepExitingInput))
	if err == nil || !strings.Contains(err.Error(), "exiting") {
		t.Fatalf("trace preparation was not refused: %v", err)
	}
	fmt.Println("TRACE PREP REFUSED")
	close(hold)
	select {} // the signal exit terminates the process
}
