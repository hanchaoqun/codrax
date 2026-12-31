package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Replay only the rejected tool arguments and the later member roster.
// The retry supplies new findings, never copies a legacy interpretation.
func TestHMC466PublicFindingRepair(t *testing.T) {
	const env = "CODRAX_HMC466_PCAP_LOG"
	raw := sealedInvestigationArgs(t, env, "cafc402805d8048c5eca5b8c252047f52f11b29df4ca9c50429aac939c5b77ef")
	later := sealedInvestigationArgs(t, env, "60d0619c0e60d00153a9f8a5e7639ee13e7e8e39ff78233a537d387469919816")
	ctx, _ := packetRowPartitionContext(t,
		`{"source":"attached_trace","view":"packet_inventory"}`,
		`{"source":"attached_trace","view":"packet_tcp_handshakes"}`,
		`{"source":"attached_trace","view":"packet_tcp_first_byte"}`,
		`{"source":"attached_trace","view":"packet_flows","limit":64}`,
		`{"source":"attached_trace","view":"packet_inventory","limit":64}`,
		`{"source":"attached_trace","view":"packet_tcp_throughput","limit":64}`,
		`{"source":"attached_trace","view":"packet_tcp_overlaps","limit":64}`,
	)
	rm := &ctx.AnalysisIR.RequestModel
	rm.Predicates.HasPerMemberTable = true
	rm.RuntimeQuestionProfile.FactFamilies = []types.RuntimeQuestionFactFamily{
		types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactOccurrenceTime, types.RuntimeQuestionFactOtherObservedValue,
	}
	var schema struct {
		Description string
		Items       struct {
			Required   []string
			Properties map[string]json.RawMessage
		}
	}
	wire := captureExplorerCompletionField(t, ctx.ShallowClone(), "properties", "native_fact_handoff", "properties", "interpretation_units")
	if json.Unmarshal(wire, &schema) != nil || !slices.Equal(schema.Items.Required, []string{"text"}) ||
		schema.Items.Properties["text"] == nil || schema.Items.Properties["native_refs"] == nil {
		t.Fatal("lost a field or requirement in explorer schema")
	}
	if !strings.Contains(schema.Description, "nonblank text") {
		t.Error("missing text guidance before the row catalog")
	}
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	bus.PipelineStage = types.StageExplore
	submit := func(args json.RawMessage) types.ToolResult {
		t.Helper()
		result, err := (&tool.EmitInvestigationComplete{}).Execute(bus, args)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	before := hmc218CausalProjection(t, ctx)
	bad := submit(raw)
	if bad.Success || bad.Repair == nil || bad.Repair.Code != "native_fact_handoff" ||
		!strings.Contains(bad.Summary, "invalid_unit_shape") || ctx.Mutable.AcceptedInvestigationNativeFactHandoff() != nil {
		t.Fatal("rejected submission did not reach original unit validator")
	}
	findings := []string{
		"分布口径以记录为准。", "握手不是应用请求。", "分组须能核实建连。", "首见与流起点分开读。",
		"只看本连接的截止。", "未见不等于超时。", "反向数据不能证明响应。", "分段时差不能代替应用耗时。",
	}
	var want []string
	edits := map[string]string{}
	for i, finding := range findings {
		path := fmt.Sprintf("/native_fact_handoff/interpretation_units/%d/text", i)
		want = append(want, path)
		edits[path] = finding
	}
	_, fields := ctx.Mutable.InvestigationCompletionDraft()
	t.Logf("editable fields=%d summary=%d hint=%d", len(fields), len(bad.Summary), len(bad.Repair.Hint))
	if !slices.Equal(fields, want) || len(bad.Summary) > 1500 || strings.Contains(bad.Summary, "trace_query:") {
		t.Fatalf("expected only the missing text fields, got %v", fields)
	}
	patch := newExplorerMeasurementPatch(bus, llm.ToolCall{Name: explorerCompletionToolName, Params: raw}, bad)
	if patch == nil || !patch.keepHistory || !patch.retainedFields {
		t.Fatal("expected retained, evidence-aware correction")
	}
	answers, _ := json.Marshal(edits)
	pending := submit(patch.expand(answers))
	if !strings.Contains(pending.Summary, "DOWNGRADED") || !strings.Contains(pending.Summary, "/aggregate_facts/-") || ctx.Mutable.AcceptedInvestigationNativeFactHandoff() != nil {
		t.Fatal("text repair bypassed member obligation")
	}
	_, fields = ctx.Mutable.InvestigationCompletionDraft()
	if !slices.Equal(fields, []string{"/aggregate_facts/-"}) {
		t.Fatal("member retry must not authorize edits to existing facts")
	}
	for _, input := range []string{
		`{"repair_patch":{"/aggregate_facts":[{}]}}`,
		`{"repair_patch":{"/aggregate_facts/2":{"kind":"member_set"}}}`,
		`{"repair_patch":{"/aggregate_facts/-":{"kind":"scalar_value"}}}`,
		`{"repair_patch":{"/aggregate_facts/-":null}}`,
	} {
		if submit([]byte(input)).Success {
			t.Fatal("invalid append or sibling rewrite accepted")
		}
	}
	var valid struct {
		Facts []json.RawMessage `json:"aggregate_facts"`
	}
	if json.Unmarshal(later, &valid) != nil || len(valid.Facts) != 13 {
		t.Fatal("missing later member set")
	}
	var init struct {
		Handoff struct {
			Units []types.InvestigationInterpretationUnit `json:"interpretation_units"`
		} `json:"native_fact_handoff"`
	}
	if json.Unmarshal(raw, &init) != nil || len(init.Handoff.Units) != len(findings) {
		t.Fatal("wrong source units")
	}
	for i := range findings {
		init.Handoff.Units[i].Text = findings[i]
	}
	update, _ := json.Marshal(map[string]any{"repair_patch": map[string]any{"/aggregate_facts/-": valid.Facts[0]}})
	done := submit(update)
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	if !done.Success || h == nil || !reflect.DeepEqual(h.InterpretationUnits, init.Handoff.Units) || h.Interpretation != "" {
		t.Fatal("member retry lost a protected field or failed to bind")
	}
	ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
	p := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, p)
	got := answerDocSeparatedNativeFactHandoff(ctx, p)
	t.Logf("complete=%d/%d expanded=%d body=%d total=%d", got.completeViews, got.selectedViews, got.interpretationBytes, got.publishedInterpretationBytes, len(got.text))
	if !got.nativeViewsComplete() || got.selectedViews != 6 || got.publishedInterpretationBytes == 0 || got.publishedInterpretationBytes > 1800 ||
		!bytes.Equal(before, hmc218CausalProjection(t, ctx)) {
		t.Fatal("publication, budget or causal projection changed")
	}
	messages, _ := hmc377CaptureFirstRequest(t, ctx.ShallowClone())
	var prompt strings.Builder
	for _, m := range messages {
		prompt.WriteString(m.Content)
	}
	if !strings.Contains(prompt.String(), got.text) {
		t.Fatal("handoff missing in actual request")
	}
	for i, u := range h.InterpretationUnits {
		for _, part := range append([]string{u.Text}, u.Boundaries...) {
			quoted, _ := json.Marshal(part)
			if strings.Contains(got.text, string(quoted)) != (i >= 3 && i <= 5) {
				t.Errorf("wrong whole-unit delivery at %d", i)
			}
		}
	}
	for _, token := range []string{"3 of 8 declared units shown whole", "omitted indices [0 1 2 6 7]", "3.0=1/23 4.0=1/23 5.0=1/23"} {
		if !strings.Contains(got.text, token) {
			t.Errorf("missing disclosure %s", token)
		}
	}
}

