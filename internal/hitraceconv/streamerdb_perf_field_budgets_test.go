package hitraceconv

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracewire"
)

// The SQLite resolver, flat display and exact frame carrier have distinct
// budgets and coordinate systems. The aggregate string still uses the legacy
// presentation cleanup; individual identified frames must not use it.
func TestTraceDBPerfIndependentFrameAndLeafBudgets(t *testing.T) {
	for _, tc := range []struct {
		name, symbol, dso, wantStatus string
		frames, withholdDSO           bool
	}{
		{"exact-pipe", "ns|A::b", "/lib/a|b.so", "symbolized", true, false},
		{"boundary-512", strings.Repeat("界", 170) + "xy", "/lib/a", "symbolized", true, false},
		{"boundary-513", strings.Repeat("界", 171), "/lib/a", string(tracewire.PerfSymbolizationLeafOverBudget), false, false},
		{"exact-boundary-spelling", " name ", "/lib/a", string(tracewire.PerfSymbolizationLeafSpellingUnavailable), true, false},
		{"dso-513", "name", strings.Repeat("d", 513), string(tracewire.PerfSymbolizationLeafDSOUnavailable), false, true},
		{"dso-edge-space", "name", " /lib/a ", string(tracewire.PerfSymbolizationLeafDSOUnavailable), true, true},
		{"resolver-boundary-4096", strings.Repeat("x", 4096), "/lib/a", string(tracewire.PerfSymbolizationLeafOverBudget), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			statements := []string{"CREATE TABLE perf_thread (thread_id,process_id,thread_name)", "INSERT INTO perf_thread VALUES (50,500,'worker')",
				"CREATE TABLE data_dict (id,data)", "CREATE TABLE perf_files (file_id,serial_id,symbol,path)", "CREATE TABLE perf_callchain (id,callchain_id,depth,name,ip,file_id,symbol_id)",
				"CREATE TABLE perf_sample (id,callchain_id,timestamp_trace,thread_id,event_count,cpu_id,thread_state)",
				fmt.Sprintf("INSERT INTO data_dict VALUES (1,'%s')", tc.symbol), fmt.Sprintf("INSERT INTO perf_files VALUES (3,4,'file_symbol','%s')", tc.dso),
				"INSERT INTO perf_callchain VALUES (8,9,0,1,64,3,4)", "INSERT INTO perf_sample VALUES (1,9,1000,50,19,2,'Running')"}
			coverage, line := exportTraceDBPerfB3AFixture(t, statements, traceDBPerfB3AIdentity(), traceDBLifecycleIndex{}, true, map[int64][]traceDBRunningInterval{1: {{Start: 900, End: 1100, CPU: 2, PrefixMaxEnd: 1100}}})
			_, body, found := strings.Cut(line, "perf_sample: ")
			if !found {
				t.Fatalf("missing sample")
			}
			fields, err := tracewire.ParsePerfKV(body)
			if err != nil {
				t.Fatal(err)
			}
			kv := map[string]string{}
			for _, f := range fields {
				kv[f.Key] = f.Value
			}
			if traceDBPerfCoverage(t, coverage, "perf_sample").RowsEmitted != 1 || kv["sample_weight"] != "19" || kv["ip"] != "0x40" || kv["symbolization_status"] != tc.wantStatus {
				t.Fatal("lost sample/weight/IP or wrong status")
			}
			wantSymbol, wantDSO := tc.symbol, tc.dso
			if tc.wantStatus != "symbolized" {
				wantSymbol = ""
			}
			if tc.withholdDSO {
				wantDSO = ""
			}
			if kv["symbol"] != wantSymbol || kv["dso"] != wantDSO {
				t.Fatal("flat dimension invented or changed")
			}
			wantDisplay := traceDBPerfOptionalLabel(tc.symbol)
			if len(wantDisplay) > tracewire.MaxPerfCallchainBytes {
				wantDisplay = ""
				if kv["callchain_status"] != string(tracewire.PerfCallchainDisplayOverBudget) {
					t.Fatal("missing display quality")
				}
			}
			if kv["callchain"] != wantDisplay {
				t.Fatal("legal display changed or oversized prefix published")
			}
			stack, ok := tracewire.DecodePerfFrames(kv["frames_v1"])
			if !ok || tc.frames != (stack.Status == "available") {
				t.Fatal("wrong exact frame status")
			}
			if tc.frames && (len(stack.Frames) != 1 || stack.Frames[0].Symbol != tc.symbol || stack.Frames[0].DSO != tc.dso || stack.Frames[0].SourceRef != "perf_callchain:8/callchain:9") {
				t.Fatal("raw identity/spelling/reference mutated")
			}
			if !tc.frames && (len(stack.Frames) != 0 || stack.Status != "frame_budget_or_metadata_unavailable") {
				t.Fatal("false partial path")
			}
		})
	}
}
