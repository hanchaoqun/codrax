package tracequery

import "testing"

func TestClosedPhaseWallUsesOnlySelectedCallbackAndCountsOverlapOnce(t *testing.T) {
	frame := FrameCatalogEntry{TID: 7, StartLine: 11, StartNS: 100, EndNS: 200}
	catalog := FrameCatalog{PointSpans: []FrameCatalogPoint{
		{Name: "traversal", TID: 7, FrameLine: 11, StartNS: 120, EndNS: 130},
		{Name: "traversal", TID: 7, FrameLine: 11, StartNS: 110, EndNS: 145},
		{Name: "traversal", TID: 7, FrameLine: 11, StartNS: 160, EndNS: 180},
		{Name: "traversal", TID: 8, FrameLine: 11, StartNS: 101, EndNS: 199},
		{Name: "traversal", TID: 7, FrameLine: 12, StartNS: 101, EndNS: 199},
		{Name: "layout-VRI[root]", TID: 7, FrameLine: 11, StartNS: 120, EndNS: 130},
	}}
	totals, unique := catalog.ClosedPhaseWallNS(frame)
	if got := totals["traversal"]; got != 55 {
		t.Fatalf("callback covered %d ns, want 55 ns", got)
	}
	if _, ok := unique["traversal"]; ok {
		t.Fatal("several occurrences cannot be used as one query window")
	}
	if got := unique["layout-VRI[root]"]; got.StartNS != 120 || got.EndNS != 130 {
		t.Fatalf("single phase lost its measured endpoints: %+v", got)
	}
}
