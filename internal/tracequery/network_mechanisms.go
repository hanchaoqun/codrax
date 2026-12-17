package tracequery

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Match a reviewed operation head, optionally qualified by a package or
// native namespace. Arguments and wrapper names cannot introduce a phase.
const networkOperationPrefix = `^(?:[A-Za-z_$][\w$]*(?:::|[.#]))*(`
const networkOperationSuffix = `)(?:$|[ \t(\[|])`

var networkHTTPCallbackMarker = regexp.MustCompile(networkOperationPrefix + `HttpExec::(?:BuildRequestCallback|RequestCallback)` + networkOperationSuffix)

var networkMarkerRules = [...]struct {
	token   string
	pattern *regexp.Regexp
	running bool
}{
	{types.TraceNetworkConnect, regexp.MustCompile(networkOperationPrefix + `tcp_v[46]_connect|Socket[.#]connect` + networkOperationSuffix), false},
	{types.TraceNetworkDNS, regexp.MustCompile(networkOperationPrefix + `getaddrinfo|android_getaddrinfofornet|InetAddress[.#]getAllByName` + networkOperationSuffix), false},
	{types.TraceNetworkProcessing, networkHTTPCallbackMarker, true},
	{types.TraceNetworkResponseWait, regexp.MustCompile(networkOperationPrefix + `tcp_recvmsg|SocketInputStream[.#](?:read|socketRead0)|SSL_read` + networkOperationSuffix), false},
	{types.TraceNetworkTLS, regexp.MustCompile(networkOperationPrefix + `SSL_connect|SSL_do_handshake|ConscryptEngine[.#]beginHandshake` + networkOperationSuffix), false},
}

// measureNetworkMechanisms implements local thread-call measurements. A
// synchronous marker and its scheduler states cannot identify an end-to-end
// request or connect a different thread's network activity to this target.
func measureNetworkMechanisms(idx *Index, q Query, target ThreadRef, stats WindowStats, cache *chainQueryCache) []RootCauseRankItem {
	if q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart {
		return nil
	}
	type phaseMember struct {
		span      TraceSpanSummary
		operation string
	}
	var phases [len(networkMarkerRules)][]phaseMember
	matched := false
	for _, marker := range completePhysicalThreadMarkers(idx, target.PID, stats.traceSpanFullInventory, nil) {
		name := semanticVocabOperationHead(marker.Name)
		for i, rule := range networkMarkerRules {
			if fields := rule.pattern.FindStringSubmatch(name); fields != nil {
				phases[i] = append(phases[i], phaseMember{marker, strings.ReplaceAll(fields[1], "#", ".")})
				matched = true
				break
			}
		}
	}
	if !matched {
		return nil
	}
	timeline := cache.timeline(q, target)
	if timeline.IntegrityFailure != "" || timeline.MeasurementDomain == nil {
		return nil
	}
	var items []RootCauseRankItem
	for i, rule := range networkMarkerRules {
		segmentSets := map[ThreadState][]foldInterval{}
		operations := map[string]bool{}
		var members []TraceSpanSummary
		var lineStart, lineEnd int
		for _, call := range phases[i] {
			callSegments := map[ThreadState][]foldInterval{}
			var callNS int64
			for _, interval := range timeline.Intervals {
				if rule.running {
					if interval.State != StateRunning {
						continue
					}
				} else if interval.State != StateSSleep && interval.State != StateDSleep && interval.State != StateIOWait {
					continue
				}
				start := max(call.span.StartTs, interval.StartTs, q.TimeStart)
				end := min(call.span.EndTs, interval.EndTs, q.TimeEnd)
				if end > start {
					callSegments[interval.State] = append(callSegments[interval.State], foldInterval{start: start, end: end})
					callNS += jointTimeNS(end) - jointTimeNS(start)
				}
			}
			// The Workbench admits each local call at 1 ms before grouping
			// qualified calls of the same phase by the union of their evidence.
			if callNS < 1_000_000 {
				continue
			}
			for state, segments := range callSegments {
				segmentSets[state] = append(segmentSets[state], segments...)
			}
			if len(members) == 0 || call.span.StartLine < lineStart {
				lineStart = call.span.StartLine
			}
			lineEnd = max(lineEnd, call.span.EndLine)
			members = append(members, call.span)
			operations[call.operation] = true
		}
		if len(members) == 0 {
			continue
		}
		var hits []foldInterval
		var totalNS int64
		msByState := map[ThreadState]float64{}
		for state, segments := range segmentSets {
			union := foldIntervalUnion(segments)
			var stateNS int64
			for _, segment := range union {
				stateNS += jointTimeNS(segment.end) - jointTimeNS(segment.start)
			}
			totalNS += stateNS
			msByState[state] = float64(stateNS) / 1e6
			hits = append(hits, union...)
		}
		label := strings.Join(slices.Sorted(maps.Keys(operations)), ", ")
		ms := float64(totalNS) / 1e6
		caliber := fmt.Sprintf("scheduler waits (Sleep %.3f ms, D-state %.3f ms, I/O wait %.3f ms)", msByState[StateSSleep], msByState[StateDSleep], msByState[StateIOWait])
		if rule.running {
			caliber = "Running CPU time"
		}
		item := rootCauseItem(rule.token, target, ms, 1, lineStart, lineEnd, "window_stats.network_thread_call",
			fmt.Sprintf("%s spent %.3f ms in measured %s inside complete synchronous %s call markers. Other nested call phases can overlap. Request identity, end-to-end latency, the remote endpoint and frame dependency require separate evidence.",
				threadLabel(target), ms, caliber, label))
		item.PhysicalSourcePath = members[0].SourcePath
		item.SpanName, item.SpanKind = label, "sync"
		item.EffectiveImpactMs = ms
		item.SleepMs, item.DStateMs, item.IOWaitMs = msByState[StateSSleep], msByState[StateDSleep], msByState[StateIOWait]
		item.ChainRelevance = "on_chain"
		item.Causality, item.OnChainBasis = RootCauseCausalitySelfWallClock, RootCauseOnChainBasisSelfWallClockInterval
		if rule.running {
			item.DominantState = string(StateRunning)
			item.RunningMs, item.OwnWorkOnCPUMs = ms, ms
			item.SemanticClass = rule.token
			item.Causality, item.OnChainBasis = RootCauseCausalitySelfDeterministic, RootCauseOnChainBasisSelfDeterministicSpan
		}
		item.semanticMemberIntervals = foldIntervalUnion(hits)
		item.StartTs, item.EndTs = item.semanticMemberIntervals[0].start, item.semanticMemberIntervals[len(item.semanticMemberIntervals)-1].end
		item.MemberLineRanges = (SemanticSpanFamily{Members: members}).MemberLineRangeEntries()
		items = append(items, item)
	}
	return items
}
