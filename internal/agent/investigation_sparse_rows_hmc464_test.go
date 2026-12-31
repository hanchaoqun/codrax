package agent

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Use only the public, accepted tool arguments from the sealed run. Never
// check the operator's log or prose into the repository, or echo either.
func sealedInvestigationArgs(t *testing.T, env, digest string) json.RawMessage {
	t.Helper()
	path := os.Getenv(env)
	if path == "" {
		t.Skip("requires sealed public completion")
	}
	log, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	for line := range bytes.Lines(log) {
		if _, args, found := bytes.Cut(line, []byte(" tool=emit_investigation_complete params=")); found &&
			fmt.Sprintf("%x", sha256.Sum256(args)) == digest {
			raw = args
			break
		}
	}
	if !json.Valid(raw) {
		t.Fatal("missing original accepted tool arguments")
	}
	return bytes.Clone(raw)
}

func TestHMC464PublicSparseRowDelivery(t *testing.T) {
	raw := sealedInvestigationArgs(t, "CODRAX_HMC464_PCAP_LOG", "a96afe64f33d3e33b3b459cb876b1ab84d922f6f9b085518cc849cc056e2d9a8")
	ctx, _ := packetRowPartitionContext(t,
		`{"source":"attached_trace","view":"packet_inventory","limit":16}`,
		`{"source":"attached_trace","view":"packet_tcp_handshakes"}`,
		`{"source":"attached_trace","view":"packet_tcp_first_byte"}`,
		`{"source":"attached_trace","view":"packet_flows","limit":32}`,
	)
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile.FactFamilies = []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactOtherObservedValue}
	schema := string(captureExplorerNativeReferenceItems(t, ctx.ShallowClone()))
	result, err := (&tool.EmitInvestigationComplete{}).Execute(types.ToolBusContext(ctx, types.AgentExplorer), raw)
	if err != nil || !result.Success {
		t.Fatal("unchanged, selected completion did not bind", err)
	}
	ctx.AgentName, ctx.Stage = types.AgentFinalizer, types.StageFinalize
	h := ctx.Mutable.AcceptedInvestigationNativeFactHandoff()
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	bound, ok := types.BindInvestigationNativeFactHandoff(h, c)
	if !ok || len(bound) != 6 || len(h.InterpretationUnits) != 3 || len(investigationFactSources(ctx, bound)) != 0 {
		t.Fatal("missing raw view or unit, or granted fact authority")
	}
	before := string(hmc218CausalProjection(t, ctx))
	p := &answerDocNativePresentationReceipt{}
	renderAnswerDocRuntimeMeasurementChoices(ctx, p)
	projection := answerDocSeparatedNativeFactHandoff(ctx, p)
	t.Logf("complete=%d/%d, expanded=%d, body=%d", projection.completeViews, projection.selectedViews, projection.interpretationBytes, projection.publishedInterpretationBytes)
	if !projection.nativeViewsComplete() || projection.publishedInterpretationBytes > 1800 {
		t.Fatal("budget or publication violation")
	}
	messages, _ := hmc377CaptureFirstRequest(t, ctx.ShallowClone())
	var b strings.Builder
	for _, m := range messages {
		b.WriteString(m.Content)
	}
	for _, payload := range []string{projection.text, b.String()} {
		for i, unit := range h.InterpretationUnits {
			for _, field := range append([]string{unit.Text}, unit.Boundaries...) {
				if strings.Contains(payload, field) != (i < 2) {
					t.Errorf("incorrect whole-unit delivery at index %d", i)
					break
				}
			}
		}
		for _, token := range []string{`"members",[6]`, `"members",[13,16]`, `"summary",[0]`, "2 of 3 declared units shown whole (source indices [0 1])", "0.0=1/23 1.0=2/23 1.1=1/1; omitted indices [2]"} {
			if !strings.Contains(payload, token) {
				t.Errorf("missing original address or disclosure: %s", token)
			}
		}
	}
	for _, limit := range []string{"each opening at close (inclusive)", "cannot extend group lifetimes", "each operand", "cannot establish loss, fixed delay", "capture span do not prove"} {
		if !strings.Contains(schema, limit) || !strings.Contains(b.String(), limit) {
			t.Errorf("missing shared row limit: %s", limit)
		}
	}
	if string(hmc218CausalProjection(t, ctx)) != before {
		t.Fatal("changed causal projection")
	}
}

