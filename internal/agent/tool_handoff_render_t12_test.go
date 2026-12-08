package agent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	ctxbuilder "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/types"
)

// §391 T2 handoff elision, as the integration fix-up re-pinned it (review
// FACES-1 / CR-1 / CR-6): a witnessed table is listed once in the whole
// handoff, under the observation that published it first. That observation's
// own ref is listed in its own carrier and is never counted as a repeat; a
// later witness's ref is left out of its carrier when the handoff carries the
// first observation's ref (wherever that carrier ranks), and counted on a
// line that names no place in the handoff. Refs of other records are listed
// exactly as before.
func TestTypedHandoffListsAWitnessedTableOnceByItsFirstWitness(t *testing.T) {
	carriers := func() []types.ToolHandoffCarrier {
		return []types.ToolHandoffCarrier{
			{ToolName: "trace_query", ReasonCode: "trace_query_result_compacted", ObservationRefs: []types.ToolObservationRef{t12HandoffRef("trace_query:b#other"), t12HandoffRef("trace_query:b#table"), t12HandoffRef("trace_query:shared#x")}},
			{ToolName: "trace_query", ReasonCode: "tool_observation_handoff", ObservationRefs: []types.ToolObservationRef{t12HandoffRef("trace_query:a#table"), t12HandoffRef("trace_query:shared#x")}},
		}
	}
	twins := map[string]string{"trace_query:b#table": "trace_query:a#table"}

	out := renderTypedToolHandoffCarriers("## H", carriers(), toolHandoffRenderOptions{WindowTableTwins: twins})
	if t12HandoffNamed(out, "trace_query:b#table") != 0 || t12HandoffNamed(out, "trace_query:a#table") != 1 {
		t.Fatalf("the witnessed table must be listed once, by its first witness:\n%s", out)
	}
	first, second, _ := strings.Cut(out, "reason=`tool_observation_handoff`")
	if t12HandoffNamed(first, "trace_query:a#table") != 0 || !strings.Contains(first, t12HandoffRepeatLine(1)) {
		t.Fatalf("the later witness's carrier must not list the first witness's ref, and must count its repeat:\n%s", out)
	}
	if t12HandoffNamed(second, "trace_query:a#table") != 1 || strings.Contains(second, "repeat") || strings.Contains(out, "already published") || strings.Contains(out, "above") {
		t.Fatalf("the first witness's carrier lists it as before and calls nothing a repeat:\n%s", out)
	}
	if t12HandoffNamed(out, "trace_query:shared#x") != 2 {
		t.Fatalf("a record that is no witnessed table keeps today's listing in every carrier:\n%s", out)
	}

	// Each carrier's bounded preview (one ref) does not move the listing: the
	// first witness keeps its own carrier, the later witness stays a repeat.
	out = renderTypedToolHandoffCarriers("## H", carriers(), toolHandoffRenderOptions{WindowTableTwins: twins, MaxRefs: 1})
	first, second, _ = strings.Cut(out, "reason=`tool_observation_handoff`")
	if t12HandoffNamed(out, "trace_query:b#table") != 0 || t12HandoffNamed(second, "trace_query:a#table") != 1 || t12HandoffNamed(first, "trace_query:a#table") != 0 || !strings.Contains(first, t12HandoffRepeatLine(1)) {
		t.Fatalf("a carrier's bound must not move a table's listing:\n%s", out)
	}

	// A table already presented takes no ref slot under either witness: the
	// first witness's own ref is said to be published, the later witness's
	// ref to repeat content published under another observation id (§391
	// R-391-4; its own id is published nowhere).
	out = renderTypedToolHandoffCarriers("## H", carriers(), toolHandoffRenderOptions{WindowTableTwins: twins, PresentedObservationIDs: map[string]bool{"trace_query:a#table": true}})
	first, second, _ = strings.Cut(out, "reason=`tool_observation_handoff`")
	if t12HandoffNamed(out, "trace_query:a#table")+t12HandoffNamed(out, "trace_query:b#table") != 0 ||
		!strings.Contains(second, "  - 1 observation(s) already published in the fact/coverage sections;") || strings.Contains(first, "observation(s) already published") ||
		!strings.Contains(first, "  - 1 observation(s) repeat the content of another observation published in the fact/coverage sections;") || strings.Contains(second, "repeat") ||
		strings.Contains(out, "repeat a window measurement") {
		t.Fatalf("a presented table must take no ref slot, counted by the id it is published under:\n%s", out)
	}
	// Without a repeated publication the handoff is today's.
	plain := carriers()
	if got, want := renderTypedToolHandoffCarriers("## H", plain, toolHandoffRenderOptions{}), renderTypedToolHandoffCarriers("## H", carriers(), toolHandoffRenderOptions{WindowTableTwins: map[string]string{}}); got != want || strings.Contains(got, "repeat") {
		t.Fatalf("no twin, no change:\n%s", got)
	}
}

