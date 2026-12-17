package agent

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

type groupedQueryCapture403 struct {
	traceTeachingCaptureLLM
	first []llm.ToolSchema
}

func (c *groupedQueryCapture403) Chat(ctx context.Context, msgs []llm.Message, schemas []llm.ToolSchema, opts llm.ChatOptions) (llm.Response, error) {
	if c.calls == 0 {
		c.calls++
		c.first = append([]llm.ToolSchema(nil), schemas...)
		return llm.Response{ToolCalls: []llm.ToolCall{{ID: "groups", Name: "trace_query", Params: json.RawMessage(`{"source":"attached_trace","view":"window_stats","time_start":1,"time_end":1.01}`)}}}, nil
	}
	return c.traceTeachingCaptureLLM.Chat(ctx, msgs, schemas, opts)
}

// The natural question asks for grouped numbers plus an explanation. The
// analyzer did not classify any individual dimension as a member-set axis.
func TestHMC403ExplorerGroupedPublication(t *testing.T) {
	ctx := queryMembersHMC402(t, "io_groups")
	ctx.AgentName, ctx.Stage = types.AgentExplorer, types.StageExplore
	path := filepath.Join(ctx.RepoRoot, "events.systrace")
	m, err := traceinput.Prepare(t.Context(), traceinput.Options{InputPath: path, RuntimeAnchor: ctx.WorkDir, PreviewBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	ctx.AttachedHitrace, ctx.AttachedTraceMaterial, ctx.AttachedHitraceSource = m.Preview(), m, path
	ctx.Objective = "按 RQ/BIO、设备和读写分别列出峰值和平均在途请求数、有请求在途的时长、请求数乘时间的面积，以及期间发起了多少次请求。这些结果能说明什么？"
	rm := &ctx.AnalysisIR.RequestModel
	rm.RuntimeQuestionProfile.FactFamilies = []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactIOLatency, types.RuntimeQuestionFactCountOrDuration}
	rm.RequestedAnswerDimensions.Dimensions = nil
	for i, label := range []string{"峰值", "平均", "时长", "面积", "发起", "说明"} {
		role := types.RequestedAnswerDimensionObservedValue
		if i == 4 {
			role = types.RequestedAnswerDimensionCount
		} else if i == 5 {
			role = types.RequestedAnswerDimensionOther
		}
		rm.RequestedAnswerDimensions.Dimensions = append(rm.RequestedAnswerDimensions.Dimensions, types.RequestedAnswerDimension{Index: i + 1, Label: label, Role: role, Required: true})
	}
	ctx.Mutable = types.NewMutableState(ctx.Objective)
	ctx.Mutable.SetRequestModel(*rm)
	reg := tool.NewRegistry()
	tool.RegisterDefaults(reg)
	reg.Register(&tool.EmitInvestigationComplete{})
	sk := traceTeachingSkill(t, "explore-skill")
	sk.ToolSuggestions = append(sk.ToolSuggestions, "trace_query", "emit_investigation_complete")
	c := &groupedQueryCapture403{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("stop at current schema")}}
	_, err = NewExplorerAgent(&Dependencies{LLM: c, Tools: reg, MaxIterations: 3}).Execute(ctx, sk)
	if !errors.Is(err, c.stop) || c.calls != 2 {
		t.Fatalf("expected request after actual query: calls=%d err=%v", c.calls, err)
	}
	completion := func(schemas []llm.ToolSchema) llm.ToolSchema {
		for _, s := range schemas {
			if s.Name == "emit_investigation_complete" {
				return s
			}
		}
		t.Fatal("missing public completion tool")
		return llm.ToolSchema{}
	}
	first, current := completion(c.first), completion(c.tools)
	for _, msg := range c.messages {
		if strings.Contains(msg.Content, "through `emit_investigation_complete.reason` plus structured") {
			t.Error("pre-query origin teaching still demands the legacy lane")
		}
	}
	for _, want := range []string{"detail_rows", "simultaneous", "published subtotal, if any", "RQ and BIO", types.IORequestStateBoundary} {
		if strings.Contains(first.Description, want) || strings.Count(current.Description, want) != 1 {
			t.Errorf("missing, repeated or premature group limit: %s", want)
		}
	}
	if !explorerSchemaTopLevelPropertyForTest(t, current, "runtime_measurement_member_sets") {
		t.Error("current native roster is unavailable")
	}
	raw := current.Parameters
	for _, key := range []string{"properties", "native_fact_handoff", "properties", "interpretation_units", "items", "properties", "native_refs", "items"} {
		var level map[string]json.RawMessage
		if json.Unmarshal(raw, &level) != nil || level[key] == nil {
			t.Fatalf("missing %s", key)
		}
		raw = level[key]
	}
	var refs struct {
		Branches []struct {
			Description string
			Properties  map[string]struct{ Enum []string }
		} `json:"oneOf"`
	}
	if json.Unmarshal(raw, &refs) != nil || len(raw) > nativePresentationNavigationByteLimit || len(refs.Branches) != 29 {
		t.Fatalf("rows=%d bytes=%d; row choices must survive", len(refs.Branches), len(raw))
	}
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	n := 0
	for _, branch := range refs.Branches {
		var d struct {
			Grouping *types.RuntimeMeasurementGrouping
		}
		p := branch.Properties
		r := types.AnswerRuntimeMeasurementReceipt{ObservationID: p["observation_id"].Enum[0], View: types.RuntimeMeasurementView(p["view"].Enum[0])}
		if !types.BindRuntimeMeasurementReceipt(&r, contract) || json.Unmarshal([]byte(branch.Description), &d) != nil {
			t.Fatal("unbound measurement")
		}
		if want := r.BoundTable.Grouping; !reflect.DeepEqual(want, d.Grouping) {
			t.Errorf("lost detail/subtotal identities for %s: got %+v want %+v", r.View, d.Grouping, want)
		}
		if d.Grouping != nil {
			n++
			edited := r.BoundTable.Clone()
			edited.Rows[0][0] = "other"
			if edited.GroupInterpretationTeaching() != "" || r.BoundTable.GroupInterpretationTeaching() != types.IOGroupInterpretationTeaching {
				t.Error("an edited display acquired producer teaching or changed its source")
			}
		}
	}
	t.Logf("groups=%d branches=%d bytes=%d", n, len(refs.Branches), len(raw))
	if n != 2 || ctx.Mutable.IsInvestigationComplete() {
		t.Error("expected two group scopes and no automatic completion")
	}
}

func TestHMC403ExplorerGroupingNeverDisplacesAddress(t *testing.T) {
	table := &types.RuntimeMeasurementTable{ObservationID: "group", View: types.RuntimeMeasurementMembers, Rows: [][]string{{"read"}}}
	row := explorerNativeRowChoice{table: table, scope: investigationNativeReferenceContext{Label: "group", Columns: []string{"op"}}}
	encode := func(limit int) string {
		return string(explorerNativeRowItems(map[string]json.RawMessage{}, []explorerNativeRowChoice{row}, limit))
	}
	bare := encode(nativePresentationNavigationByteLimit)
	row.scope.Grouping = &types.RuntimeMeasurementGrouping{DetailRows: 1, DetailBy: map[string]int{"op": 0}}
	table.Grouping = row.scope.Grouping
	if table.GroupInterpretationTeaching() != "" {
		t.Fatal("unbound grouping inferred IO semantics")
	}
	if bare == "" || encode(len(bare)) != bare || encode(nativePresentationNavigationByteLimit) == bare {
		t.Fatal("grouping must spend only spare bytes without changing the underlying row address")
	}
}
