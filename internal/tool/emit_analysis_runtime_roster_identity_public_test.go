package tool

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

type publicRosterAxis struct {
	quote, role string
	scope       *types.RuntimeRosterRequest
}

func TestPublicRuntimeRosterIdentityThroughCompletion(t *testing.T) {
	group := publicRosterAxis{"list the IO groups", "member_set", &types.RuntimeRosterRequest{Level: "query_groups", PopulationID: types.RuntimeIOInFlightGroupsPredicate}}
	child := func(family string) publicRosterAxis {
		return publicRosterAxis{"list the " + family + " read pairs on device 8,0", "member_set", &types.RuntimeRosterRequest{
			Level: "group_members", PopulationID: "accepted_io_pairs", ParentGroup: map[string]string{"layer": "block", "endpoint_family": family, "device": "8,0", "operation": "R"},
		}}
	}
	rq, bio := child("block_rq"), child("block_bio")
	value := publicRosterAxis{"report the measured count", "observed_value", nil}
	for _, tc := range []struct {
		name        string
		input, want []publicRosterAxis
		reject      []string // Each on its own must be insufficient.
		accept      []string
	}{
		{"same label different parents", []publicRosterAxis{rq, bio}, []publicRosterAxis{rq, bio}, []string{"block_rq", "block_bio"}, []string{"block_rq", "block_bio"}},
		{"same label parent and child", []publicRosterAxis{group, rq}, []publicRosterAxis{group, rq}, []string{"groups", "block_rq"}, []string{"groups", "block_rq"}},
		{"duplicate identity", []publicRosterAxis{rq, rq}, []publicRosterAxis{rq}, []string{"block_bio"}, []string{"block_rq", "block_rq"}},
		{"different roles", []publicRosterAxis{rq, value}, []publicRosterAxis{rq, value}, []string{"block_bio"}, []string{"block_rq"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Restart only between independent choices: within each run the valid
			// retry must succeed on the very same previously rejected context.
			for _, first := range tc.reject {
				t.Run("reject "+first+" then retry", func(t *testing.T) {
					bus, selectors := publicRosterAnalysisAndQuery(t, tc.input)
					dims := bus.AnalysisIR.RequestModel.RequestedAnswerDimensions.Dimensions
					if len(dims) != len(tc.want) {
						t.Errorf("emit_analysis kept %d of %d expected axes: %+v", len(dims), len(tc.want), dims)
					} else {
						for i, w := range tc.want {
							d := dims[i]
							if d.Index != i+1 || !d.Required || d.Label != "roster" || string(d.Role) != w.role || d.SourceQuote != w.quote || !reflect.DeepEqual(d.RuntimeRoster, w.scope) {
								t.Errorf("axis %d changed identity: %+v; want %+v", i+1, d, w)
							}
						}
					}
					submit := func(keys ...string) types.ToolResult {
						t.Helper()
						var receipts []types.AnswerRuntimeMeasurementReceipt
						for _, k := range keys {
							r, ok := selectors[k]
							if !ok {
								t.Fatalf("no published %q selector", k)
							}
							receipts = append(receipts, r)
						}
						data, _ := json.Marshal(map[string]any{"reason": "verified data", "confidence": "high", "result_kind": "resolved", "runtime_measurement_member_sets": receipts})
						r, e := (&EmitInvestigationComplete{}).Execute(bus, data)
						if e != nil {
							t.Fatal(e)
						}
						return r
					}
					r := submit(first)
					if r.Success || bus.Mutable.IsInvestigationComplete() || len(bus.Mutable.InvestigationMeasurementMemberSets()) != 0 || !strings.Contains(r.Summary, "runtime_measurement_member_sets") {
						t.Fatalf("incomplete selection %q not rejected cleanly: %s", first, r.Summary)
					}
					r = submit(tc.accept...)
					// A non-roster role survives analysis but does not demand another roster receipt.
					if !r.Success || !bus.Mutable.IsInvestigationComplete() {
						t.Fatalf("same-context retry %v did not complete: %s", tc.accept, r.Summary)
					}
					got := bus.Mutable.InvestigationMeasurementMemberSets()
					want := map[string]bool{}
					for _, k := range tc.accept {
						want[selectors[k].ObservationID] = true
					}
					if len(got) != len(want) {
						t.Fatalf("stored %d receipts, want %d distinct selections", len(got), len(want))
					}
					for _, receipt := range got {
						if !want[receipt.ObservationID] {
							t.Fatalf("unexpected stored receipt: %+v", receipt)
						}
						delete(want, receipt.ObservationID)
					}
				})
			}
		})
	}
}

