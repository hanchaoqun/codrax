package tool

import (
	"os"
	"path/filepath"
	"testing"
)

// HMC §378 RE-B1 rung (ingest), R-378-7 §3: a stated trace file name that
// also names an existing repository file keeps meaning that file at answer
// ingest, as one naming a work-directory file does (D3).
func TestTraceFileNameCitationNamingARepositoryFileKeepsMeaningThatFile(t *testing.T) {
	bus, _ := traceFileCitationBus(t)
	if err := os.WriteFile(filepath.Join(bus.RepoRoot, traceFileCitationName), []byte("# capture header\nmain thread slept for a long time\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, doc := emitTraceFileCitation(t, bus, traceFileCitationDoc(traceFileCitationName))
	if doc == nil {
		t.Fatal("the answer was not accepted")
	}
	if got := traceFileQuoteCaveats(doc); len(got) != 0 {
		t.Fatalf("a name that also names a repository file must not be read as the capture: caveats %q", got)
	}
	if doc.Citations[0].File != traceFileCitationName || doc.Citations[0].ResolvedArtifactPath != "" {
		t.Fatalf("the citation was resolved to the capture: %+v", doc.Citations[0])
	}
}
