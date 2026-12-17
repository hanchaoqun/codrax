package tracequery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHarmonyRemainingStagesPartitionWait(t *testing.T) {
	raw, err := os.ReadFile("testdata/database_mechanisms.ftrace")
	if err != nil {
		t.Fatal(err)
	}
	trace := strings.ReplaceAll(string(raw), "comm=db", "comm=UniRender")
	trace = strings.ReplaceAll(trace, "db-100", "UniRender-100")
	for old, stage := range map[string]string{
		"android.database.sqlite.SQLiteSession#endTransaction":           "PostAndWait",
		"android.database.sqlite.SQLiteConnectionPool#waitForConnection": "RSSubThread::DrawableCache [surface]",
		"libsqlite::sqlite3BtreeCommitPhaseOne":                          "SwapBuffers",
	} {
		trace = strings.ReplaceAll(trace, old, "H:"+stage)
	}
	path := filepath.Join(t.TempDir(), "rs.ftrace")
	if err := os.WriteFile(path, []byte(trace), 0600); err != nil {
		t.Fatal(err)
	}
	idx, err := BuildIndex(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	q := Query{View: "root_cause_rank", PID: 100, TimeStart: 5, TimeEnd: 5.020, TimeStartSet: true, TimeEndSet: true}
	rank := BuildRootCauseRank(idx, q)
	want := map[string][3]float64{
		types.TraceOHRSCacheWait:   {2, 0, 0},
		types.TraceOHRSOutputWait:  {0, 2, 0},
		types.TraceOHRSHandoffWait: {0, 0, 3},
	}
	for _, row := range rank.Items {
		states, ok := want[row.Type]
		if !ok {
			continue
		}
		if row.Rank <= 0 || row.SleepMs != states[0] || row.DStateMs != states[1] || row.IOWaitMs != states[2] ||
			row.EffectiveImpactMs != states[0]+states[1]+states[2] {
			t.Fatalf("wrong blocking owner: %s %+v", row.Type, row)
		}
		delete(want, row.Type)
	}
	if len(want) != 0 {
		t.Fatalf("missing blocking owners %v", want)
	}
}

func TestHarmonyRemainingStagesTransactionOwnership(t *testing.T) {
	child := TraceSpanSummary{StartLine: 2, EndLine: 3, StartTs: 1.01, EndTs: 1.02, Thread: ThreadRef{PID: 300, TGID: 300}}
	parent := TraceSpanSummary{StartLine: 1, EndLine: 4, StartTs: 1, EndTs: 1.03, Thread: child.Thread}
	apps := map[int]ThreadRef{100: {PID: 100, TGID: 100}}
	for _, tc := range []struct {
		parent, child string
		want          bool
	}{
		{"[100,9]", "[pid:100, index:9]", true},
		{"[100,9] cache(200,9) skip to[300,2]", "[pid:100, index:9]", true},
		{"cache[100,9]", "[pid:100, index:9]", false},
		{"skip to[100,9]", "[pid:100, index:9]", false},
		{"[100,9] cache[100,9]", "[pid:100, index:9]", false},
		{"[100,10]", "[pid:100, index:9]", false},
		{"[200,9]", "[pid:200, index:9]", false},
		{"[100,2147483648]", "[pid:100, index:2147483648]", false},
		{"[100,9] unknown", "[pid:100, index:9]", false},
	} {
		parent.Name = "H:RSMainThread::ProcessCommandUni " + tc.parent
		if got := harmonyRSSelectedTransaction(tc.child, child, []TraceSpanSummary{parent}, apps); got != tc.want {
			t.Errorf("%s under %s: got %v, want %v", tc.child, tc.parent, got, tc.want)
		}
	}
}