func t12HandoffRef(id string) types.ToolObservationRef {
	return types.ToolObservationRef{ID: id, Producer: "trace_query", Source: "capture.ftrace", ClaimKey: "claim:" + id}
}

func t12HandoffNamed(out, id string) int { return strings.Count(out, "observation=`"+id+"`") }

func t12HandoffRepeatLine(n int) string {
	return fmt.Sprintf("  - %d observation(s) repeat a window measurement that another observation in this handoff published first; duplicate listings omitted.\n", n)
}

// The listing follows the decision, not the carriers' rank order (review
// CR-1, the s376B shape): a capacity-truncated later call's refinement
// carrier ranks first and holds a twin whose first witness's own ref stands in
// the plain carrier ranked after it. The first witness is listed only in its
// own carrier, never under the other call's refinement flags, and no line
// calls it a repeat; the later witness is counted as one in its own carrier.
func TestTypedHandoffListingFollowsTheDecisionNotTheCarrierRank(t *testing.T) {
	plain := types.ToolHandoffCarrier{ToolName: "trace_query", ReasonCode: "tool_observation_handoff",
		ObservationRefs: []types.ToolObservationRef{t12HandoffRef("trace_query:a#thread"), t12HandoffRef("trace_query:a#cpu"), t12HandoffRef("trace_query:a#other")}}
	refined := types.ToolHandoffCarrier{ToolName: "trace_query", ReasonCode: "trace_query_result_compacted", Refinement: &types.ToolRefinementHint{ReasonCode: "trace_query_result_compacted", ResultTruncated: true},
		ObservationRefs: []types.ToolObservationRef{t12HandoffRef("trace_query:b#thread"), t12HandoffRef("trace_query:b#cpu"), t12HandoffRef("trace_query:b#rank")}}
	twins := map[string]string{"trace_query:b#cpu": "trace_query:a#cpu"}
	if types.ToolHandoffCarrierProjectionRank(refined) >= types.ToolHandoffCarrierProjectionRank(plain) {
		t.Fatal("fixture: the refinement carrier must rank first")
	}
	for name, maxRefs := range map[string]int{"wide": 0, "one_ref": 1} {
		t.Run(name, func(t *testing.T) {
			// The plain carrier is given first; the renderer ranks it second.
			out := renderTypedToolHandoffCarriers("## H", []types.ToolHandoffCarrier{plain, refined}, toolHandoffRenderOptions{WindowTableTwins: twins, MaxRefs: maxRefs})
			refinedPart, plainPart, found := strings.Cut(out, "reason=`tool_observation_handoff`")
			if !found || !strings.Contains(refinedPart, "refine_flags=`result_truncated`") {
				t.Fatalf("fixture: the refinement carrier does not render first:\n%s", out)
			}
			if t12HandoffNamed(refinedPart, "trace_query:a#cpu") != 0 {
				t.Fatalf("the first witness is listed under the later call's refinement flags:\n%s", out)
			}
			if !strings.Contains(refinedPart, t12HandoffRepeatLine(1)) {
				t.Fatalf("the later witness is not counted as a repeat in its own carrier:\n%s", out)
			}
			if strings.Contains(plainPart, "repeat") || strings.Contains(out, "republish") || strings.Contains(out, "above") {
				t.Fatalf("the first witness's carrier calls an observation a repeat:\n%s", out)
			}
			if t12HandoffNamed(out, "trace_query:b#cpu") != 0 {
				t.Fatalf("the later witness is named:\n%s", out)
			}
			if maxRefs == 0 && t12HandoffNamed(plainPart, "trace_query:a#cpu") != 1 {
				t.Fatalf("the first witness is not listed in its own carrier:\n%s", out)
			}
		})
	}
}

