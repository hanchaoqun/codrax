package repl

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/worktree"
)

const loopSignalOwnerHelperEnv = "CODRAX_TEST_LOOP_SIGNAL_OWNER_HELPER"

// The REPL owns Ctrl+C and SIGTERM from the first command on, not only after a
// Run, direct turn or preparation armed its handler: one Ctrl+C at the first
// prompt warns and the REPL stays up; SIGTERM exits 143 after running the same
// cleanup hooks (helper processes such as MCP servers) the worktree handler
// runs.
func TestLoopOwnsSignalsFromFirstCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process SIGINT/SIGTERM acceptance is Unix-only")
	}
	if mode := os.Getenv(loopSignalOwnerHelperEnv); mode != "" {
		loopSignalOwnerHelper(t, mode)
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		mode, marker string
		exit         int
	}{{"interrupt", "LOOP SIGNAL SURVIVED", 0}, {"terminate", "LOOP CLEANUP HOOK RAN", 143}} {
		t.Run(test.mode, func(t *testing.T) {
			command := exec.Command(executable, "-test.run=^TestLoopOwnsSignalsFromFirstCommand$", "-test.count=1", "-test.timeout=20s")
			command.Env = append(os.Environ(), loopSignalOwnerHelperEnv+"="+test.mode)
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
			if code != test.exit || !strings.Contains(string(output), test.marker) {
				t.Fatalf("exit %d (want %d), marker %q missing or wrong\n%s", code, test.exit, test.marker, output)
			}
		})
	}
}

func loopSignalOwnerHelper(t *testing.T, mode string) {
	worktree.InstallSignalHandler() // as initApp does
	worktree.RegisterSignalCleanupHook(func() { fmt.Println("LOOP CLEANUP HOOK RAN") })
	self, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	pr, pw := io.Pipe()
	defer pw.Close()
	out := &hmc17ScriptOutput{changed: make(chan struct{}, 1)}
	r := New(Config{Runner: &replLogSignalRunner{}, In: pr, Out: out, Language: "en", Banner: "loop-signal-owner"})
	done := make(chan error, 1)
	go func() { done <- r.Loop() }()
	waitLoopOutput(t, out, "loop-signal-owner") // printed after Loop took ownership
	sig := os.Signal(os.Interrupt)
	if mode == "terminate" {
		sig = syscall.SIGTERM
	}
	if err := self.Signal(sig); err != nil {
		t.Fatal(err)
	}
	if mode == "terminate" {
		<-time.After(10 * time.Second) // the REPL handler exits the process first
		t.Fatalf("SIGTERM at the first prompt did not exit the REPL: %q", out.String())
	}
	waitLoopOutput(t, out, "Press Ctrl+C again within 2s")
	if _, err := io.WriteString(pw, "/exit\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("REPL did not exit on /exit: %q", out.String())
	}
	fmt.Println("LOOP SIGNAL SURVIVED")
}

func waitLoopOutput(t *testing.T, out *hmc17ScriptOutput, want string) {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for !strings.Contains(out.String(), want) {
		select {
		case <-out.changed:
		case <-deadline:
			t.Fatalf("output never contained %q: %q", want, out.String())
		}
	}
}
