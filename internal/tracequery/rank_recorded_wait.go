package tracequery

import (
	"math"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A measured sleep and a recorded wait can describe the same physical
// interval. Prefer the linked wait or a complete platform operation without
// other work nested inside. Otherwise keep the exact state measurement as
// the independent candidate. The other observation remains available on B4.
// Multi-piece, partial and ambiguous matches never transfer ownership.
func reconcileRecordedWaitMeasurements(pool []RootCauseRankItem, chain *ChainResult, spans []TraceSpanSummary, absorbed map[int]int) {
	if chain == nil || chain.Target.PID <= 0 || len(spans) == 0 {
		return
	}
	for i := range pool {
		detail := &pool[i]
		if !types.TraceMeasuredMarkerWallClockMechanism(detail.Type) ||
			detail.Source != "window_stats.trace_spans."+detail.Type ||
			detail.OnChainBasis != RootCauseOnChainBasisSelfWallClockInterval ||
			detail.Thread.PID != chain.Target.PID || !rootCauseItemIsOnChain(*detail) ||
			len(detail.semanticMemberIntervals) != 1 || len(detail.MemberLineRanges) != 1 ||
			detail.LineStart <= 0 || detail.LineEnd <= detail.LineStart || detail.PhysicalSourcePath == "" ||
			detail.SleepMs <= 0 || detail.SleepMs != detail.EffectiveImpactMs ||
			detail.StartTs != detail.semanticMemberIntervals[0].start || detail.EndTs != detail.semanticMemberIntervals[0].end ||
			jointTimeNS(detail.EndTs)-jointTimeNS(detail.StartTs) != int64(math.Round(detail.SleepMs*1e6)) {
			continue
		}
		owner := -1
		for j := range pool {
			row := &pool[j]
			if row.Thread.PID != detail.Thread.PID || row.PhysicalSourcePath != detail.PhysicalSourcePath ||
				row.LineStart != detail.LineStart || row.LineEnd != detail.LineEnd || row.MemberCount > 1 ||
				row.SleepMs <= 0 || !rootCauseItemIsOnChain(*row) ||
				row.Source != "window_stats.trace_spans.semantic" || !semanticSpanRecordsWait(row.SpanName) ||
				jointTimeNS(row.StartTs) != jointTimeNS(detail.StartTs) || jointTimeNS(row.EndTs) != jointTimeNS(detail.EndTs) ||
				math.Round(row.EffectiveImpactMs*1e6) != math.Round(detail.EffectiveImpactMs*1e6) ||
				math.Round(row.SleepMs*1e6) != math.Round(detail.SleepMs*1e6) {
				continue
			}
			if owner >= 0 {
				owner = -1
				break
			}
			owner = j
		}
		if owner < 0 {
			continue
		}
		if hasRecordedWaitRelay(pool, chain, &pool[owner]) || completePlatformWait(&pool[owner], spans) {
			absorbed[i] = owner
		} else if prior, ok := absorbed[owner]; !ok {
			absorbed[owner] = i
		} else if pool[prior].Type == types.TraceRuntimePause && detail.Type == types.TraceGCCompletionWait {
			// A GC completion is also a runtime pause, not a second wait.
			absorbed[prior], absorbed[owner] = i, i
		} else if pool[prior].Type == types.TraceGCCompletionWait && detail.Type == types.TraceRuntimePause {
			absorbed[i] = prior
		}
	}
}

func completePlatformWait(wait *RootCauseRankItem, spans []TraceSpanSummary) bool {
	// The caller already checked the classifier's wait stance.
	entry := semanticPlatformMembership(wait.SpanName)
	if entry.role != vocabOp || entry.family != wait.SemanticClass {
		return false
	}
	found := false
	for i := range spans {
		s := &spans[i]
		if s.Kind != "sync" || s.Thread.PID != wait.Thread.PID || s.SourcePath != wait.PhysicalSourcePath {
			continue
		}
		if s.StartLine == wait.LineStart && s.EndLine == wait.LineEnd {
			found = true
		}
		if s.StartLine > wait.LineStart && s.EndLine < wait.LineEnd {
			return false
		}
	}
	return found
}

func hasRecordedWaitRelay(pool []RootCauseRankItem, chain *ChainResult, wait *RootCauseRankItem) bool {
	for i := range pool {
		next := &pool[i]
		if next.Thread.PID <= 0 || next.Thread.PID == wait.Thread.PID || next.SemanticClass != wait.SemanticClass ||
			next.PhysicalSourcePath != wait.PhysicalSourcePath || !rootCauseItemIsOnChain(*next) ||
			next.MemberCount > 1 || len(next.semanticMemberIntervals) > 1 ||
			next.EffectiveImpactMs <= 0 || !semanticSpanRecordsWait(next.SpanName) {
			continue
		}
		for _, w := range chain.directDependencyWindows[next.Thread.PID] {
			if w.startTs <= wait.StartTs && w.endTs >= wait.EndTs && next.StartTs < wait.EndTs && wait.StartTs < next.EndTs {
				return true
			}
		}
	}
	return false
}
