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
	spans, _, waits := compareFrameSpanInventories(sides, [2]*TraceFrameRunningAccount{})
	if len(spans) != 2 || spans[0].Path[1] != "layout" || spans[0].DeltaMs != 22.437 {
		t.Fatalf("unexpected paired paths: %+v", spans)
	}
	if len(waits) != 1 || waits[0].DeltaMs == nil || *waits[0].DeltaMs != 22.450 ||
		waits[0].Baseline[0].Holder != nil || waits[0].Current[0].Holder != nil {
		t.Fatalf("wait must survive without an identified holder: %+v", waits)
	}
}

func TestFrameSpanExclusiveRunningAggregatesCallsAndLeavesUnknown(t *testing.T) {
	one, two, frame := 1.0, 2.0, 5.0
	base := []TraceFrameSpanSample{
		{Path: []string{"draw"}, Span: ObservationSpan{StartTs: 1, EndTs: 1.01}, ExclusiveRunningMs: &one},
		{Path: []string{"unknown"}, Span: ObservationSpan{StartTs: 1.01, EndTs: 1.02}},
	}
	target := []TraceFrameSpanSample{
		{Path: []string{"draw"}, Span: ObservationSpan{StartTs: 2, EndTs: 2.01}, ExclusiveRunningMs: &one},
		{Path: []string{"draw"}, Span: ObservationSpan{StartTs: 2.01, EndTs: 2.02}, ExclusiveRunningMs: &two},
	}
	accounts := [2]*TraceFrameRunningAccount{SummarizeFrameSpanRunning(base, &frame), SummarizeFrameSpanRunning(target, &frame)}
	_, running, _ := compareFrameSpanInventories([2]traceFrameSpanInventory{{"b", base}, {"t", target}}, accounts)
	if len(running) != 1 || *running[0].ExclusiveRunningDeltaMs != 2 || len(running[0].Current.Occurrences) != 2 {
		t.Fatalf("wrong paired running: %+v", running)
	}
	if len(accounts[0].Paths) != 1 || *accounts[0].UnassignedMs != 4 || *accounts[1].UnassignedMs != 2 {
		t.Fatalf("wrong running coverage: %+v %+v", accounts[0], accounts[1])
	}
}
