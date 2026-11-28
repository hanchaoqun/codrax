package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// HMC §378 RE-B1 rung (cap), R-378-7 §3: a trace file's name stands for the
// capture only when it names no other file under the repository or the work
// directory. The capture itself lying at <root>/<name> is not another file,
// and a directory of that name is not a file the answer can cite.
func TestTraceFileNameNamesAnotherFileButNeverTheCaptureItself(t *testing.T) {
	repo, work := t.TempDir(), t.TempDir()
	capture := filepath.Join(work, identityTestLabel)
	if err := os.WriteFile(capture, []byte("# capture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if TraceFileNameNamesAnotherFile(identityTestLabel, capture, repo, work) {
		t.Fatal("the capture itself in the work directory is not another file of its name")
	}
	if err := os.Mkdir(filepath.Join(repo, identityTestLabel), 0o700); err != nil {
		t.Fatal(err)
	}
	if TraceFileNameNamesAnotherFile(identityTestLabel, capture, repo, work) {
		t.Fatal("a directory of the capture's name is not a file an answer can cite")
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, identityTestLabel), []byte("not the capture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !TraceFileNameNamesAnotherFile(identityTestLabel, capture, other, work) {
		t.Fatal("a repository file of the capture's name is another file")
	}
	if !TraceFileNameNamesAnotherFile(identityTestLabel, filepath.Join(t.TempDir(), identityTestLabel), work) {
		t.Fatal("a work-directory file of the capture's name is another file when the capture lies elsewhere")
	}
}

// An id-less row names a query record only when it left its stored record to
// it: outside a recorded render, and after the freeze for a record the
// request did not state, the reference is written as it stands and names no
// record (R-378-7 §3 (unit); the table's "every entry point returns its
// input" contract).
func TestAnswerRequestIdentityIdlessRowNamesARecordOnlyWhenItLeftItsFieldsToIt(t *testing.T) {
	records := identityTestLedger()
	s := NewAnswerRequestIdentity(records, nil)
	ref := records[2].SourceRef
	plain, _ := json.Marshal(ref)
	if out, named := s.IdlessRef(ref); named != "" || out.PayloadRef == "" {
		t.Fatalf("outside a recorded render an id-less row names %q and keeps %+v", named, out)
	}
	if got, _ := json.Marshal(s.JSONRef(ref)); string(got) != string(plain) {
		t.Fatalf("outside a recorded render the source object changed: %s, want %s", got, plain)
	}
	if got := FormatIdlessObservationSourceRef(s, ref, 0); got != FormatObservationSourceRef(ref, 0) {
		t.Fatalf("outside a recorded render the pipe form changed: %q", got)
	}
	// Only the capture is stated; record B stays unstated after the freeze.
	s.Freeze(s.Record(func() { s.Capture(identityTestCapture) }))
	if out, named := s.IdlessRef(ref); named != "" || out.PayloadRef == "" || out.Path != identityTestLabel {
		t.Fatalf("after the freeze an id-less row of an unstated record names %q with %+v", named, out)
	}
}
