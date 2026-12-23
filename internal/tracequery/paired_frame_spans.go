package tracequery

import (
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Keep only the selected frame's observed B/E stack before the independent business-tree display bound.
func pairedFrameNodes(nodes []TraceMarkerTreeNode, q Query) []TraceMarkerTreeNode {
	var root string
	for _, n := range nodes {
		if n.Thread.PID == q.PID && n.ActualStartTs == q.TimeStart && n.ActualEndTs != nil && *n.ActualEndTs == q.TimeEnd &&
			(types.TraceComparisonMarkerName(n.Name) == "Choreographer#doFrame" || isFrameLikeSpan(n.Name) || frameCatalogDrawID.MatchString(n.Name)) {
			if root != "" {
				return nil
			}
			root = n.ID
		}
	}
	if root == "" {
		return nil
	}
	parents := map[string]bool{root: true}
	out := make([]TraceMarkerTreeNode, 0)
	for _, n := range nodes {
		if parents[n.ParentID] && n.Closure == "closed" && n.ActualEndTs != nil && *n.ActualEndTs > n.ActualStartTs && *n.ActualEndTs <= q.TimeEnd {
			parents[n.ID] = true
			out = append(out, n)
		}
	}
	return out
}

func CollectPairedFrameSpans(idx *Index, q Query, result Result) []types.TraceFrameSpanSample {
	if result.WindowStats == nil || result.WindowStats.BusinessTree == nil || len(result.TraceArtifacts) != 1 ||
		result.TraceArtifacts[0].VirtualLineBase != 0 || result.ViewCancellation != nil {
		return nil
	}
	stats := result.WindowStats
	nodes := stats.BusinessTree.pairedFrameNodes
	if len(nodes) == 0 {
		return nil
	}
	contentions := make(map[int]*TraceSpanSummary, len(nodes))
	for i := range nodes {
		contentions[nodes[i].StartLine] = nil
	}
	for i := range stats.traceSpanFullInventory {
		span := &stats.traceSpanFullInventory[i]
		if _, selected := contentions[span.StartLine]; selected && span.Thread.PID == q.PID && span.Kind == "sync" {
			contentions[span.StartLine] = span
		}
	}
	paths := make(map[string][]string, len(nodes))
	samples := make([]types.TraceFrameSpanSample, 0, len(nodes))
	var waiter *TimelineResult
	for _, node := range nodes {
		if q.runCancel.tick() {
			return nil
		}
		label := node.Name
		span := types.ObservationSpan{StartTs: node.ActualStartTs, EndTs: *node.ActualEndTs, LineStart: node.StartLine, LineEnd: node.EndLine}
		var wait *types.TraceFrameLockWait
		if raw := contentions[node.StartLine]; raw != nil {
			if info, classified := parseLockContentionPayload(raw.Name); classified && info.Kind != "" {
				if from := firstNonEmpty(info.BlockingFromSite, info.WaitObject); from != "" && info.HolderSite != "" {
					label = info.Kind + ": " + from + " → " + info.HolderSite
				}
				if waiter == nil {
					if result.FrameRootCauseBundle != nil {
						waiter = result.FrameRootCauseBundle.nativeTargetTimeline
					}
					if waiter == nil {
						timeline := ThreadTimeline(idx, q)
						waiter = &timeline
					}
				}
				wait = measurePairedFrameLockWait(idx, q, stats, waiter, *raw, info, span)
			}
		}
		path := append(append([]string(nil), paths[node.ParentID]...), label)
		paths[node.ID] = path
		sample := types.TraceFrameSpanSample{Path: path, Span: span, Wait: wait}
		if node.Self != nil && node.Self.States != nil && node.Self.States.Coverage == "complete" {
			sample.ExclusiveRunningMs = &node.Self.States.Values.RunningMs
		}
		samples = append(samples, sample)
	}
	return samples
}

func measurePairedFrameLockWait(idx *Index, q Query, stats *WindowStats, waiter *TimelineResult, raw TraceSpanSummary, info lockContentionInfo, span types.ObservationSpan) *types.TraceFrameLockWait {
	wait := &types.TraceFrameLockWait{Span: span, Kind: info.Kind, WaiterTID: raw.Thread.PID,
		WaitSite: info.BlockingFromSite, HolderSite: info.HolderSite, OwnerNamespaceTID: info.Owner.PID, MarkerOwnerChain: info.OwnerHandoff}
	var covered, blocked float64
	for _, state := range waiter.Intervals {
		start, end := max(state.StartTs, span.StartTs), min(state.EndTs, span.EndTs)
		if end <= start || state.State == StateUnknown {
			continue
		}
		covered += end - start
		switch state.State {
		case StateSSleep, StateDSleep, StateIOWait:
			blocked += end - start
			wait.Blocked = append(wait.Blocked, types.ObservationSpan{StartTs: start, EndTs: end, LineStart: state.StartLine, LineEnd: firstPositive(state.WakeupLine, state.EndLine)})
		}
	}
	if covered >= span.EndTs-span.StartTs-1e-9 {
		value := blocked * 1000
		wait.WaitMs = &value
	}
	if len(wait.Blocked) == 0 {
		return wait
	}

	// Resolve the namespace and corroborating wake exactly as for the blocking
	// view. No duration, rank or blocking candidate is published by this path.
	row := blockingSpanRow{spanNsPID: raw.SpanPID, payloadOwnerTid: info.Owner.PID,
		cand: CriticalBlockingCandidate{Thread: raw.Thread, Peer: info.Owner, BlockingKind: info.Kind,
			StartTs: raw.StartTs, EndTs: raw.EndTs, HolderHandoff: info.OwnerHandoff}}
	resolveBlockingSpanRowCounterpart(idx, &row)
	peer, source := row.cand.Peer, row.cand.HolderSource
	last := wait.Blocked[len(wait.Blocked)-1]
	wake := resolveCounterpartViaWakeupEdge(idx, raw.Thread, last.StartTs, last.EndTs)
	if source == CounterpartSourceWakeupEdge && (!wake.OK || wake.Waker.PID != peer.PID || wake.Waker.TGID != raw.Thread.TGID) {
		return wait
	}
	if peer.PID <= 0 || source == "" {
		return wait
	}
	holder := &types.TraceFrameLockHolderEvidence{TID: peer.PID, Comm: peer.Comm, Source: source}
	if wake.OK && wake.Waker.PID == peer.PID && wake.WakeupTs >= last.StartTs && wake.WakeupTs <= last.EndTs {
		holder.WakeupLine, holder.WakeupTs = wake.Line, wake.WakeupTs
	}
	ownerQuery := Query{PID: peer.PID, TimeStart: wait.Blocked[0].StartTs, TimeEnd: last.EndTs,
		TimeStartSet: true, TimeEndSet: true, runCancel: q.runCancel}
	timeline := ThreadTimeline(idx, ownerQuery)
	for _, segment := range wait.Blocked {
		holder.RequestedMs += (segment.EndTs - segment.StartTs) * 1000
		for _, state := range timeline.Intervals {
			ms := (min(state.EndTs, segment.EndTs) - max(state.StartTs, segment.StartTs)) * 1000
			if ms <= 0 || state.State == StateUnknown {
				continue
			}
			holder.CoveredMs += ms
			switch state.State {
			case StateRunning:
				holder.RunningMs += ms
			case StateRunnable:
				holder.RunnableMs += ms
			case StateSSleep:
				holder.SleepMs += ms
			case StateDSleep, StateIOWait:
				holder.DStateMs += ms
				if state.State == StateIOWait {
					holder.IOWaitMs += ms
				}
			}
		}
	}
	// Keep the most recent overlapping native work whose close precedes the observed wake.
	if holder.WakeupLine > 0 {
		for _, s := range stats.traceSpanFullInventory {
			if s.Kind != "sync" || s.Thread.PID != peer.PID || s.StartTs >= last.EndTs ||
				s.EndTs <= last.StartTs || s.EndTs > holder.WakeupTs || s.EndLine >= holder.WakeupLine ||
				strings.TrimSpace(s.Name) == "" || holder.Activity != nil && s.EndLine <= holder.Activity.Span.LineEnd {
				continue
			}
			begin := s.StartTs
			if s.ActualDurationMs > 0 {
				begin = s.ActualStartTs
			}
			holder.Activity = &types.TraceFrameLockHolderActivity{Name: s.Name, Span: types.ObservationSpan{StartTs: begin, EndTs: s.EndTs, LineStart: s.StartLine, LineEnd: s.EndLine}}
		}
	}
	wait.Holder = holder
	return wait
}
