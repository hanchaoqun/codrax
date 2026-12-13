package tracequery

import (
	"math"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestDatabaseMechanismsMeasureClosedCallsByState(t *testing.T) {
	data, err := os.ReadFile("testdata/database_mechanisms.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	trace := string(data)
	without := func(term string) string {
		var kept strings.Builder
		for _, line := range strings.SplitAfter(trace, "\n") {
			if !strings.Contains(line, term) {
				kept.WriteString(line)
			}
		}
		return kept.String()
	}
	lookalikes := strings.NewReplacer("SQLiteSession#endTransaction", "SQLiteSession#endTransactionLater",
		"H:OHOS::NativeRdb::RdbStore::Query", "SELECT * FROM books",
		"sqlite3_step", "wrapper(sqlite3_step)", "SQLiteConnection#executeForCursorWindow", "SQLiteConnection#executeBatchForLater",
		"SQLiteConnectionPool#waitForConnection", "SQLiteConnectionPool#waitForConnectionAsync",
		"SQLiteConnectionPool.waitForConnectionLocked", "comment SQLiteConnectionPool.waitForConnectionLocked",
		"sqlite3BtreeCommitPhaseOne", "sqlite3BtreeCommitPhaseOneInternal", "sqlite3_blocking_step", "sqlite3_blocking_step_debug").Replace(trace)
	const dbThread = "         db-100 (100) [001] .... "
	asyncOnly := strings.NewReplacer(
		dbThread+"5.003000: sched_switch", dbThread+"5.002000: tracing_mark_write: S|100|sqlite3_blocking_step|42\n"+dbThread+"5.003000: sched_switch",
		dbThread+"5.019000: sched_switch", dbThread+"5.018000: tracing_mark_write: F|100|sqlite3_blocking_step|42\n"+dbThread+"5.019000: sched_switch",
	).Replace(without("tracing_mark_write:"))
	type split struct{ running, runnable, sleep, d, io float64 }
	all := map[string]split{
		types.TraceDatabaseQuery:  {running: 1.1},
		types.TraceDatabaseLock:   {sleep: 2, d: 2, io: 3},
		types.TraceDatabaseCommit: {running: 7, runnable: 3, sleep: 2, d: 2, io: 3},
	}
	for _, tc := range []struct {
		name, input string
		pid         int
		start, end  float64
		process     bool
		want        map[string]split
	}{
		{"union of nested and subthreshold calls", trace, 100, 5, 5.020, false, all},
		{"same physical TID with guest marker PID", strings.ReplaceAll(trace, "B|100|", "B|3420|"), 100, 5, 5.020, false, all},
		{"nearby work on a different thread", trace, 200, 5, 5.020, false, nil},
		{"process target", trace, 100, 5, 5.020, true, nil},
		{"unclosed operations", without("tracing_mark_write: E"), 100, 5, 5.020, false, nil},
		{"async operations", asyncOnly, 100, 5, 5.020, false, nil},
		{"generic SQL and operation lookalikes", lookalikes, 100, 5, 5.020, false, nil},
		{"no scheduler observations", without("sched_"), 100, 5, 5.020, false, nil},
		{"clipped union below one millisecond", trace, 100, 5.0011, 5.0019, false, nil},
		{"clipped query union exactly one millisecond", trace, 100, 5.0011, 5.0024, false, map[string]split{
			types.TraceDatabaseQuery: {running: 1}, types.TraceDatabaseCommit: {running: 1.3},
		}},
		{"Runnable counts only toward commit", trace, 100, 5.005, 5.006, false, map[string]split{
			types.TraceDatabaseCommit: {runnable: 1},
		}},
		{"Running inside blocking step counts only toward commit", trace, 100, 5.011, 5.012, false, map[string]split{
			types.TraceDatabaseCommit: {running: 1},
		}},
		{"connection pool during ordinary Sleep", trace, 100, 5.003, 5.004, false, map[string]split{
			types.TraceDatabaseLock: {sleep: 1}, types.TraceDatabaseCommit: {sleep: 1},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := buildTraceIndex(t, "database-mechanisms.ftrace", tc.input)
			q := Query{View: "root_cause_rank", PID: tc.pid, TimeStart: tc.start, TimeEnd: tc.end, TimeStartSet: true, TimeEndSet: true}
			if tc.process {
				q.TargetScope = TargetScopeProcess
			}
			q = normalizeQuery(idx, q)
			comm := "db"
			if tc.pid == 200 {
				comm = "worker"
			}
			target := ThreadRef{PID: tc.pid, TGID: tc.pid, Comm: comm}
			items := measureDatabaseMechanisms(idx, q, target, ComputeWindowStats(idx, q), newChainQueryCache(idx, q.runCancel))
			if len(items) != len(tc.want) {
				t.Fatalf("got %v, want %v", items, tc.want)
			}
			seen := map[string]bool{}
			for _, item := range items {
				want, ok := tc.want[item.Type]
				basis := RootCauseOnChainBasisSelfWallClockInterval
				if item.Type == types.TraceDatabaseQuery {
					basis = RootCauseOnChainBasisSelfDeterministicSpan
				}
				got := split{item.RunningMs, item.RunnableMs, item.SleepMs, item.DStateMs, item.IOWaitMs}
				wantMS := want.running + want.runnable + want.sleep + want.d + want.io
				if !ok || seen[item.Type] || got != want || math.Abs(RootCauseRankItemEffectiveImpactMs(item)-wantMS) > 1e-6 ||
					item.Thread.PID != tc.pid || item.OnChainBasis != basis || item.PhysicalSourcePath == "" || item.SpanName == "" ||
					len(item.MemberLineRanges) == 0 || len(item.semanticMemberIntervals) == 0 {
					t.Fatalf("incorrect %s states, rank measure or evidence: got %+v, want %+v with %s", item.Type, item, want, basis)
				}
				if item.Type == types.TraceDatabaseQuery && len(item.MemberLineRanges) != 3 {
					t.Fatalf("the nested SQLite call should remain identifiable without doubling the Running: %+v", item.MemberLineRanges)
				}
				seen[item.Type] = true
			}
		})
	}
}

func TestDatabaseMechanismsRankIndependentMeasurements(t *testing.T) {
	trace, err := os.ReadFile("testdata/database_mechanisms.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	idx := buildTraceIndex(t, "database-mechanisms-rank.ftrace", string(trace))
	q := Query{PID: 100, TimeStart: 5, TimeEnd: 5.020, TimeStartSet: true, TimeEndSet: true, Limit: 16}
	rank := BuildRootCauseRank(idx, q)
	got := map[string]float64{}
	for _, item := range rank.Items {
		switch item.Type {
		case types.TraceDatabaseQuery, types.TraceDatabaseLock, types.TraceDatabaseCommit:
			if item.Rank <= 0 || item.ChainRelevance != "on_chain" || got[item.Type] > 0 {
				t.Fatalf("%s did not retain an independent rank: rank=%d tier=%s relevance=%s", item.Type, item.Rank, item.Tier, item.ChainRelevance)
			}
			got[item.Type] = RootCauseRankItemEffectiveImpactMs(item)
		}
	}
	if len(got) != 3 || got[types.TraceDatabaseQuery] != 1.1 || got[types.TraceDatabaseLock] != 7 || got[types.TraceDatabaseCommit] != 17 {
		t.Fatalf("incorrect independently ranked database measurements: %v", got)
	}
	q.View = "window_stats"
	states := Run(idx, q).TargetWindowStates
	if states == nil || states.DeterministicRunningStatus != types.TraceRunningWorkMeasured || math.Abs(states.DeterministicRunningMs-7) > 1e-6 {
		t.Fatalf("the Running account should count the union of overlapping query and commit Running: %+v", states)
	}
}
