package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// identityBoundedInventoryState is a finalizer state with n event
// inventories of one capture of 400 marker events, each query a different
// 50 ms window, the capture lying in a deep directory: the preview's row
// share leaves each query object so little room that its bounder omits its
// largest fields, the capture path first.
func identityBoundedInventoryState(t *testing.T, n int) *types.AgentContext {
	t.Helper()
	dir := t.TempDir()
	deep := dir
	for i := 0; i < 14; i++ {
		deep = filepath.Join(deep, strings.Repeat("d", 60)+strconv.Itoa(i))
	}
	if err := os.MkdirAll(deep, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(deep, "scoped-business.trace")
	var lines strings.Builder
	for i := 0; i < 400; i++ {
		pid := strconv.Itoa(11 + i%7)
		lines.WriteString("main-" + pid + " (" + pid + ") [000] .... " + strconv.FormatFloat(1.0+0.001*float64(i), 'f', 6, 64) +
			": tracing_mark_write: B|" + pid + "|jank_event_sync: start_ts=" + strconv.Itoa(900000000+i*1000000) + ", end_ts=" + strconv.Itoa(950000000+i*1000000) +
			", jank_frames=" + strconv.Itoa(i%9+1) + ", appid=" + pid + "\n")
	}
	if err := os.WriteFile(path, []byte(lines.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	var results []types.ToolResult
	for i := 0; i < n; i++ {
		wire, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "event_search",
			"time_start": strconv.FormatFloat(1.0+0.01*float64(i), 'f', 6, 64), "time_end": strconv.FormatFloat(1.05+0.01*float64(i), 'f', 6, 64), "limit": 40})
		result, err := (&tool.TraceQuery{}).Execute(&types.BusContext{RepoRoot: dir, WorkDir: dir}, wire)
		if err != nil || !result.Success {
			t.Fatalf("public event_search failed: %v / %s", err, result.Summary)
		}
		results = append(results, result)
	}
	ctx := traceEventInventoryPublicContext(results)
	ctx.Stage, ctx.AgentName = types.StageFinalize, types.AgentFinalizer
	start, end := 1.0, 1.5
	ctx.AnalysisIR.RequestModel.Intent = types.IntentReturnValue
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet,
		FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactOccurrenceTime}}
	ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow,
		TimeStart: &start, TimeEnd: &end, SourceQuote: "[1,1.5) seconds"}
	return ctx.ShallowClone()
}

// HMC §378 RE-B1 rung (cap), R-378-7 §3 and R4: a preview object whose
// bounder omitted metadata keeps the object the bounder left — its source is
// not rewritten, so a field the omission declares never comes back — and the
// request still round-trips to today's lines.
func TestFinalizerPreviewObjectKeepsTheSourceItsBounderLeft(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	expanded, compacted := dispatchExpandedAndCompacted(t, identityBoundedInventoryState(t, 32), sk, dynamicContextRoomyWindow)
	if plan := compacted.eval.promptBudget.NativeLedgerPlan; plan == nil || !plan.InventoryPublished {
		t.Fatalf("fixture: the preview must be published: %+v", plan)
	}
	bounded, pathOmitted := 0, 0
	for _, line := range strings.Split(compacted.dynamic, "\n") {
		if !strings.HasPrefix(line, "- {") || !strings.Contains(line, `"prompt_metadata_omission"`) {
			continue
		}
		var view struct {
			Source   map[string]any `json:"source"`
			Omission struct {
				Fields []string `json:"fields"`
			} `json:"prompt_metadata_omission"`
		}
		if err := json.Unmarshal([]byte(line[2:]), &view); err != nil {
			t.Fatalf("malformed preview object: %v", err)
		}
		for _, field := range view.Omission.Fields {
			if key, ok := strings.CutPrefix(field, "/source/"); ok {
				bounded++
				if key == "path" {
					pathOmitted++
				}
				if _, present := view.Source[key]; present {
					t.Errorf("the preview object declares %s omitted but prints it: %.300s", field, line)
				}
			}
		}
		if _, named := view.Source["query_record"]; named {
			t.Errorf("a bounded preview object's source was rewritten: %.300s", line)
		}
	}
	if bounded == 0 || pathOmitted == 0 {
		t.Fatalf("fixture: the bounder must omit source fields, the capture path among them: %d omitted source fields, %d paths", bounded, pathOmitted)
	}
	assertIdentityRoundTrip(t, "bounded preview objects", expanded, compacted)
}
