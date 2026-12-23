package tracequery

import (
	"crypto/sha256"
	"encoding/json"
)

// TraceSpanSchedulerSegments is a display sample, not a second partition.
// Retain the first two and last two positive classified cuts, never a merged
// range across a gap. The right edge is a clip, not necessarily a switch-out.
type TraceSpanSchedulerSegments struct {
	Count int                          `json:"count"`
	Rows  [4]TraceSpanSchedulerSegment `json:"rows"`
}

type TraceSpanSchedulerSegment struct {
	State     ThreadState `json:"state"`
	Start     float64     `json:"start"`
	End       float64     `json:"end"`
	StartLine int         `json:"start_line"`
	EndLine   int         `json:"end_line"` // zero: open at the timeline cutoff
}

type spanSchedulerSegments struct {
	sample TraceSpanSchedulerSegments
	owner  [32]byte
}

func spanSegmentOwner(span TraceSpanSummary) [32]byte {
	b, _ := json.Marshal([]any{span.Name, span.StartLine, span.EndLine, span.SchedulerStates})
	return sha256.Sum256(b)
}

func sampleSpanSchedulerSegments(q Query, span TraceSpanSummary, tl TimelineResult) *spanSchedulerSegments {
	s := span.SchedulerStates
	d := s.MeasurementDomain
	if q.LineStart != 0 || q.LineEnd != 0 || s.Coverage == "unavailable" || d == nil || d.Status != "constructed_partition" ||
		d.Version != 1 || d.Method != "thread_timeline" || d.PartitionID == "" || tl.Thread != span.Thread {
		return nil
	}
	var out TraceSpanSchedulerSegments
	last := span.StartTs
	for _, iv := range tl.Intervals {
		if q.runCancel.tick() || iv.Thread != span.Thread || iv.StartTs < last || iv.EndTs < iv.StartTs || iv.EndTs > span.EndTs {
			return nil
		}
		last = iv.EndTs
		if iv.EndTs == iv.StartTs || windowStateAccountLane(iv.State) == "" {
			continue
		}
		if iv.StartLine <= 0 || iv.EndLine < 0 || (iv.EndLine == 0 && iv.EndTs != tl.Intervals[len(tl.Intervals)-1].EndTs) {
			return nil
		}
		i := out.Count
		if i >= len(out.Rows) {
			i = len(out.Rows) - 1
			out.Rows[i-1] = out.Rows[i]
		}
		out.Rows[i] = TraceSpanSchedulerSegment{iv.State, iv.StartTs, iv.EndTs, iv.StartLine, iv.EndLine}
		out.Count++
	}
	if out.Count == 0 {
		return nil
	}
	return &spanSchedulerSegments{sample: out, owner: spanSegmentOwner(span)}
}

// SchedulerSegments returns a bounded copy only from the original live
// marker. Replays of the legacy totals cannot reconstruct interval geometry.
func (span TraceSpanSummary) SchedulerSegments() TraceSpanSchedulerSegments {
	s := span.SchedulerStates
	if span.Kind != "sync" || span.SemanticClass != "" || !s.MatchesOwner(span.SourcePath, span.Thread, span.StartTs, span.EndTs) ||
		s.segments == nil || s.segments.owner != spanSegmentOwner(span) {
		return TraceSpanSchedulerSegments{}
	}
	return s.segments.sample
}
