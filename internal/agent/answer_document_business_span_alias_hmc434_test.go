package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Follow discovery before the targeted views and use the published reference
// for the final measurements. The earlier paired row has no state account.
func hmc434BusinessDiscovery(t *testing.T) (*types.AgentContext, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "events.systrace")
	data, err := os.ReadFile("../../eval/fixtures/hmosperf_business_io_chain/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	rm := types.RequestModel{Language: "zh", Intent: types.IntentExplain, PerfTrace: &types.PerfBundle{},
		RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedEffectVerdict,
			RuntimeWorkRelationRequested: true, FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactTargetWaitOccurrences, types.RuntimeQuestionFactIOLatency}}}
	ctx := &types.AgentContext{RepoRoot: dir, WorkDir: t.TempDir(), Language: "zh", AgentName: types.AgentFinalizer, Stage: types.StageFinalize, Mutable: types.NewMutableState("Explain the observed response and its dependency waits"), AnalysisIR: &types.AnalysisIR{RequestModel: rm}}
	ctx.Mutable.SetRequestModel(rm)
	query := func(p map[string]any) types.ToolResult {
		p["path"] = path
		raw, _ := json.Marshal(p)
		result, err := (&tool.TraceQuery{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
		if err != nil || !result.Success {
			t.Fatalf("%s: %v %s", p["view"], err, result.Summary)
		}
		ctx.Mutable.AppendDispatchToolResult(result)
		return result
	}
	query(map[string]any{"view": "event_search", "pattern": "OpenDocument", "limit": 40})
	lookup := query(map[string]any{"view": "span_window", "span_name": "OpenDocument"})
	if len(lookup.TraceBusinessSpanRefs) != 1 {
		t.Fatal("missing discovery reference")
	}
	for _, view := range []string{"thread_timeline", "wakeup_chain"} {
		query(map[string]any{"view": view, "pid": 100, "time_start": 1, "time_end": 1.05})
	}
	query(map[string]any{"view": "window_stats", "business_span_ref": lookup.TraceBusinessSpanRefs[0].Token()})
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: ctx.Mutable.DispatchToolResults()})
	return ctx, path
}

func hmc434BusinessLine(t *testing.T, prompt string) string {
	t.Helper()
	var found string
	for _, line := range strings.Split(prompt, "\n") {
		if strings.HasPrefix(line, "- 业务 \"OpenDocument\"") || strings.HasPrefix(line, "- Work \"OpenDocument\"") {
			if found != "" {
				t.Fatal("duplicate marker")
			}
			found = line
		}
	}
	if found == "" {
		t.Fatal("missing marker")
	}
	return found
}

func TestHMC434BusinessDiscoveryPublicFinalizer(t *testing.T) {
	ctx, _ := hmc434BusinessDiscovery(t)
	ledger := answerDocObservationLedger(ctx)
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeWorkRelationContract
	var owner string
	var aliases []string
	for _, r := range ledger.Records {
		if r.Predicate != types.TraceBusinessSpanPredicate || r.Object != "OpenDocument" {
			continue
		}
		if owner == "" {
			owner = r.ID
		}
		if traceQueryObservationSupplementNoteValue(r, types.TraceNoteKeyBusinessSpanSchedulerStates) != "" {
			aliases = append(aliases, r.ID)
		}
		receipt := &types.AnswerRuntimeWorkRelationReceipt{ObservationID: r.ID, Conclusion: types.RuntimeWorkRelationConclusionRelationUnproven}
		if !types.BindRuntimeWorkRelationReceipt(receipt, contract) || receipt.ObservationID != owner {
			t.Fatal("business alias or owner changed")
		}
		receipt.ObservationID, receipt.Conclusion = r.ID, types.RuntimeWorkRelationConclusionCausalContributionSupported
		if types.BindRuntimeWorkRelationReceipt(receipt, contract) {
			t.Fatal("scheduler details authorized causality")
		}
	}
	if !strings.Contains(owner, ":paired") || len(aliases) == 0 {
		t.Fatalf("missing producer prerequisites %s %v", owner, aliases)
	}
	before, _ := json.Marshal(ctx.Mutable.TurnAArtifacts())
	for _, lang := range []string{"zh", "en"} {
		ctx.Language, ctx.AnalysisIR.RequestModel.Language = lang, lang
		line := hmc434BusinessLine(t, (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil))
		measured := 0
		for _, alias := range aliases {
			if strings.Contains(line, alias) {
				measured++
			}
		}
		if !strings.Contains(line, owner) || measured != 1 || !strings.Contains(line, "run[1,1.001) S[1.001,1.045) ready[1.045,1.046) run[1.046,1.05)") || !strings.Contains(line, "44.000") {
			t.Errorf("%s: discovery must keep its ID and separately cite exactly one measured sibling of %d: %s", lang, len(aliases), line)
		}
	}
	after, _ := json.Marshal(ctx.Mutable.TurnAArtifacts())
	if string(before) != string(after) {
		t.Fatal("mutated evidence")
	}
}

