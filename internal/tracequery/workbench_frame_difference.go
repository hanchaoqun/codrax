package tracequery

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

var workbenchPairedCallerOffset = regexp.MustCompile(`\+(?:0x)?[0-9a-fA-F]+(?:/(?:0x)?[0-9a-fA-F]+)*$`)
var workbenchPairedJavaCaller = regexp.MustCompile(`[\w.$/-]+\.java:\d+`)
var workbenchPairedThreadNames = []struct {
	pattern *regexp.Regexp
	base    string
}{
	{regexp.MustCompile(`(?i)^binder:[^_:\s]+_[0-9a-f]+$`), "binder"},
	{regexp.MustCompile(`(?i)^hwbinder:[^_:\s]+_[0-9a-f]+$`), "HwBinder"},
	{regexp.MustCompile(`(?i)^OS_IPC_\d+_\d+$`), "OS_IPC"},
	{regexp.MustCompile(`(?i)^OS_FFRT_\d+_\d+$`), "OS_FFRT"},
	{regexp.MustCompile(`^(CompThread|PresentFence)_\d+$`), "$1"},
	{regexp.MustCompile(`^(DDGRTask)__\d+$`), "$1"},
	{regexp.MustCompile(`^(dh-irq-bind|udk-irq|tppmgr-idle|keva)-\d+$`), "$1"},
	{regexp.MustCompile(`^(#tp-(?:default|io|scheduled))-\d+$`), "$1"},
	{regexp.MustCompile(`^(#pty-(?:wqp|twqp))-\d+-t$`), "$1"},
	{regexp.MustCompile(`^(ledThreadPool)-\d+$`), "$1"},
	{regexp.MustCompile(`^(#pool)-\d+-thread$`), "$1"},
}

func workbenchPairedThreadName(name string) string {
	name = strings.TrimSpace(name)
	for _, rule := range workbenchPairedThreadNames {
		if rule.pattern.MatchString(name) {
			return rule.pattern.ReplaceAllString(name, rule.base)
		}
	}
	return name
}

type workbenchPairedWitness struct {
	row   types.WorkbenchFramePairedContribution
	spans []foldInterval
}

