package context_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC431FirstDispatchPublicQuery(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/hmosperf_business_io_chain/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(path)
	for _, tc := range []struct {
		name   string
		end    float64
		replay bool
	}{
		{"observed", 1.050, false},
		{"switch outside", 1.0455, false},
		{"foreign payload", 1.050, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rm := types.RequestModel{RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis}}
			bus := &types.BusContext{RepoRoot: dir, WorkDir: t.TempDir(), Mutable: types.NewMutableState("Explain the wakeup and dispatch"), AnalysisIR: &types.AnalysisIR{RequestModel: rm}}
			bus.Mutable.SetRequestModel(rm)
			raw, _ := json.Marshal(map[string]any{"view": "wakeup_chain", "source": "path", "path": path, "pid": 100, "time_start": 1, "time_end": tc.end, "trace_flavor": "harmony_hitrace"})
			result, err := (&tool.TraceQuery{}).Execute(bus, raw)
			if err != nil || !result.Success {
				t.Fatalf("query: %v %s", err, result.Summary)
			}
			for i := range result.Observations {
				if tc.replay {
					result.Observations[i].SourceRef.PayloadRef += ".other"
				}
			}
			bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{result, result}})
			ledger := types.CompileObservationLedger(types.ObservationLedgerInputFromBusContext(bus, 0))
			witness := false
			for _, r := range ledger.Records {
				if d, e, ok := types.DecodeTraceWakeupFirstDispatch(r); ok {
					if e.Line != 15 || d.Line != 17 || d.CPU != 1 || d.Timestamp != 1.046 {
						t.Fatalf("unexpected dispatch %+v", d)
					}
					witness = true
				}
			}
			if witness != (tc.end == 1.05 && !tc.replay) {
				t.Fatalf("native dispatch witness=%t", witness)
			}
			got := ctxbuilder.BuildAgentContext(bus, types.AgentFinalizer, types.StageFinalize).TraceWaitEvidence
			if !strings.Contains(got, "document-worker-200 → app-main-100") {
				t.Fatalf("missing base edge: %s", got)
			}
			want := 0
			if witness {
				want = 1
			}
			if strings.Count(got, "first_dispatch=") != want || strings.Count(got, "first_dispatch=1.046s CPU1 ready=1.000ms") != want {
				t.Fatalf("expected %d same-source switch-in(s) on the measured edge", want)
			}
		})
	}
}