func TestHMC434BusinessAliasBoundaries(t *testing.T) {
	if renderAnswerDocBusinessSpanFacts(nil, types.ObservationLedger{}) != "" {
		t.Fatal("empty context created facts")
	}
	ctx, path := hmc434BusinessDiscovery(t)
	full := answerDocObservationLedger(ctx)
	var paired, measured []types.ObservationRecord
	for _, r := range full.Records {
		if r.Predicate != types.TraceBusinessSpanPredicate {
			continue
		}
		if traceQueryObservationSupplementNoteValue(r, types.TraceNoteKeyBusinessSpanSchedulerStates) == "" {
			paired = append(paired, r)
		} else {
			measured = append(measured, r)
		}
	}
	if len(paired) != 1 || len(measured) < 2 {
		t.Fatal("missing independent publications")
	}
	line := func(ledger types.ObservationLedger) string {
		return hmc434BusinessLine(t, renderAnswerDocBusinessSpanFacts(ctx, ledger))
	}
	if got := line(full); !strings.Contains(got, "scheduler_observation_id=") || !strings.Contains(got, "scheduler_query_scope=") {
		t.Fatalf("two independent scopes lost: %s", got)
	}
	reversed := full
	reversed.Records = append(measured, paired...)
	if got := line(reversed); strings.Contains(got, paired[0].ID) || strings.Contains(got, "scheduler_observation_id=") || strings.Count(got, "ready[1.045,1.046)") != 1 {
		t.Fatalf("measurement-first row changed: %s", got)
	}
	// Keep just one complete measured query so a changed row cannot be
	// silently replaced by another valid copy of the same marker.
	one := full
	for _, alias := range measured {
		if alias.Object != "OpenDocument" {
			continue
		}
		one.Records = append([]types.ObservationRecord(nil), paired...)
		for _, r := range measured {
			if r.SourceRef.QueryScopeID == alias.SourceRef.QueryScopeID {
				one.Records = append(one.Records, r)
			}
		}
		if got := line(one); !strings.Contains(got, "scheduler_observation_id=\""+alias.ID+"\"") || !strings.Contains(got, "scheduler_query_scope=\""+alias.SourceRef.QueryScopeID+"\"") {
			t.Fatalf("single current alias was not used: %s", got)
		}
	}
	reject := func(t *testing.T, l types.ObservationLedger) {
		t.Helper()
		_, matches := types.TraceBusinessSpanDisplayFacts(l, &ctx.AnalysisIR.RequestModel, ctx.Mutable)
		if len(matches[paired[0].ID]) != 0 {
			t.Fatal("unqualified source completed a discovery row")
		}
	}
	for name, mutate := range map[string]func(*types.ObservationRecord){
		"owner":      func(r *types.ObservationRecord) { r.Subject = "app-main-101" },
		"line":       func(r *types.ObservationRecord) { r.Span.LineStart++ },
		"generation": func(r *types.ObservationRecord) { r.SourceRef.PayloadRef += ".other" },
		"clock":      func(r *types.ObservationRecord) { r.SourceRef.ClockAlignment += ".other" },
		"window":     func(r *types.ObservationRecord) { r.SourceRef.QueryWindowEndTs += 1e-9 },
		"support":    func(r *types.ObservationRecord) { r.SupportRefs = nil },
		"kind": func(r *types.ObservationRecord) {
			r.RichNotes = append(append([]string(nil), r.RichNotes...), types.TraceNoteKeySpanKind+"=async")
		},
		"negative": func(r *types.ObservationRecord) { r.Negative = true },
	} {
		t.Run(name, func(t *testing.T) {
			for i, r := range one.Records {
				if r.Object != "OpenDocument" {
					continue
				}
				l := one
				l.Records = append([]types.ObservationRecord(nil), one.Records...)
				mutate(&l.Records[i])
				reject(t, l)
			}
		})
	}
	reject(t, types.ObservationLedger{Records: one.Records})
	conflict := full
	conflict.Records = append(append([]types.ObservationRecord(nil), full.Records...), paired[0])
	conflict.Records[len(conflict.Records)-1].SourceRef.Path += ".other"
	reject(t, conflict)
	// One altered state receipt cannot be papered over by a clean sibling.
	conflict.Records = append([]types.ObservationRecord(nil), full.Records...)
	for i, r := range conflict.Records {
		if r.Object == "OpenDocument" && r.Predicate == types.TraceBusinessSpanPredicate && r.ID != paired[0].ID {
			conflict.Records[i].RichNotes = append(append([]string(nil), r.RichNotes...), types.TraceNoteKeyBusinessSpanSchedulerStates+"={}")
			break
		}
	}
	reject(t, conflict)
	// A live row alone cannot replace either the original seal or the
	// registration of the physical instance in its own query.
	original := ctx.Mutable.TurnAArtifacts()
	for _, drop := range []func(*types.ToolResult){
		func(x *types.ToolResult) { x.TraceBusinessSpanRefs = nil },
		func(x *types.ToolResult) { x.TraceQueryWindowReplay = types.TraceQueryWindowReplayRef{} },
		func(x *types.ToolResult) { x.ReusedFromRunMemo = true },
		func(x *types.ToolResult) {
			x.Observations = append([]types.ObservationRecord(nil), x.Observations...)
			for i, r := range x.Observations {
				if r.Predicate != types.TraceBusinessSpanPredicate || r.Object != "OpenDocument" {
					x.Observations[i].Value += "changed"
					return
				}
			}
			x.Observations = append(x.Observations, types.ObservationRecord{ID: "foreign"})
		},
	} {
		for _, index := range []int{1, 4} {
			copy := *original
			copy.ToolResults = append([]types.ToolResult(nil), original.ToolResults...)
			drop(&copy.ToolResults[index])
			ctx.Mutable.SetTurnAArtifacts(copy)
			reject(t, full)
		}
	}
	ctx.Mutable.SetTurnAArtifacts(*original)
	if got := line(full); !strings.Contains(got, "scheduler_observation_id=") {
		t.Fatal("original receipt did not survive negative controls")
	}
	if err := os.WriteFile(path, []byte("# different capture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	reject(t, full)
}
