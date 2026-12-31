package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func captureExplorerNativeReferenceItems(t *testing.T, ctx *types.AgentContext) json.RawMessage {
	t.Helper()
	return captureExplorerCompletionField(t, ctx, "properties", "native_fact_handoff", "properties", "interpretation_units", "items", "properties", "native_refs", "items")
}

func captureExplorerCompletionField(t *testing.T, ctx *types.AgentContext, path ...string) json.RawMessage {
	t.Helper()
	ctx.AgentName, ctx.Stage = types.AgentExplorer, types.StageExplore
	reg := tool.NewRegistry()
	tool.RegisterDefaults(reg)
	reg.Register(&tool.EmitInvestigationComplete{})
	capture := &traceTeachingCaptureLLM{stop: errors.New("capture native reference choices")}
	sk := traceTeachingSkill(t, "explore-skill")
	sk.ToolSuggestions = append(sk.ToolSuggestions, "emit_investigation_complete")
	_, err := NewExplorerAgent(&Dependencies{LLM: capture, Tools: reg, MaxIterations: 1}).Execute(ctx, sk)
	if !errors.Is(err, capture.stop) || capture.calls != 1 {
		t.Fatalf("Explorer schema capture failed: %v", err)
	}
	for _, schema := range capture.tools {
		if schema.Name != "emit_investigation_complete" {
			continue
		}
		raw := schema.Parameters
		for _, key := range path {
			var level map[string]json.RawMessage
			if json.Unmarshal(raw, &level) != nil || level[key] == nil {
				t.Fatalf("missing %q in actual Explorer completion schema", key)
			}
			raw = level[key]
		}
		return raw
	}
	t.Fatal("Explorer omitted completion schema")
	return nil
}

func TestExplorerNativeReferenceRowNotes(t *testing.T) {
	for _, mode := range []string{"full_roster", "groups_only", "deleted_note"} {
		t.Run(mode, func(t *testing.T) {
			ctx, result, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
			var group *types.ObservationRecord
			for i := range result.Observations {
				if result.Observations[i].Predicate == types.RuntimeIOInFlightGroupsPredicate {
					group = &result.Observations[i]
					break
				}
			}
			if group == nil {
				t.Fatal("missing IO group publication")
			}
			if mode != "full_roster" {
				result.Observations = []types.ObservationRecord{*group}
			}
			publication, ok := types.DecodeRuntimeMeasurementPublication(*group)
			if !ok {
				t.Fatal("invalid IO group publication")
			}
			var table *types.RuntimeMeasurementTable
			for i := range publication.Tables {
				if publication.Tables[i].View == types.RuntimeMeasurementDistribution {
					table = &publication.Tables[i]
				}
			}
			if table == nil || len(table.RowLabels) != 5 || len(table.RowNoteIndices) != 5 {
				t.Fatal("missing original group annotations")
			}
			notes := map[int]string{}
			for row, index := range table.RowNoteIndices {
				notes[row] = table.Notes[index]
			}
			if mode == "deleted_note" {
				index := table.RowNoteIndices[1]
				table.Notes = append(table.Notes[:index], table.Notes[index+1:]...)
				delete(notes, 1)
			}
			data, err := json.Marshal(publication)
			if err != nil {
				t.Fatal(err)
			}
			const prefix = types.TraceNoteKeyRuntimeMeasurement + "="
			for i, note := range group.RichNotes {
				if strings.HasPrefix(note, prefix) {
					group.RichNotes[i] = prefix + string(data)
				}
			}
			ctx.Mutable.ResetDispatchToolResults()
			ctx.Mutable.AppendDispatchToolResult(result)
			ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{result}})
			got := captureExplorerNativeReferenceItems(t, ctx)
			var items struct {
				Branches []struct {
					Description string
					Properties  map[string]struct{ Enum []string }
				} `json:"oneOf"`
			}
			if err := json.Unmarshal(got, &items); err != nil {
				t.Fatal(err)
			}
			if len(got) > nativePresentationNavigationByteLimit || bytes.Count(got, []byte("row_notes_by_zero_based_index"))+bytes.Count(got, []byte("row_labels_zero_based")) > 1 {
				t.Fatal("exceeded reference budget or exposed annotations outside the original description")
			}
			for _, b := range items.Branches {
				if b.Properties["observation_id"].Enum[0] != group.ID || b.Properties["view"].Enum[0] != string(table.View) {
					continue
				}
				var scope types.RuntimeMeasurementSourceTitleBasis
				if json.Unmarshal([]byte(b.Description), &scope) != nil || scope.OriginalSource != group.SourceRef.Path || scope.QueryWindow != "[1,1.01) s" || !strings.Contains(scope.ReferenceLimit, types.IORequestStateBoundary) {
					t.Fatalf("lost original source, scope or limits: %s", b.Description)
				}
				// Compute the original description from the current bound table.
				// The absolute source path affects the remaining schema bytes.
				receipt := types.AnswerRuntimeMeasurementReceipt{ObservationID: group.ID, View: table.View}
				if !types.BindRuntimeMeasurementReceipt(&receipt, types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract) {
					t.Fatal("reference did not bind")
				}
				original, current := investigationNativeTableContext(*receipt.BoundTable)
				if !current || len(b.Properties) != 3 {
					t.Fatal("changed reference eligibility or model properties")
				}
				baseDescription, _ := json.Marshal(original)
				before, _ := json.Marshal(b.Description)
				after, _ := json.Marshal(string(baseDescription))
				base := bytes.Replace(got, before, after, 1)
				t.Logf("%d branches; base=%d items=%d remaining=%d", len(items.Branches), len(base), len(got), nativePresentationNavigationByteLimit-len(got))
				variant := func(field string, value any) []byte {
					extra, _ := json.Marshal(value)
					enriched, _ := json.Marshal(strings.TrimSuffix(string(baseDescription), "}") + `,"` + field + `":` + string(extra) + "}")
					return bytes.Replace(base, after, enriched, 1)
				}
				want := variant("row_notes_by_zero_based_index", notes)
				if len(want) > nativePresentationNavigationByteLimit {
					want = variant("row_labels_zero_based", table.RowLabels)
				}
				if len(want) > nativePresentationNavigationByteLimit {
					want = base
				}
				if !bytes.Equal(got, want) {
					t.Fatalf("native row navigation changed addresses or offered incorrect annotations: got %d bytes, want %d", len(got), len(want))
				}
				return
			}
			t.Fatal("missing current IO distribution reference")
		})
	}
}
