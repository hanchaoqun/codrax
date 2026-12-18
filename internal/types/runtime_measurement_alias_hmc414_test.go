package types

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHMC414ComparisonAliasRequiresUniqueCurrentReceipt(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	path, peer := write("first"), write("other")
	link := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.Symlink(path, p); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		return p
	}
	alias := link("alias")
	scope := &RuntimeArtifactComparisonScope{
		Baseline: RuntimeArtifactComparisonSide{Path: alias, RuntimeArtifactTimeWindow: RuntimeArtifactTimeWindow{SourceQuote: alias}},
		Current:  RuntimeArtifactComparisonSide{Path: peer, RuntimeArtifactTimeWindow: RuntimeArtifactTimeWindow{SourceQuote: peer}},
	}
	m := NewMutableState("comparison")
	input := ObservationLedgerInput{runtimeMeasurementPairConsumer: m, RequestModel: &RequestModel{RuntimeArtifactScopeProfile: &RuntimeArtifactScopeProfile{Comparison: scope}}}
	ref := m.PrepareTraceQuerySourceRead(alias)
	result := ToolResult{Success: true, ToolName: "trace_query", TraceQueryWindowReplay: TraceQueryWindowReplayRef{source: ref, params: "{}"}}
	source := ObservationSourceRef{Path: ref.Path()}
	check := func(want string) {
		t.Helper()
		if got := runtimeMeasurementOriginalSource(input, result, source); got != want {
			t.Fatalf("bound source %q, want %q", got, want)
		}
	}
	check(alias)
	scope.Current.Path = link("duplicate")
	check("")
	scope.Current.Path = peer
	if err := os.Rename(alias, filepath.Join(dir, "old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(peer, alias); err != nil {
		t.Fatal(err)
	}
	check("")
	if err := os.Rename(path, filepath.Join(dir, "retired")); err != nil {
		t.Fatal(err)
	}
	write("first")
	scope.Baseline.Path = path
	check("")
}
