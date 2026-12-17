package tracequery

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

const databaseOperationPrefix = `^(?:[A-Za-z_$][\w$]*(?:::|[.#]))*(`
const databaseOperationSuffix = `)(?:$|[ \t(\[|])`

var (
	databaseQueryMarker  = regexp.MustCompile(databaseOperationPrefix + `sqlite3_step|SQLiteConnection[.#]execute(?:For\w+)?|RdbStore::(?:Query|ExecuteSql)` + databaseOperationSuffix)
	databaseLockMarker   = regexp.MustCompile(databaseOperationPrefix + `SQLiteConnectionPool[.#]waitForConnection(?:Locked)?|sqlite3_blocking_step` + databaseOperationSuffix)
	databaseCommitMarker = regexp.MustCompile(databaseOperationPrefix + `SQLiteSession[.#]endTransaction|sqlite3BtreeCommitPhase(?:One|Two)` + databaseOperationSuffix)
)

var databaseMarkerRules = [...]struct {
	token   string
	pattern *regexp.Regexp
	states  []ThreadState
	detail  string
}{
	{types.TraceDatabaseQuery, databaseQueryMarker, []ThreadState{StateRunning},
		"The execution marker identifies the operation. SQL text and frame dependency require separate evidence."},
	{types.TraceDatabaseLock, databaseLockMarker, []ThreadState{StateSSleep, StateDSleep, StateIOWait},
		"Connection-pool waits can reflect queueing. Lock type, owner and frame dependency require separate evidence."},
	{types.TraceDatabaseCommit, databaseCommitMarker, []ThreadState{StateRunning, StateRunnable, StateSSleep, StateDSleep, StateIOWait},
		"Ending a transaction can include rollback or nested transaction completion. The outcome, durability and frame dependency require separate evidence."},
}

func measureDatabaseMechanisms(idx *Index, q Query, target ThreadRef, stats WindowStats, cache *chainQueryCache) []RootCauseRankItem {
	if q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart {
		return nil
	}
	type databaseCall struct {
		span      TraceSpanSummary
		operation string
	}
	var calls [len(databaseMarkerRules)][]databaseCall
	for _, span := range completePhysicalThreadMarkers(idx, target.PID, stats.traceSpanFullInventory, nil) {
		name := semanticVocabOperationHead(span.Name)
		for i, rule := range databaseMarkerRules {
			if match := rule.pattern.FindStringSubmatch(name); match != nil {
				calls[i] = append(calls[i], databaseCall{span, strings.ReplaceAll(match[1], "#", ".")})
				break
			}
		}
	}
	var items []RootCauseRankItem
	for i, rule := range databaseMarkerRules {
		if len(calls[i]) == 0 {
			continue
		}
		timeline := cache.timeline(q, target)
		if timeline.IntegrityFailure != "" || timeline.MeasurementDomain == nil {
			return nil
		}
		hitsByState := map[ThreadState][]foldInterval{}
		operations := map[string]bool{}
		var members []TraceSpanSummary
		var lineStart, lineEnd int
		for _, call := range calls[i] {
			contributes := false
			for _, interval := range timeline.Intervals {
				if !slices.Contains(rule.states, interval.State) {
					continue
				}
				start := max(call.span.StartTs, interval.StartTs, q.TimeStart)
				end := min(call.span.EndTs, interval.EndTs, q.TimeEnd)
				if start < end {
					hitsByState[interval.State] = append(hitsByState[interval.State], foldInterval{start: start, end: end})
					contributes = true
				}
			}
			if contributes {
				if len(members) == 0 || call.span.StartLine < lineStart {
					lineStart = call.span.StartLine
				}
				lineEnd = max(lineEnd, call.span.EndLine)
				members = append(members, call.span)
				operations[call.operation] = true
			}
		}
		var hits []foldInterval
		var totalNS int64
		msByState := map[ThreadState]float64{}
		for _, state := range rule.states {
			union := foldIntervalUnion(hitsByState[state])
			var stateNS int64
			for _, hit := range union {
				stateNS += jointTimeNS(hit.end) - jointTimeNS(hit.start)
			}
			hits = append(hits, union...)
			totalNS += stateNS
			msByState[state] = float64(stateNS) / 1e6
		}
		// Workbench applies the minimum to the union for the mechanism.
		// Nested calls share the same scheduler intervals.
		if totalNS < 1_000_000 {
			continue
		}
		ms := float64(totalNS) / 1e6
		label := strings.Join(slices.Sorted(maps.Keys(operations)), ", ")
		var stateDetails []string
		for _, state := range rule.states {
			if value := msByState[state]; value > 0 {
				name := strings.ReplaceAll(string(state), "_", " ")
				stateDetails = append(stateDetails, fmt.Sprintf("%s %.3f ms", name, value))
			}
		}
		item := rootCauseItem(rule.token, target, ms, 1, lineStart, lineEnd, "window_stats.database_thread_call",
			fmt.Sprintf("%s spent %.3f ms in measured scheduler states (%s) inside complete synchronous %s calls. %s",
				threadLabel(target), ms, strings.Join(stateDetails, ", "), label, rule.detail))
		item.PhysicalSourcePath = members[0].SourcePath
		item.SpanName, item.SpanKind = label, "sync"
		item.EffectiveImpactMs = ms
		item.RunningMs, item.RunnableMs = msByState[StateRunning], msByState[StateRunnable]
		item.SleepMs, item.DStateMs, item.IOWaitMs = msByState[StateSSleep], msByState[StateDSleep], msByState[StateIOWait]
		item.ChainRelevance = "on_chain"
		item.Causality, item.OnChainBasis = RootCauseCausalitySelfWallClock, RootCauseOnChainBasisSelfWallClockInterval
		if rule.token == types.TraceDatabaseQuery {
			item.DominantState, item.SemanticClass = string(StateRunning), rule.token
			item.OwnWorkOnCPUMs = ms
			item.Causality, item.OnChainBasis = RootCauseCausalitySelfDeterministic, RootCauseOnChainBasisSelfDeterministicSpan
		}
		item.semanticMemberIntervals = foldIntervalUnion(hits)
		item.StartTs, item.EndTs = item.semanticMemberIntervals[0].start, item.semanticMemberIntervals[len(item.semanticMemberIntervals)-1].end
		item.MemberLineRanges = (SemanticSpanFamily{Members: members}).MemberLineRangeEntries()
		items = append(items, item)
	}
	return items
}
