package types

import (
	"fmt"
	"testing"
)

func TestPairedFrameSpanDeltaUsesBothPathsBeforeTop(t *testing.T) {
	var sides [2]traceFrameSpanInventory
	for i := range sides {
		sides[i].source = fmt.Sprintf("capture-%d", i)
		for j := range 10 {
			// Every one of these spans is longer on its own side and has no counterpart.
			sides[i].samples = append(sides[i].samples, TraceFrameSpanSample{
				Path: []string{fmt.Sprintf("noise-%d-%d", i, j)},
				Span: ObservationSpan{StartTs: 1, EndTs: 1.5},
			})
		}
		wait := []float64{7.325, 29.775}[i]
		sides[i].samples = append(sides[i].samples,
			TraceFrameSpanSample{Path: []string{"traversal", "layout", "monitor"},
				Span: ObservationSpan{StartTs: 1, EndTs: []float64{1.007412, 1.029849}[i]},
				Wait: &TraceFrameLockWait{Kind: "monitor_contention", WaitMs: &wait}},
			TraceFrameSpanSample{Path: []string{"traversal", "draw", "monitor"},
				Span: ObservationSpan{StartTs: 1, EndTs: 1.01}},
		)
	}
	spans, waits := compareFrameSpanInventories(sides)
	if len(spans) != 2 || spans[0].Path[1] != "layout" || spans[0].DeltaMs != 22.437 {
		t.Fatalf("unexpected paired paths: %+v", spans)
	}
	if len(waits) != 1 || waits[0].DeltaMs == nil || *waits[0].DeltaMs != 22.450 ||
		waits[0].Baseline[0].Holder != nil || waits[0].Current[0].Holder != nil {
		t.Fatalf("wait must survive without an identified holder: %+v", waits)
	}
}