func publicRosterAnalysisAndQuery(t *testing.T, axes []publicRosterAxis) (*types.BusContext, map[string]types.AnswerRuntimeMeasurementReceipt) {
	t.Helper()
	file, err := filepath.Abs("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	file, err = filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	const sourceBoundary = "do not inspect source code"
	phrases := []string{sourceBoundary, "1.0..1.01"}
	var rows []map[string]any
	for i, a := range axes {
		phrases = append(phrases, a.quote)
		row := map[string]any{"index": i + 1, "label": "roster", "role": a.role, "source_quote": a.quote, "required": true}
		if a.scope != nil {
			row["runtime_roster"] = a.scope
		}
		rows = append(rows, row)
	}
	raw := strings.Join(phrases, "; ")
	_, p := mixedRuntimePayload(t, "causal_attribution", false, true)
	p["requested_answer_dimensions"] = map[string]any{"is_dimensioned_answer": true, "confidence": .95, "dimensions": rows}
	p["runtime_question_profile"] = map[string]any{"scope": "bounded_fact_set", "fact_families": []string{"count_or_duration"}, "runtime_work_relation_requested": false, "frame_causality_requested": false, "source_quote": axes[0].quote, "confidence": .95}
	p["runtime_artifact_scope_profile"] = map[string]any{"requested_scope": "explicit_time_window", "time_start": 1.0, "time_end": 1.01, "source_quote": "1.0..1.01", "confidence": .95}
	p["external_observation_policy"] = map[string]any{"current_source_mode": "exclude", "exclusion_kind": "explicit_user_exclusion", "current_source_exclusion_quote": sourceBoundary, "confidence": .95}
	p["predicates"].(map[string]any)["has_per_member_table"] = true
	mu := types.NewMutableState(raw)
	mu.SetPerfTrace(&types.PerfBundle{Meta: types.PerfMeta{Source: file, Signals: []string{"block_rq_issue", "block_rq_complete"}}})
	bus := &types.BusContext{RepoRoot: filepath.Dir(file), WorkDir: t.TempDir(), Mutable: mu, RuntimeArtifactPreflight: types.RuntimeArtifactPreflightProfile{Active: true, Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: file, Carrier: "attachment"}}}}
	input, _ := json.Marshal(p)
	r, err := (&EmitAnalysis{}).Execute(bus, input)
	if err != nil || !r.Success || mu.RequestModel() == nil || mu.RequestModel().RequestedAnswerDimensions == nil {
		t.Fatalf("emit_analysis: %v %s", err, r.Summary)
	}
	bus.AnalysisIR = &types.AnalysisIR{RequestModel: *mu.RequestModel()}
	q, _ := json.Marshal(map[string]any{"source": "path", "path": file, "time_start": 1.0, "time_end": 1.01, "view": "window_stats"})
	r, err = (&TraceQuery{}).Execute(bus, q)
	if err != nil || !r.Success {
		t.Fatalf("trace_query: %v %s", err, r.Summary)
	}
	mu.AppendDispatchToolResult(r)
	mu.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: mu.DispatchToolResults()})
	selectors := map[string]types.AnswerRuntimeMeasurementReceipt{}
	for _, v := range types.BuildAnswerSemanticViewForBusContext(bus).RuntimeMeasurementContract.Choices() {
		m := v.MemberSet
		if m == nil {
			continue
		}
		key := ""
		switch {
		case m.PopulationID == types.RuntimeIOInFlightGroupsPredicate:
			key = "groups"
		case m.PopulationID == "accepted_io_pairs" && m.ParentGroup["device"] == "8,0" && m.ParentGroup["operation"] == "R":
			key = m.ParentGroup["endpoint_family"]
		}
		if key != "" {
			if _, exists := selectors[key]; exists {
				t.Fatalf("ambiguous public selector %q", key)
			}
			selectors[key] = types.AnswerRuntimeMeasurementReceipt{ObservationID: v.ObservationID, View: v.View}
		}
	}
	return bus, selectors
}
