package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// HMC §378 RE-B1 rung (cap), R-378-7 §3: a trace file is named by its file
// name only when that name names no other file the answer may cite. These
// pins run the public finalizer entry on the rule state with a repository
// file, and then a work-directory file, carrying the capture's file name: the
// request must keep the capture's full path in its rows, state no trace file
// for that name, and register nothing for answer ingest. They also pin that a
// dispatch forgets the trace file names an earlier request stated.

// ruleStateCapture is the capture the rule state's records address, with its
// file name; the state's own request states that name (checked below).
func ruleStateCapture(t *testing.T, ctx *types.AgentContext) (string, string) {
	t.Helper()
	path := ""
	for _, record := range answerDocObservationLedger(ctx).Records {
		if record.SourceRef.Kind == types.ObservationSourceRuntimeArtifact && record.SourceRef.Path != "" {
			if path != "" && path != record.SourceRef.Path {
				t.Fatalf("fixture: the rule state addresses two captures: %q, %q", path, record.SourceRef.Path)
			}
			path = record.SourceRef.Path
		}
	}
	if path == "" {
		t.Fatal("fixture: the rule state addresses no capture")
	}
	return filepath.Base(path), path
}

func TestFinalizerRequestKeepsTheFullPathOfACaptureWhoseFileNameNamesAnotherFile(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	// Control: without a namesake the rule state's request states the name.
	control := dynamicContextRuleState(t)
	controlName, _ := ruleStateCapture(t, control)
	if statement, _ := readIdentityStatement(t, dispatchFinalizerIdentity(t, control, sk, dynamicContextRoomyWindow, false).dynamic); statement.files[controlName] == "" {
		t.Fatalf("fixture: the rule state's request does not state %q: %v", controlName, statement.files)
	}
	for _, root := range []string{"repository", "work directory"} {
		t.Run(root, func(t *testing.T) {
			ctx := dynamicContextRuleState(t)
			name, path := ruleStateCapture(t, ctx)
			repo, work := t.TempDir(), t.TempDir()
			ctx.RepoRoot, ctx.WorkDir = repo, work
			dir := repo
			if root == "work directory" {
				dir = work
			}
			if err := os.WriteFile(filepath.Join(dir, name), []byte("not the capture\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			run := dispatchFinalizerIdentity(t, ctx, sk, dynamicContextRoomyWindow, false)
			if run.sent != 1 {
				t.Fatalf("fixture: the request was not captured: %v", run.err)
			}
			statement, body := readIdentityStatement(t, run.dynamic)
			if _, stated := statement.files[name]; stated {
				t.Fatalf("the unit names the capture %q although a %s file has that name", name, root)
			}
			if !strings.Contains(body, path) {
				t.Fatalf("the rows no longer carry the capture's full path %q", path)
			}
			if _, ok := ctx.Mutable.AnswerRequestTraceFile(name); ok {
				t.Fatalf("the name %q is registered for answer ingest although a %s file has that name", name, root)
			}
		})
	}
}

func TestFinalizerDispatchForgetsTheTraceFilesAnEarlierRequestStated(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	ctx := dynamicContextRuleState(t)
	name, _ := ruleStateCapture(t, ctx)
	if run := dispatchFinalizerIdentity(t, ctx, sk, dynamicContextRoomyWindow, false); run.sent != 1 {
		t.Fatalf("fixture: %v", run.err)
	}
	if _, ok := ctx.Mutable.AnswerRequestTraceFile(name); !ok {
		t.Fatalf("fixture: the first request must register %q", name)
	}
	// The next dispatch of the same session states nothing: the names the
	// earlier request stated no longer resolve a citation.
	if run := dispatchFinalizerIdentity(t, ctx, sk, dynamicContextRoomyWindow, true); run.sent != 1 {
		t.Fatalf("fixture: %v", run.err)
	}
	if path, ok := ctx.Mutable.AnswerRequestTraceFile(name); ok {
		t.Fatalf("a dispatch that stated no trace file still resolves %q to %q", name, path)
	}
	if ctx.AnswerRequestIdentity != nil {
		t.Fatal("a dispatch without a table left the earlier table on the context")
	}
}
