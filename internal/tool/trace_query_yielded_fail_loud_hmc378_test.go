package tool

import (
	"os"
	"strings"
	"testing"
)

// The fail-loud on deterministic semantic work reaches the model-readable
// faces of a rank query whose only semantic row yielded its board seat: the
// stored rank payload's caveats and the full rank summary the preview points
// to. It is decided from the ranked rows, so the disclosure row published
// beside them does not silence it, and its words name that row.
func TestHMC378SemanticFailLoudReachesTheStoredRankAndItsFullSummary(t *testing.T) {
	result, native := hmc376QueryTarget(t, hmc378ToolYieldCapture(t, 1, 0), "root_cause_rank", map[string]any{"pid": 20, "target_scope": "thread", "limit": 2}, 11.0, 11.008)
	rank := native.RootCauseRank
	if rank == nil {
		t.Fatal("the view must publish its board")
	}
	// The stored payload does not carry the engine's mark; the fixture's one
	// collection wait is the row that yields (rank 0, last on the board).
	waits := 0
	for i, item := range rank.Items {
		if item.SpanName == "GC: Wait For Completion Alloc" {
			waits++
			if item.Rank != 0 || i != len(rank.Items)-1 {
				t.Fatalf("fixture: the collection wait yields its seat and stands last:\n%+v", rank.Items)
			}
		}
	}
	if waits != 1 {
		t.Fatalf("fixture: one collection wait on the board, got %d:\n%+v", waits, rank.Items)
	}
	const want = "window_stats.trace_spans holds 1 classified semantic optimization span(s) across 1 same-thread famil(ies) but root_cause_rank published 0 semantic rows besides 1 disclosure row(s) without an ordinal (4 row(s) published in total besides them); the ranked causes are incomplete for deterministic-optimization accounting — inspect window_stats.trace_spans directly"
	found := 0
	for _, caveat := range rank.Caveats {
		if strings.HasPrefix(caveat, "window_stats.trace_spans holds ") {
			found++
			if caveat != want {
				t.Fatalf("the stored rank payload's fail-loud:\n got %q\nwant %q", caveat, want)
			}
		}
	}
	if found != 1 {
		t.Fatalf("the stored rank payload carries the fail-loud once, got %d: %q", found, rank.Caveats)
	}
	summary := result.Summary
	if path := traceQueryHMC378FullSummaryPath(result); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		summary = string(raw)
	}
	if !strings.Contains(summary, "- root_cause_caveat="+want+"\n") {
		t.Fatalf("the full rank summary carries the fail-loud:\n%s", summary)
	}
}
