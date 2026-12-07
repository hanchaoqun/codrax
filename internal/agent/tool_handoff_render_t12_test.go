package agent

import (
	"encoding/json"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// §391 T2 handoff elision. A ref of a repeated publication of a witnessed
// table is listed as the table's first witness, once across all carriers, and
// only a ref inside a carrier's bounded preview counts as listing its table;
// refs of other records are listed exactly as before.
func TestTypedHandoffListsAWitnessedTableOnceByItsFirstWitness(t *testing.T) {
	ref := func(id string) types.ToolObservationRef {
		return types.ToolObservationRef{ID: id, Producer: "trace_query", Source: "capture.ftrace", ClaimKey: "claim:" + id}
	}
	carriers := func() []types.ToolHandoffCarrier {
		return []types.ToolHandoffCarrier{
			{ToolName: "trace_query", ReasonCode: "trace_query_result_compacted", ObservationRefs: []types.ToolObservationRef{ref("trace_query:b#other"), ref("trace_query:b#table"), ref("trace_query:shared#x")}},
			{ToolName: "trace_query", ReasonCode: "tool_observation_handoff", ObservationRefs: []types.ToolObservationRef{ref("trace_query:a#table"), ref("trace_query:shared#x")}},
		}
	}
	twins := map[string]string{"trace_query:b#table": "trace_query:a#table"}
	count := func(out, id string) int { return strings.Count(out, "observation=`"+id+"`") }

	out := renderTypedToolHandoffCarriers("## H", carriers(), toolHandoffRenderOptions{WindowTableTwins: twins})
	if count(out, "trace_query:b#table") != 0 || count(out, "trace_query:a#table") != 1 {
		t.Fatalf("the witnessed table must be listed once, by its first witness:\n%s", out)
	}
	first, second, _ := strings.Cut(out, "reason=`tool_observation_handoff`")
	if count(first, "trace_query:a#table") != 1 || !strings.Contains(second, "1 observation(s) republish a table already listed above") || strings.Contains(out, "already published") {
		t.Fatalf("the first carrier lists the table by its first witness; the second takes no slot for it and says why:\n%s", out)
	}
	if count(out, "trace_query:shared#x") != 2 {
		t.Fatalf("a record that is no witnessed table keeps today's listing in every carrier:\n%s", out)
	}

	// The twin's ref falls outside the first carrier's one-ref preview: the
	// table is listed by the carrier that shows it.
	out = renderTypedToolHandoffCarriers("## H", carriers(), toolHandoffRenderOptions{WindowTableTwins: twins, MaxRefs: 1})
	if count(out, "trace_query:a#table") != 1 || count(out, "trace_query:b#table") != 0 {
		t.Fatalf("a ref past a carrier's bound must not count as listing its table:\n%s", out)
	}

	// A table already presented takes no ref slot under either witness, and is
	// said to be published.
	out = renderTypedToolHandoffCarriers("## H", carriers(), toolHandoffRenderOptions{WindowTableTwins: twins, PresentedObservationIDs: map[string]bool{"trace_query:a#table": true}})
	if count(out, "trace_query:a#table")+count(out, "trace_query:b#table") != 0 || strings.Count(out, "1 observation(s) already published") != 2 || strings.Contains(out, "republish") {
		t.Fatalf("a presented table must take no ref slot:\n%s", out)
	}
	// Without a repeated publication the handoff is today's.
	plain := carriers()
	if got, want := renderTypedToolHandoffCarriers("## H", plain, toolHandoffRenderOptions{}), renderTypedToolHandoffCarriers("## H", carriers(), toolHandoffRenderOptions{WindowTableTwins: map[string]string{}}); got != want || strings.Contains(got, "republish") {
		t.Fatalf("no twin, no change:\n%s", got)
	}
}

// The handoff's dedicated observation values are looked up for the id a ref
// is listed by: a twin's ref brings its first witness's values even when no
// carrier carries the first witness's own ref.
func TestTypedHandoffDetailsFollowTheFirstWitness(t *testing.T) {
	ctx, results := hmc302MeasurementContextFromParams(t, hmc302Trace(t), t12TruncatedThreeQueries)
	twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
	var twin, rep string
	for id, r := range twins {
		if strings.HasSuffix(id, "#target_window_wait_occurrences") {
			twin, rep = id, r
		}
	}
	if twin == "" {
		t.Fatal("fixture: the wait-occurrence account is not witnessed twice")
	}
	only := []types.ToolHandoffCarrier{{ToolName: "trace_query", ReasonCode: "trace_query_result_compacted", ObservationRefs: []types.ToolObservationRef{{ID: twin, Producer: "trace_query"}}}}
	details := answerDocToolHandoffObservationDetails(ctx, only, twins)
	if _, ok := details[rep]; !ok {
		t.Fatalf("no observation values for the first witness %s the twin's ref is listed by (results %d)", rep, len(results))
	}
}

// §391 N5 census, the user-facing fallback evidence panel: it is built from
// the finalizer throat, so it now lists one row per table identity. Every row
// the panel shows for unkeyed witnesses (today's per-call listing: the same
// results restored from JSON carry no identity) is still shown, at both panel
// sizes, on every public fixture with repeated publications: the same row, or
// — for a repeated publication — its first witness's row with the same text
// (a panel row is located by its call, never by its record).
func TestT12FallbackEvidencePanelKeepsEveryRow(t *testing.T) {
	fixtures := map[string]func(t *testing.T) (*types.AgentContext, []types.ToolResult){
		"three_views": hmc302MeasurementContext,
		"truncated_rank": func(t *testing.T) (*types.AgentContext, []types.ToolResult) {
			return hmc302MeasurementContextFromParams(t, hmc302Trace(t), t12TruncatedRankQueries)
		},
		"io_two_calls": func(t *testing.T) (*types.AgentContext, []types.ToolResult) {
			path := hmc275IOPath(t)
			return hmc275IOContext(t, []string{path, path}, []map[string]any{{"time_start": 1.0, "time_end": 1.01}, {}})
		},
	}
	for name, build := range fixtures {
		t.Run(name, func(t *testing.T) {
			ctx, results := build(t)
			if len(types.TraceWindowTableRecordTwinsForAgentContext(ctx)) == 0 {
				t.Fatal("fixture: no repeated publication")
			}
			lane := map[[2]int][]answerDocumentFallbackEvidenceRow{}
			for _, size := range [][2]int{{8, 260}, {16, 320}} {
				lane[size] = answerDocumentFallbackEvidenceRows(ctx, size[0], size[1])
			}
			restored := append([]types.ToolResult{{}}, results...)
			hmc275UnkeyLaterWitnesses(t, restored)
			restored = restored[1:]
			ctx.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: restored, HandoffCarriers: types.ToolHandoffCarriersFromTurnAInputs(restored, nil, nil)})
			unkeyed := ctxbuilder.BuildAgentContext(types.ToolBusContext(ctx, types.AgentFinalizer), types.AgentFinalizer, types.StageFinalize)
			if len(types.TraceWindowTableRecordTwinsForAgentContext(unkeyed)) != 0 {
				t.Fatal("restored witnesses still decide twins")
			}
			for size, rows := range lane {
				shown, shownText := map[string]bool{}, map[string]bool{}
				for _, row := range rows {
					shown[row.loc], shownText[row.text] = true, true
				}
				for _, row := range answerDocumentFallbackEvidenceRows(unkeyed, size[0], size[1]) {
					if !shown[row.loc] && !shownText[row.text] {
						t.Errorf("panel %v: today's row at %s is no longer shown: %.160s", size, row.loc, row.text)
					}
				}
			}
		})
	}
}

