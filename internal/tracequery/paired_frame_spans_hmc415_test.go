package tracequery

import (
	"testing"
)

func TestHMC415PairedOwnerMetadataIsNotAProvenDependency(t *testing.T) {
	end := 2.0
	const marker = "vendor gate (owner tid=72)"
	stats := &WindowStats{
		BusinessTree: &TraceMarkerTreeStats{pairedFrameNodes: []TraceMarkerTreeNode{
			{Name: marker, StartLine: 4, EndLine: 8, ActualStartTs: 1, ActualEndTs: &end},
		}},
		traceSpanFullInventory: []TraceSpanSummary{
			{Name: marker, Thread: ThreadRef{PID: 7}, Kind: "sync", StartLine: 4, EndLine: 8},
		},
	}
	r := Result{WindowStats: stats, TraceArtifacts: []TraceArtifactSource{{}},
		FrameRootCauseBundle: &FrameRootCauseBundle{nativeTargetTimeline: &TimelineResult{}}}
	rows := CollectPairedFrameSpans(nil, Query{PID: 7}, r)
	if len(rows) != 1 || len(rows[0].Path) != 1 || rows[0].Path[0] != marker || rows[0].Wait == nil {
		t.Fatalf("missing vendor identity or invented site edge: %+v", rows)
	}
	if w := rows[0].Wait; w.OwnerNamespaceTID != 72 || w.WaitMs != nil || len(w.Blocked) != 0 {
		t.Fatalf("marker is not a measured sleep or a confirmed holder: %+v", w)
	}
}
