package types

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestHMC414NativeFramePrivateWire(t *testing.T) {
	running := 1.5
	r := ToolResult{
		ToolName: "trace_query", Success: true,
		TraceFrameBundleCoveredViews: []string{"window_stats"},
		TraceFrameSpanSamples:        []TraceFrameSpanSample{{Path: []string{"draw"}, ExclusiveRunningMs: &running}},
		TraceFrameLockWork:           []TraceLockWorkWindow{{HolderTID: 730, Work: []TraceLockWorkInstance{{Name: "commit", CPUs: []int{2}}}}},
		TraceFrameWaitEvidence:       &TraceFrameWaitEvidence{TargetTID: 110, Dependency: &TraceDependencyWaitAccount{Peers: []TraceDependencyWaitPeer{{TID: 730}}}},
		TraceFrameDelay:              []TraceFrameDelaySection{{Phase: "draw", RunnableMs: 2}},
		Observations:                 []ObservationRecord{{TraceBundleWindowStat: true}, {}, {TraceBundleWindowStat: true}},
	}
	public, err := json.Marshal(r)
	var decoded ToolResult
	if err != nil || json.Unmarshal(public, &decoded) != nil || len(decoded.Observations) != 3 ||
		decoded.TraceFrameBundleCoveredViews != nil || decoded.TraceFrameSpanSamples != nil || decoded.TraceFrameLockWork != nil ||
		decoded.TraceFrameWaitEvidence != nil || decoded.TraceFrameDelay != nil || decoded.Observations[0].TraceBundleWindowStat {
		t.Fatal("private frame evidence leaked into the public result or observations lost")
	}
	digest, valid := nativeFactCoreDigest(r)
	census := &runtimeCurrentQueryCensus{}
	fact := freezeNativeFact(r, census)
	if !valid || fact == nil {
		t.Fatal("frame encoding failed")
	}
	projected := r
	projected.frameWindowStatsOnly = true
	if _, ok := nativeFactCoreDigest(projected); ok {
		t.Error("display subset can be re-admitted as a full native result")
	}
	copy, ok := fact.result()
	if !ok || !reflect.DeepEqual(copy, r) {
		t.Fatal("incomplete frame round trip")
	}
	// Work is private even inside a lock window. Changing only a nested
	// execution detail must invalidate both the seal and the deduplication key.
	copy.TraceFrameLockWork[0].Work[0].CPUs[0] = 7
	if changed, ok := nativeFactCoreDigest(copy); !ok || changed == digest || freezeNativeFact(copy, census).key == fact.key {
		t.Fatal("hidden lock detail not bound to the publication")
	}
	copy.TraceFrameBundleCoveredViews[0] = "changed"
	copy.TraceFrameSpanSamples[0].Path[0] = "changed"
	*copy.TraceFrameSpanSamples[0].ExclusiveRunningMs = 0
	copy.TraceFrameWaitEvidence.Dependency.Peers[0].TID = 0
	copy.TraceFrameDelay[0].RunnableMs = 0
	copy.Observations[1].TraceBundleWindowStat = true
	again, ok := fact.result()
	unchanged, valid := nativeFactCoreDigest(r)
	if !ok || !valid || unchanged != digest || !reflect.DeepEqual(again, r) {
		t.Fatal("copy-out mutated live or retained evidence")
	}
}