// MeasureWorkbenchPairedEvidence works only on the selected frame's physical
// TID and the admitted comparison window. File identity needs an accepted
// request pair on this issuer and an intersecting scheduler I/O wait.
func MeasureWorkbenchPairedEvidence(ctx context.Context, idx *Index, side *types.WorkbenchFrameSide, thresholdNS int64) *types.WorkbenchFramePairedEvidence {
	window := side.Window.WorkbenchFrameRange
	tid := side.Frame.TID
	q := Query{
		PID: tid, TargetScope: TargetScopeThread, View: "frame_root_cause_bundle",
		TimeStart: float64(window.StartNS) / 1e9, TimeEnd: float64(window.EndNS) / 1e9,
		TimeStartSet: true, TimeEndSet: true, TraceFlavorHint: FlavorForPlatform(NormalizeTracePlatform(side.Platform)),
		runCancel: newRunCancelState(ctx),
	}
	q = ensureQueryFlavor(idx, normalizeQuery(idx, q))
	cache := newChainQueryCache(idx, q.runCancel)
	target := safeResolveThread(idx, q)
	if target.PID != tid || len(idx.TraceArtifacts) != 1 || idx.TraceArtifacts[0].VirtualLineBase != 0 {
		return nil
	}
	timeline := cache.timeline(q, target)
	if timeline.IntegrityFailure != "" || timeline.MeasurementDomain == nil {
		return nil
	}
	out := &types.WorkbenchFramePairedEvidence{States: make(map[string]int64)}
	cursor := window.StartNS
	var running, sleep, ioWait []Interval
	for _, it := range timeline.Intervals {
		left, right := jointTimeNS(it.StartTs), jointTimeNS(it.EndTs)
		if left != cursor || right <= left {
			return nil
		}
		cursor = right
		state := string(it.State)
		switch it.State {
		case StateRunning:
			running = append(running, it)
		case StateRunnable:
		case StateSSleep:
			state = "sleep"
			sleep = append(sleep, it)
		case StateDSleep:
			state = "d"
		case StateIOWait:
			state = "io"
			ioWait = append(ioWait, it)
		default:
			return nil
		}
		out.States[state] += right - left
	}
	if cursor != window.EndNS {
		return nil
	}
	type identity struct{ mechanism, resource string }
	witnesses := make(map[identity]*workbenchPairedWitness)
	add := func(mechanism, resource string, owner int, amountNS int64, span foldInterval, lines ...int) {
		if strings.TrimSpace(resource) == "" || (amountNS <= 0 && span.end <= span.start) {
			return
		}
		key := identity{mechanism, resource}
		item := witnesses[key]
		if item == nil {
			item = &workbenchPairedWitness{row: types.WorkbenchFramePairedContribution{
				Mechanism: mechanism, Identity: resource, TID: owner, Source: side.Path, Window: window,
			}}
			witnesses[key] = item
		}
		item.row.AmountNS += amountNS
		if span.end > span.start {
			item.spans = append(item.spans, span)
		}
		for _, line := range lines {
			if line > 0 {
				item.row.Lines = append(item.row.Lines, line)
			}
		}
	}
	stats := ComputeWindowStats(idx, q)
	if q.runCancel.fired() {
		return nil
	}
	if tree := stats.BusinessTree; tree != nil {
		for _, node := range tree.allNodes {
			if node.Thread.PID != tid || node.Closure != "closed" || node.ActualEndTs == nil ||
				node.ActualStartTs < q.TimeStart || *node.ActualEndTs > q.TimeEnd ||
				node.Self == nil || node.Self.States == nil || node.Self.States.Coverage != "complete" || node.Self.States.Values == nil {
				continue
			}
			name := publicHiTraceMarkerName(TraceSpanSummary{Name: node.Name})
			if harmonyFrameEnvelope.MatchString(name) || harmonyBinderEnvelope.MatchString(name) || isFrameLikeSpan(name) ||
				frameCatalogDrawID.MatchString(name) {
				continue
			}
			add("function_load", workbenchFunctionKey(name), tid, int64(node.Self.States.Values.RunningMs*1e6+.5),
				foldInterval{}, node.StartLine, node.EndLine)
		}
	}
	if thresholdNS > 0 && len(running) > 0 && window.EndNS-window.StartNS >= thresholdNS {
		// Reuse the established CPU/frequency join. Uncovered running retains
		// its observed cost. The non-running part of the wall window never folds.
		ideal, basis := cache.supplyFoldRunningIntervals(q, q.TimeStart, q.TimeEnd, running)
		deficit := out.States["running"] - int64(ideal*1e6+.5)
		if basis.FmaxKHz > 0 && basis.KnownMs >= .8*(float64(out.States["running"])/1e6) &&
			deficit > 0 && window.EndNS-window.StartNS-deficit < thresholdNS {
			add("cpu_supply", "capacity/frequency", tid, deficit, foldInterval{}, running[0].StartLine, running[len(running)-1].EndLine)
		}
	}
	if out.States["runnable"] > 0 {
		latency := buildSchedulerLatencyStatsFromStats(idx, q, stats)
		for _, item := range latency.itemsCensus {
			if item.Thread.PID != tid {
				continue
			}
			for _, thread := range item.sameCPURunningSegments {
				if thread.Thread.PID <= 0 || thread.Thread.PID == tid {
					continue
				}
				add("cpu_scheduling_delay", workbenchPairedThreadName(thread.Thread.Comm), thread.Thread.PID, 0,
					foldInterval{start: thread.StartTs, end: thread.EndTs}, thread.LineStart, thread.LineEnd)
			}
		}
	}
	for _, it := range timeline.Intervals {
		if it.State == StateDSleep && it.BlockedReasonIOWaitKnown && it.BlockedReasonIOWait == 0 && it.BlockedReasonLine > 0 {
			caller := workbenchPairedCallerOffset.ReplaceAllString(strings.TrimSpace(it.BlockedReasonCaller), "")
			add("d_wait", caller, tid, 0, foldInterval{start: it.StartTs, end: it.EndTs}, it.BlockedReasonLine)
		}
	}
	if len(sleep) > 0 {
		for _, span := range completePhysicalThreadMarkers(idx, tid, stats.traceSpanFullInventory, nil) {
			row, ok := blockingSpanCandidateFromTraceSpan(span)
			if !ok || row.BlockingKind == "" {
				continue
			}
			caller := "Java"
			for _, match := range workbenchPairedJavaCaller.FindAllString(span.Name, -1) {
				caller = match
			}
			for _, it := range sleep {
				add("lock_contention", caller, tid, 0,
					foldInterval{start: max(it.StartTs, span.StartTs), end: min(it.EndTs, span.EndTs)},
					span.StartLine, span.EndLine)
			}
		}
		chain := buildWakeupChainWithCache(idx, q, cache)
		if measured := chain.DependencyWait; measured != nil {
			for _, peer := range measured.Peers {
				if peer.FirstLine <= 0 {
					continue
				}
				mechanism := "synchronous_wait"
				for _, impact := range chain.CausalImpacts {
					if impact.ChainDepth == 1 && impact.Thread.PID == peer.TID && impact.OnChain && impact.DominantImpactMs > 0 {
						mechanism = "sleep_dependency"
						break
					}
				}
				add(mechanism, workbenchPairedThreadName(peer.Name), peer.TID, int64(peer.CoveredMs*1e6+.5), foldInterval{}, peer.FirstLine)
			}
		}
	}
	if len(ioWait) > 0 && stats.IOInFlight != nil {
		files := make(map[int]*FileFields)
		for _, event := range idx.Events {
			if event.PID == tid && event.FileFields != nil && event.FileFields.Dev != "" && event.FileFields.Ino != "" {
				files[event.Line] = event.FileFields
			}
		}
		for _, group := range stats.IOInFlight.Groups {
			for _, member := range group.Members {
				file := files[member.IssueLine]
				if file == nil || group.SourcePath != idx.TraceArtifacts[0].SourcePath || member.IssueThread.PID != tid {
					continue
				}
				key := "dev " + file.Dev + " ino " + file.Ino
				for _, wait := range ioWait {
					add("io_blocking", key, tid, 0,
						foldInterval{start: max(wait.StartTs, member.ActualStartTs), end: min(wait.EndTs, member.ActualEndTs)},
						member.IssueLocalLine, member.CompleteLocalLine, wait.BlockedReasonLine)
				}
			}
		}
	}
	if q.runCancel.fired() {
		return nil
	}
	for _, witness := range witnesses {
		for _, span := range foldIntervalUnion(witness.spans) {
			witness.row.AmountNS += jointTimeNS(span.end) - jointTimeNS(span.start)
		}
		slices.Sort(witness.row.Lines)
		witness.row.Lines = slices.Compact(witness.row.Lines)
		out.Contributions = append(out.Contributions, witness.row)
	}
	slices.SortFunc(out.Contributions, func(a, b types.WorkbenchFramePairedContribution) int {
		return cmp.Or(cmp.Compare(a.Mechanism, b.Mechanism), cmp.Compare(a.Identity, b.Identity))
	})
	return out
}
