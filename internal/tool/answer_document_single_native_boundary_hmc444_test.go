package tool

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A thread may be a lookup input without being an authorized request target.
// The technical wakeups still exist, independently of that missing mapping.
func singleNativeBoundaryHMC444(t *testing.T) (*types.BusContext, *types.AnswerDocumentV2, string) {
	t.Helper()
	ctx, payload, path := requestedThreadAnalysisInputHMC242(t, "", func(p map[string]any) {
		p["runtime_target_profile"] = map[string]any{"declaration": "no_named_target", "confidence": .95}
		delete(p, "runtime_targets")
		p["runtime_thread_lookups"] = []types.RuntimeThreadLookup{{PID: 42, SourceQuote: hmc242ParticipantQuote}}
		p["diagram_hint"].(map[string]any)["participants"] = []any{
			map[string]any{"identity": "42", "source_quote": hmc242ParticipantQuote, "role": "incident_required"},
		}
	})
	raw, _ := json.Marshal(payload)
	if out, err := (&EmitAnalysis{}).Execute(ctx, raw); err != nil || !out.Success {
		t.Fatalf("analysis: %v %s", err, out.Summary)
	}
	rm := ctx.Mutable.RequestModel()
	ctx.AnalysisIR = &types.AnalysisIR{RequestModel: *rm, AnswerContract: types.AnswerContract{Diagram: &types.DiagramContract{
		Required: true, RequiredKind: types.DiagramSequence, Participants: rm.DiagramHint.Participants,
	}}}
	result := businessRefTestQuery(t, ctx, map[string]any{"path": path, "view": "wakeup_chain", "pid": 42, "time_start": 1.0, "time_end": 1.02})
	ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{result}})
	rows := runtimeDiagramRelationsForContext(ctx)
	if len(rows) != 3 || !reflect.DeepEqual(RuntimeDiagramUnmappedRequestedParticipants(rows, rm), []string{"42"}) {
		t.Fatalf("fixture must have three wakes without a request binding: %+v", rows)
	}
	doc := lifelineDocHMC376(rows, lifelinePresentedWakesHMC376(rows), lifelinePerThreadNodeHMC376)
	doc.Blocks[1].ParticipantBoundaries = []types.DiagramParticipantBoundary{{Participant: "42", Status: types.DiagramParticipantBoundaryUnproven}}
	return ctx, doc, rows[0].ToLabel
}

func TestHMC444SingleNativeBoundaryPublic(t *testing.T) {
	for _, mode := range []string{"full", "ensure_visible"} {
		t.Run(mode, func(t *testing.T) {
			ctx, doc, label := singleNativeBoundaryHMC444(t)
			display := "42<br/>" + label
			block := &doc.Blocks[1]
			var result types.ToolResult
			if mode == "full" {
				block.Diagram.Body = strings.Replace(block.Diagram.Body, "T42 as "+label, "T42 as "+display, 1)
				result = lifelineEmitHMC376(t, ctx, doc)
			} else {
				first := lifelineEmitHMC376(t, ctx, doc)
				if first.Success || !strings.Contains(first.Summary, string(DiagramParticipantCoverageNodeMissing)) {
					t.Fatalf("want the one missing declaration: %s", first.Summary)
				}
				lease := installRoleVisibilityPublicRetryHMC302(t, ctx, first)
				if len(lease.ParticipantVisibilityFailures) != 1 {
					t.Fatalf("wrong visibility lease: %+v", lease)
				}
				raw := primaryIdentityPatchHMC311(t, []map[string]string{{
					"action": "ensure_visible", "participant_ref": lease.ParticipantVisibilityFailures[0].ParticipantRef,
					"node_id": "T42", "visible_label": display,
				}})
				var err error
				if result, err = (&EmitAnswerDocumentPatch{}).Execute(ctx, raw); err != nil {
					t.Fatal(err)
				}
			}
			if !result.Success {
				t.Fatalf("verified technical edge with unresolved role rejected: %s", result.Summary)
			}
			got := ctx.Mutable.AnswerDocumentV2()
			b := got.Blocks[1]
			roles, n := b.NativeDiagramCoverage()
			if n != 3 || !reflect.DeepEqual(roles, []string{"42"}) ||
				!strings.Contains(b.Diagram.Body, display) || !reflect.DeepEqual(b.EdgeAnchors, block.EdgeAnchors) ||
				!reflect.DeepEqual(b.ParticipantBoundaries, block.ParticipantBoundaries) {
				t.Fatalf("unproven display and verified anchors must survive independently: %+v %v %d", b, roles, n)
			}
			if !strings.Contains(render.RenderAnswerDocument(got, "zh-CN"), "业务身份对应尚未核实") {
				t.Fatal("unverified role disclosure not rendered")
			}
		})
	}
}

// Exercise the shared coverage gate directly as well as the public emit:
// a later independent relation gate must not be the reason a false sharing
// attempt fails this check.
func TestHMC444SingleNativeBoundaryRequiresEveryIncident(t *testing.T) {
	for _, mode := range []string{"missing_boundary", "missing_label", "wrong_thread", "wrong_number", "reversed", "wrong_kind", "mixed_instances", "unanchored", "reused", "sibling"} {
		t.Run(mode, func(t *testing.T) {
			ctx, doc, label := singleNativeBoundaryHMC444(t)
			block := &doc.Blocks[1]
			display := "42<br/>" + label
			block.Diagram.Body = strings.Replace(block.Diagram.Body, "T42 as "+label, "T42 as "+display, 1)
			want := DiagramParticipantCoverageBoundaryConnected
			a := &block.EdgeAnchors[0]
			switch mode {
			case "missing_boundary":
				block.ParticipantBoundaries = nil
				want = DiagramParticipantCoverageMissingBoundary
			case "missing_label":
				block.Diagram.Body = strings.Replace(block.Diagram.Body, display, "42", 1)
			case "wrong_thread":
				block.Diagram.Body = strings.Replace(block.Diagram.Body, display, "42<br/>loader-11", 1)
			case "wrong_number":
				block.Diagram.Body = strings.Replace(block.Diagram.Body, display, label, 1)
				block.Diagram.Body = strings.Replace(block.Diagram.Body, "T11 as ", "T11 as 42<br/>", 1)
			case "reversed":
				a.FromIdentity, a.ToIdentity = a.ToIdentity, a.FromIdentity
			case "wrong_kind":
				a.RelationKind = types.DiagramRelCall
			case "mixed_instances":
				a.ToIdentity = block.EdgeAnchors[2].ToIdentity
			case "unanchored":
				block.Diagram.Body += "\n    T11->>T42: 唤醒1"
			case "reused":
				block.EdgeAnchors[2].FromIdentity, block.EdgeAnchors[2].ToIdentity = a.FromIdentity, a.ToIdentity
			case "sibling":
				other := cloneAtomicDiagramPatchBlock(*block)
				other.ID, other.ParticipantBoundaries, other.EdgeAnchors = "other", nil, nil
				doc.Blocks = append(doc.Blocks, other)
			}
			issues := DiagramParticipantCoverageMismatchesWithRuntimeContext(ctx, doc, types.BuildAnswerSemanticViewForBusContext(ctx), nil)
			if len(issues) != 1 || issues[0].Issue != want {
				t.Fatalf("want %s; got %+v", want, issues)
			}
		})
	}
}
