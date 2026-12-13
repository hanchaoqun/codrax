package types

import (
	"cmp"
	"fmt"
	"slices"
)

// MeasuredWorkProjection binds the native single-frame function board to
// the identifiers and ruler the Workbench actually requested. Only the
// selector can promote a row to a published cause.
func (r *WorkbenchFrameResult) MeasuredWorkProjection() (TraceCausalProjection, bool) {
	if r == nil || r.Comparison != "single" || !r.Selection.Target.Verified || len(r.Target.MeasuredFrameWork) == 0 {
		return TraceCausalProjection{}, false
	}
	side := &r.Target
	tid := side.Frame.TID
	start, end := float64(side.Window.StartNS)/1e9, float64(side.Window.EndNS)/1e9
	target := TraceThreadCoordinate{TID: tid}
	subject := fmt.Sprintf("TID %d", tid)
	projection := TraceCausalProjection{
		ArtifactPath: side.Path, WindowStartTs: start, WindowEndTs: end,
		WindowScope:        TraceQueryWindowScope{RequestedWindowKnown: true, RequestedWindowStartTs: start, RequestedWindowEndTs: end}.ForWindow(start, end),
		rankUserFocus:      &traceRankUserFocus{threads: map[int]bool{tid: true}},
		TargetStateAccount: &TraceCausalProjectionTargetStateAccount{Subject: subject, WindowStartTs: start, WindowEndTs: end},
	}
	for _, seat := range side.MeasuredFrameWork {
		if seat.ImpactMS*1e6 < float64(r.ThresholdNS) {
			continue
		}
		seat.QueryWindowStartTs, seat.QueryWindowEndTs = start, end
		seat.Subject = subject
		seat.RankSubjects = &TraceRankSubjects{Target: target, Member: target}
		seat.EvidenceID = "codrax_trace:" + r.Selection.ReceiptID + "#target/function." + seat.SpanName
		seat.RankBoardParamsFingerprint = r.Selection.ReceiptID
		projection.RankedSeats = append(projection.RankedSeats, seat)
	}
	slices.SortStableFunc(projection.RankedSeats, func(a, b TraceCausalProjectionNode) int {
		return cmp.Compare(b.ImpactMS, a.ImpactMS)
	})
	for i := range projection.RankedSeats {
		projection.RankedSeats[i].Rank = i + 1
	}
	return projection, len(projection.RankedSeats) > 0
}
