package tracequery

import (
	"encoding/json"
	"testing"
)

func TestHMC432BusinessSegmentsNativeClips(t *testing.T) {
	idx := hmosperfEvalIndex(t, "hmosperf_business_io_chain")
	q := normalizeQuery(idx, Query{View: "window_stats", TimeStart: 1.0005, TimeEnd: 1.049})
	stats := ComputeWindowStats(idx, q)
	for _, span := range stats.TraceSpans {
		if span.Name != "OpenDocument" {
			continue
		}
		sample := span.SchedulerSegments()
		if sample.Count != 4 || sample.Rows[0].Start != q.TimeStart || sample.Rows[0].StartLine != 3 ||
			sample.Rows[2].State != StateRunnable || sample.Rows[2].StartLine != 15 || sample.Rows[2].EndLine != 17 ||
			sample.Rows[3].End != q.TimeEnd {
			t.Fatalf("wrong clipped scheduler sample: %+v", sample)
		}
		original, _ := json.Marshal(span)
		states := *span.SchedulerStates
		states.segments = nil
		legacy := span
		legacy.SchedulerStates = &states
		old, _ := json.Marshal(legacy)
		if string(old) != string(original) || legacy.SchedulerSegments().Count != 0 {
			t.Fatal("display sample entered native measurement or was inferred from totals")
		}
		for _, mutate := range []func(*TraceSpanSummary){
			func(s *TraceSpanSummary) { s.Name += "other" },
			func(s *TraceSpanSummary) { s.StartLine++ },
			func(s *TraceSpanSummary) { s.Thread.PID++ },
			func(s *TraceSpanSummary) { s.SourcePath += "other" },
			func(s *TraceSpanSummary) { s.Kind = "async" },
			func(s *TraceSpanSummary) { s.SchedulerStates.Coverage = "partial" },
		} {
			other := span
			stateCopy := *span.SchedulerStates
			other.SchedulerStates = &stateCopy
			mutate(&other)
			if other.SchedulerSegments().Count != 0 {
				t.Fatal("unbound display sample")
			}
		}
		return
	}
	t.Fatal("missing marker")
}