func TestHMC464SparseRowsNeedDistinctCompleteOperands(t *testing.T) {
	for _, which := range []string{"exact", "short", "overlap", "wrong_table", "partial_other", "unpublished", "no_receipt", "larger_roster", "filtered", "causal"} {
		t.Run(which, func(t *testing.T) {
			h := &types.InvestigationNativeFactHandoff{InterpretationRole: types.InvestigationIndependentAnalysis}
			contexts := map[int][]investigationNativeReferenceContext{}
			pub := investigationViewPublications{}
			facts := boundedInvestigationFactSources{}
			for _, name := range []string{"observed", "unavailable", "other"} {
				h.InterpretationUnits = append(h.InterpretationUnits, types.InvestigationInterpretationUnit{
					Text: name, Boundaries: []string{"limit " + name}, SupportRefs: []string{"unverified " + name},
				})
			}
			add := func(i int, id string, size int, indices ...int) {
				const view = types.RuntimeMeasurementTimeline
				ref := types.InvestigationNativeRowReference{ObservationID: id, View: view, RowIndices: indices}
				h.InterpretationUnits[i].NativeRefs = append(h.InterpretationUnits[i].NativeRefs, ref)
				contexts[i] = append(contexts[i], investigationNativeReferenceContext{
					retainedRowCount: size, Rows: make([][]string, len(indices)), requireCitedRows: true, publishedInRequest: true, UseLimit: "Observations only.",
				})
				pub[investigationOfferedView{id, view}] = true
			}
			add(0, "alpha", 7, 5)
			add(1, "alpha", 7, 6, 2)
			add(1, "beta", 2, 1, 0)
			preview := investigationInterpretationPreview{partial: true, text: "baseline", unitBytes: []int{700, 900, 800}, totalBytes: 2400}
			var content [][]any
			for _, unit := range h.InterpretationUnits[:2] {
				content = append(content, []any{unit.Text, unit.SupportRefs, unit.Boundaries})
			}
			body, _ := json.Marshal(content)
			budget := len(body)
			switch which {
			case "short":
				budget--
			case "overlap":
				h.InterpretationUnits[0].NativeRefs[0].RowIndices[0] = 2
			case "wrong_table":
				h.InterpretationUnits[0].NativeRefs[0].ObservationID = "other"
				pub[investigationOfferedView{"other", types.RuntimeMeasurementTimeline}] = true
			case "partial_other":
				contexts[1][1].retainedRowCount++
			case "unpublished":
				contexts[1][1].publishedInRequest = false
			case "no_receipt":
				delete(pub, investigationOfferedView{"beta", types.RuntimeMeasurementTimeline})
			case "larger_roster":
				for _, cs := range contexts {
					cs[0].retainedRowCount = types.MaxInvestigationNativeRowIndices + 1
				}
			case "filtered":
				preview.sanitized = true
			case "causal":
				facts = nil
			}
			head, got := extendInvestigationPreview(preview, h, contexts, facts, nil, pub, 552, budget)
			if which != "exact" {
				if head != "" || got.text != preview.text {
					t.Fatal("partial or unauthorised expansion")
				}
				return
			}
			allowance := 552 + len(investigationOmissionNotice("declared units", 3, nil, preview.totalBytes)) + budget
			if len(head)+len(got.text) > allowance || got.publishedBytes != budget || !strings.HasPrefix(got.text, string(body)) ||
				!got.partial || !slices.Equal(got.shown, []int{0, 1}) || !strings.Contains(head, `[1,"timeline",[1,0]]`) ||
				!strings.Contains(got.text, "0.0=1/7 1.0=2/7 1.1=2/2; omitted indices [2]") || !strings.Contains(got.text, "800 bytes omitted.") {
				t.Fatalf("lost scope, limits or address at the exact budget: %s %s", head, got.text)
			}
		})
	}
}