// The §391 B2 instrument: a named measurement-table id the schema does not
// offer is reported unless the one twin decision maps it to an offered
// selector.
func TestAnswerRequestMeasurementTablesMapsOnlyTwinsToTheOffer(t *testing.T) {
	ctx, _ := hmc302MeasurementContext(t)
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	witnesses := t12Witnesses(t, contract, "#thread_timeline_observation", types.RuntimeMeasurementTimeline)
	if len(witnesses) < 2 {
		t.Fatalf("fixture: %d witnesses", len(witnesses))
	}
	rep, twin := witnesses[0].ObservationID, witnesses[1].ObservationID
	if id, _ := contract.OfferedSelector(twin, types.RuntimeMeasurementTimeline); id != rep {
		t.Fatalf("fixture: %s does not map to %s", twin, rep)
	}
	schema := func(ids ...string) []llm.ToolSchema {
		var enum []map[string]string
		for _, id := range ids {
			enum = append(enum, map[string]string{"observation_id": id, "view": "timeline"})
		}
		raw, _ := json.Marshal(map[string]any{"type": "object", "properties": map[string]any{"runtime_measurement": map[string]any{"enum": enum}}})
		return []llm.ToolSchema{{Name: "emit_answer_document", Parameters: raw}}
	}
	message := []llm.Message{{Role: "user", Content: "see " + twin + " and " + rep}}
	got := answerRequestMeasurementTables(ctx, message, schema(rep))
	if len(got.Named) != 2 || len(got.ShownNotOffered) != 0 {
		t.Fatalf("a twin named beside its offered selector is mapped: %+v", got)
	}
	got = answerRequestMeasurementTables(ctx, message, schema())
	if len(got.ShownNotOffered) != 2 {
		t.Fatalf("with nothing offered both named tables are reported: %+v", got)
	}
	got = answerRequestMeasurementTables(ctx, []llm.Message{{Role: "user", Content: "see " + rep}}, schema(twin))
	if len(got.ShownNotOffered) != 1 || got.ShownNotOffered[0] != rep {
		t.Fatalf("a representative is never mapped to its twin: %+v", got)
	}
}