// Same-carrier order (review FACES-1 (4)): the count line stands before the
// refs it accounts for, so its wording names no place; the first witness's
// own ref is listed in the same carrier below it, once.
func TestTypedHandoffRepeatLineInTheFirstWitnessCarrierNamesNoPlace(t *testing.T) {
	for name, refs := range map[string][]types.ToolObservationRef{
		"first_then_later": {t12HandoffRef("trace_query:a#table"), t12HandoffRef("trace_query:b#table")},
		"later_then_first": {t12HandoffRef("trace_query:b#table"), t12HandoffRef("trace_query:a#table")},
	} {
		t.Run(name, func(t *testing.T) {
			out := renderTypedToolHandoffCarriers("## H", []types.ToolHandoffCarrier{{ToolName: "trace_query", ReasonCode: "tool_observation_handoff", ObservationRefs: refs}},
				toolHandoffRenderOptions{WindowTableTwins: map[string]string{"trace_query:b#table": "trace_query:a#table"}})
			line := strings.Index(out, t12HandoffRepeatLine(1))
			listed := strings.Index(out, "observation=`trace_query:a#table`")
			if line < 0 || listed < line || t12HandoffNamed(out, "trace_query:a#table") != 1 || t12HandoffNamed(out, "trace_query:b#table") != 0 {
				t.Fatalf("one carrier: the repeat is counted before the refs and the first witness listed once below it:\n%s", out)
			}
		})
	}
}

// When no carrier holds the first witness's own ref, its first later witness
// met lists the table under the first witness's id, once in the whole handoff
// (review CR-6: also past a carrier's bounded preview, one id is never
// appended twice), and every further later witness is a repeat.
func TestTypedHandoffListsAnUncarriedFirstWitnessOnceThroughItsLaterWitnesses(t *testing.T) {
	twins := map[string]string{"trace_query:b#table": "trace_query:a#table", "trace_query:c#table": "trace_query:a#table", "trace_query:d#table": "trace_query:a#table"}
	carriers := []types.ToolHandoffCarrier{
		{ToolName: "trace_query", ReasonCode: "trace_query_result_compacted", ObservationRefs: []types.ToolObservationRef{t12HandoffRef("trace_query:b#other"), t12HandoffRef("trace_query:b#table"), t12HandoffRef("trace_query:c#table")}},
		{ToolName: "trace_query", ReasonCode: "tool_observation_handoff", ObservationRefs: []types.ToolObservationRef{t12HandoffRef("trace_query:d#table")}},
	}
	out := renderTypedToolHandoffCarriers("## H", carriers, toolHandoffRenderOptions{WindowTableTwins: twins})
	first, second, _ := strings.Cut(out, "reason=`tool_observation_handoff`")
	if t12HandoffNamed(out, "trace_query:a#table") != 1 || t12HandoffNamed(first, "trace_query:a#table") != 1 || !strings.Contains(first, t12HandoffRepeatLine(1)) || !strings.Contains(second, t12HandoffRepeatLine(1)) {
		t.Fatalf("an uncarried first witness is listed once through its first later witness; the others are repeats:\n%s", out)
	}
	for _, twin := range []string{"trace_query:b#table", "trace_query:c#table", "trace_query:d#table"} {
		if t12HandoffNamed(out, twin) != 0 {
			t.Fatalf("a later witness is named: %s\n%s", twin, out)
		}
	}
	// Past the bound: the first witness's id is appended once, so the
	// preview's omitted count counts it once.
	out = renderTypedToolHandoffCarriers("## H", carriers, toolHandoffRenderOptions{WindowTableTwins: twins, MaxRefs: 1})
	if !strings.Contains(out, "Additional observation identities omitted from this bounded carrier preview: 1 (not absent facts).") || strings.Contains(out, "omitted from this bounded carrier preview: 2") {
		t.Fatalf("one identity past the bound is counted once:\n%s", out)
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
	got := answerRequestMeasurementTables(t12LedgerInput(ctx), message, schema(rep))
	if len(got.Named) != 2 || len(got.ShownNotOffered) != 0 {
		t.Fatalf("a twin named beside its offered selector is mapped: %+v", got)
	}
	got = answerRequestMeasurementTables(t12LedgerInput(ctx), message, schema())
	if len(got.ShownNotOffered) != 2 {
		t.Fatalf("with nothing offered both named tables are reported: %+v", got)
	}
	got = answerRequestMeasurementTables(t12LedgerInput(ctx), []llm.Message{{Role: "user", Content: "see " + rep}}, schema(twin))
	if len(got.ShownNotOffered) != 1 || got.ShownNotOffered[0] != rep {
		t.Fatalf("a representative is never mapped to its twin: %+v", got)
	}
}