func TestHMC466FindingLeafOwnership(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	bus := types.ToolBusContext(ctx, types.AgentExplorer)
	bus.PipelineStage = types.StageExplore
	ms, members := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	first := types.InvestigationInterpretationUnit{Text: "Known scope.", SupportRefs: []string{"checked-locator"}}
	previous := hmc364CompleteUnit(t, ctx, ms, first)
	emit := &tool.EmitInvestigationComplete{}
	const key = "/native_fact_handoff/interpretation_units/1/text"
	submit := func(raw json.RawMessage) types.ToolResult {
		t.Helper()
		got, err := emit.Execute(bus, raw)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	missing := types.InvestigationInterpretationUnit{Text: "  ", Boundaries: []string{"Original limit."}, NativeRefs: members}
	for _, scenario := range []string{"bad_row", "bad_limit", "null_object", "valid"} {
		second := missing
		second.NativeRefs = slices.Clone(members)
		switch scenario {
		case "bad_row":
			second.NativeRefs[0].RowIndices = []int{999}
		case "bad_limit":
			second.Boundaries = []string{" "}
		}
		units := []any{first, second}
		if scenario == "null_object" {
			units[1] = nil
		}
		data, _ := json.Marshal(map[string]any{"reason": "Complete.", "confidence": "high", "result_kind": "resolved",
			"native_fact_handoff": map[string]any{"runtime_measurements": ms, "interpretation_units": units, "interpretation": "legacy", "interpretation_role": "independent_analysis"}})
		result := submit(data)
		if result.Success || result.Repair == nil || !reflect.DeepEqual(ctx.Mutable.AcceptedInvestigationNativeFactHandoff(), previous) {
			t.Fatalf("%s changed accepted state", scenario)
		}
		call := llm.ToolCall{Name: explorerCompletionToolName, Params: data}
		patch := newExplorerMeasurementPatch(bus, call, result)
		if scenario != "valid" {
			if patch != nil {
				t.Errorf("%s: a text-only patch cannot repair this draft", scenario)
			}
			continue
		}
		if patch == nil || !patch.keepHistory || !patch.retainedFields || strings.Contains(result.Summary, "Original limit.") {
			t.Fatal("missing protected patch or leaked prose")
		}
		var spec struct {
			Required   []string
			Properties map[string]struct {
				Type      string
				MinLength int
			}
			AdditionalProperties *bool
		}
		if json.Unmarshal(patch.schema.Parameters, &spec) != nil || !slices.Equal(spec.Required, []string{key}) ||
			len(spec.Properties) != 1 || spec.Properties[key].Type != "string" || spec.Properties[key].MinLength != 1 ||
			spec.AdditionalProperties == nil || *spec.AdditionalProperties {
			t.Fatal("patch schema widened scope")
		}
		call.Params = append(bytes.Clone(data), ' ')
		if newExplorerMeasurementPatch(bus, call, result) != nil {
			t.Fatal("different draft accepted")
		}
		for _, p := range []string{"0/text", "1", "1/boundaries", "1/native_refs/0/row_indices/0"} {
			request, _ := json.Marshal(map[string]string{"/native_fact_handoff/interpretation_units/" + p: "rewritten"})
			if submit(patch.expand(request)).Success {
				t.Errorf("accepted edit to %s", p)
			}
		}
		for _, text := range []any{nil, " ", "New finding."} {
			request, _ := json.Marshal(map[string]any{key: text})
			got := submit(patch.expand(request))
			if got.Success != (text == "New finding.") {
				t.Fatal("patched field was not rechecked")
			}
		}
		missing.Text = "New finding."
		h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
		if h == nil || !reflect.DeepEqual(h.InterpretationUnits, []types.InvestigationInterpretationUnit{first, missing}) || h.Interpretation != "legacy" || h.NarrativeInterpretation() != "" {
			t.Fatal("patch lost siblings or promoted legacy")
		}
	}
}
