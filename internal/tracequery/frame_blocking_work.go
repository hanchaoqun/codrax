package tracequery

import (
	"cmp"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// ART ClassLinker::DefineClass names its synchronous span with a DEX
// descriptor. Describe the instrumented definition, not Java initialization.
var artClassWorkSpan = regexp.MustCompile(`^L[\pL\pN_$/.\-]+;$`)

func measureBlockingPeerWork(account *types.TraceBlockingPeer, wait Interval, spans []TraceSpanSummary, timeline []Interval, running []TimeWindow) {
	type workGroup struct {
		windows               []TimeWindow
		sample                types.TraceBlockingWork
		firstNamed, lastNamed *types.TraceBlockingWork
	}
	var marked []TimeWindow
	groups := map[[2]string]*workGroup{}
	for _, span := range spans {
		if span.StartTs >= wait.EndTs {
			break
		}
		if span.Kind != "sync" || span.Thread.PID != account.Thread.PID {
			continue
		}
		lo, hi := max(wait.StartTs, span.StartTs), min(wait.EndTs, span.EndTs)
		if hi <= lo {
			continue
		}
		window := TimeWindow{StartTs: lo, EndTs: hi}
		marked = append(marked, window)
		key := [2]string{"span", span.Name}
		if artClassWorkSpan.MatchString(span.Name) {
			key = [2]string{"class_definition", ""}
		} else if _, ok := parseLockContentionPayload(span.Name); ok {
			key = [2]string{"lock_contention", ""}
		} else if semantic, ok := traceSpanSemanticWorkClass(span.Name); ok {
			key = [2]string{"semantic", semantic.SemanticClass}
			if semantic.SemanticClass == "shader_compile" && span.Name == "driver_compile_shader" {
				key[1] = span.Name
			}
		}
		group := groups[key]
		if group == nil {
			group = &workGroup{}
			groups[key] = group
		}
		group.windows = append(group.windows, window)
		span.StartTs, span.EndTs = lo, hi
		if m := measureLockWorkInstance(span, timeline, nil); m.RunningMs > 0 {
			item := types.TraceBlockingWork{Name: span.Name, Span: m.Span, RunningMs: m.RunningMs}
			if m.RunningMs > group.sample.RunningMs {
				group.sample = item
			}
			// First and last qualified class names show how the work changes
			// over the wait without listing hundreds of short definitions.
			if key[0] == "class_definition" && strings.Count(span.Name, "/") >= 2 {
				if group.firstNamed == nil {
					group.firstNamed = &item
				}
				group.lastNamed = &item
			}
		}
	}
	// Use one union for all markers and one per reported work family.
	// A child's CPU time is already included in an enclosing marker.
	running = mergeAnchorTimeWindows(running)
	account.MarkedRunningMs = levelMergeWindowUnionOverlapMs(running, mergeAnchorTimeWindows(marked))
	var measured []types.TraceBlockingWorkGroup
	for key, group := range groups {
		count := len(group.windows)
		ms := levelMergeWindowUnionOverlapMs(running, mergeAnchorTimeWindows(group.windows))
		if ms > 0 {
			measured = append(measured, types.TraceBlockingWorkGroup{
				Kind: key[0], Count: count, RunningMs: ms, Example: group.sample, FirstNamed: group.firstNamed, LastNamed: group.lastNamed,
			})
		}
	}
	slices.SortFunc(measured, func(a, b types.TraceBlockingWorkGroup) int {
		return cmp.Or(cmp.Compare(b.RunningMs, a.RunningMs), cmp.Compare(a.Example.Span.LineStart, b.Example.Span.LineStart))
	})
	// Keep broad enclosing work for context and leave room for specific
	// execution inside it, such as shader compilation within DrawFrames.
	const displayLimit = 4
	leaders := min(2, len(measured))
	account.WorkGroups = append(account.WorkGroups, measured[:leaders]...)
	for _, kind := range []bool{true, false} {
		for _, item := range measured[leaders:] {
			if len(account.WorkGroups) == displayLimit {
				return
			}
			specific := item.Kind == "class_definition" || item.Kind == "semantic"
			if specific == kind {
				account.WorkGroups = append(account.WorkGroups, item)
			}
		}
	}
}

// Prefer an explicit lock marker enclosing the sleep. A marker that closes
// before switch-out is context, with no authority over the following wait.
func blockingWaitMarker(idx *Index, waiter ThreadRef, wait Interval, timeline TimelineResult, spans []TraceSpanSummary) (lock *types.TraceBlockingLock, preceding *types.TraceBlockingLock) {
	i := sort.Search(len(timeline.Intervals), func(i int) bool { return timeline.Intervals[i].EndTs >= wait.StartTs })
	var previousRun Interval
	if i < len(timeline.Intervals) && timeline.Intervals[i].State == StateRunning && timeline.Intervals[i].EndTs == wait.StartTs {
		previousRun = timeline.Intervals[i]
	}
	var last, enclosing TraceSpanSummary
	for _, span := range spans {
		if span.StartTs > wait.StartTs {
			break
		}
		if span.Kind != "sync" || span.Thread.PID != waiter.PID {
			continue
		}
		if span.EndTs >= wait.EndTs && (enclosing.StartLine == 0 || span.DurationMs < enclosing.DurationMs) {
			if _, ok := parseLockContentionPayload(span.Name); ok {
				enclosing = span
			}
		}
		if previousRun.State == StateRunning && span.EndTs >= previousRun.StartTs && span.EndTs <= wait.StartTs && span.EndLine > last.EndLine {
			last = span
		}
	}
	span := enclosing
	if span.StartLine == 0 {
		span = last
	}
	info, ok := parseLockContentionPayload(span.Name)
	if !ok {
		return nil, nil
	}
	marker := &types.TraceBlockingLock{
		Object: firstNonEmpty(info.WaitObject, info.HolderSite, info.Kind), OwnerID: info.Owner.PID, MarkerLine: span.StartLine,
		OwnerName: info.Owner.Comm, Marker: types.ObservationSpan{StartTs: span.StartTs, EndTs: span.EndTs, LineStart: span.StartLine, LineEnd: span.EndLine},
	}
	if len(info.OwnerHandoff) == 0 {
		if ns := resolveOwnerViaNsSpan(idx, span.SpanPID, waiter.TGID, info.Owner.PID); ns.ThreadLevel {
			marker.Holder, marker.Source = types.RuntimeWakeupThread(ns.Host), CounterpartSourceNsSpanDerivation
		} else if (span.SpanPID <= 0 || waiter.TGID <= 0 || span.SpanPID == waiter.TGID) &&
			idx.tidPresent(info.Owner.PID) && !lockOwnerCommCollides(idx, info.Owner) {
			marker.Holder, marker.Source = types.RuntimeWakeupThread(info.Owner), CounterpartSourceContentionPayload
		}
	}
	if enclosing.StartLine > 0 {
		return marker, nil
	}
	return nil, marker
}
