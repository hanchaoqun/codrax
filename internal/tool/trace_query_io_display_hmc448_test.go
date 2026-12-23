package tool

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC448PublicQueryNotes(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	query := func() (*types.AnswerSemanticView, []types.AnswerBlock) {
		bus, result, _ := ioActivityPublicQuery(t, string(body), map[string]any{"time_start": 1, "time_end": 1.01})
		view := types.BuildAnswerSemanticViewForBusContext(bus)
		doc := &types.AnswerDocumentV2{DocumentModel: "v2"}
		add := func(id string, v types.RuntimeMeasurementView) {
			doc.Blocks = append(doc.Blocks, types.AnswerBlock{ID: fmt.Sprintf("io%d", len(doc.Blocks)), Kind: types.BlockTable, SurfaceRole: types.SurfacePrincipal,
				RuntimeMeasurement: &types.AnswerRuntimeMeasurementReceipt{ObservationID: id, View: v}})
		}
		for _, obs := range result.Observations {
			if obs.Predicate == "io_inflight" {
				add(obs.ID, types.RuntimeMeasurementSummary)
			}
		}
		if len(doc.Blocks) != 4 {
			t.Fatalf("got %d groups", len(doc.Blocks))
		}
		add(doc.Blocks[0].RuntimeMeasurement.ObservationID, types.RuntimeMeasurementMembers)
		if err := bindRuntimeMeasurementReceipts(doc, view); err != nil {
			t.Fatal(err)
		}
		return view, doc.Blocks
	}
	view, blocks := query()
	doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: blocks}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	const starts = "块层全族窗内发起事件 10，其中获配 7；相交配对 8"
	const pairs = "块层全族配对（部分可用，不限于单设备或窗内发起）：已配对 8，未配对发起 1、完成 0，配对歧义 1 组，抑制配对 2 次"
	for lang, ref := range map[string]string{"zh": "配对统计见上方同次查询的首份同类说明。", "en": "See the first pairing counts above for this query and request family."} {
		s := render.RenderAnswerDocumentSurfaces(doc, lang)
		for _, text := range []string{s.Primary, s.Principal, s.Answer} {
			if a, b := strings.Count(text, starts), strings.Count(text, pairs); a != 1 || b != 1 {
				t.Fatalf("%s: four summaries plus request rows repeat the same query counts %d/%d times", lang, a, b)
			}
			if strings.Count(text, ref) != 4 {
				t.Fatalf("%s: missing direct references to the first table", lang)
			}
			// Everything outside the shared slots, including the per-group
			// limits, source and actual rows, must match standalone rendering.
			for i, block := range blocks {
				part := render.RenderAnswerDocument(&types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{block}}, lang)
				if strings.Count(part, starts) != 1 || strings.Count(part, pairs) != 1 {
					t.Fatalf("standalone %d lost original notes", i)
				}
				if i != 0 {
					start, count, ok := block.RuntimeMeasurement.BoundTable.SharedQueryNoteRangeAfter(*blocks[0].RuntimeMeasurement.BoundTable)
					if !ok || count != 2 {
						t.Fatalf("no authenticated query range at %d", i)
					}
					segment := strings.Join(block.RuntimeMeasurement.BoundTable.Notes[start:start+count], "\n\n")
					part = strings.Replace(part, segment, ref, 1)
				}
				if !strings.Contains(text, strings.TrimSuffix(part, "\n")) {
					t.Fatalf("%s: non-shared content changed at table %d", lang, i)
				}
			}
		}
	}
	defaults := append([]types.AnswerBlock(nil), blocks...)
	for i := range defaults {
		defaults[i].SurfaceRole = ""
	}
	defaultDoc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: defaults}
	if got, want := render.RenderAnswerDocumentSurfaces(defaultDoc, "zh"), render.RenderAnswerDocumentSurfaces(doc, "zh"); got.Primary != want.Primary || got.Principal != want.Principal || got.Answer != want.Answer {
		t.Error("omitted display role should retain the same contiguous query summary")
	}
	for _, block := range defaults {
		if block.SurfaceRole != "" {
			t.Fatal("display reuse must not grant a principal role")
		}
	}
	_, other := query()
	first, next := blocks[0], blocks[1]
	supplement, unmarked, comparison := first, first, first
	supplement.SystemGeneratedKind = types.AnswerSystemGeneratedNativeFacts
	unmarked.SurfaceRole = ""
	comparison.RuntimeComparison = &types.AnswerRuntimeComparisonReceipt{}
	unbound := blocks[2]
	unbound.RuntimeMeasurement = unbound.RuntimeMeasurement.Clone()
	unbound.RuntimeMeasurement.BoundTable = nil
	for name, pair := range map[string][]types.AnswerBlock{
		"separate call": {first, other[1]},
		"paragraph":     {first, {Kind: types.BlockSection, Text: "next"}, next},
		"supplement":    {supplement, next},
		"role switch":   {unmarked, next},
		"role omitted":  {first, defaults[1]},
		"comparison":    {comparison, next},
		"hidden review": {first, next},
		"unbound":       {first, unbound, next},
	} {
		t.Run(name, func(t *testing.T) {
			text := render.RenderAnswerDocument(&types.AnswerDocumentV2{DocumentModel: "v2", Blocks: pair, HideFrameIntakeReview: name == "hidden review"}, "zh")
			if strings.Count(text, starts) != 2 || strings.Count(text, pairs) != 2 || strings.Contains(text, "配对统计见上方") {
				t.Error("reference crossed answer or query boundary")
			}
		})
	}
	restart := &types.AnswerDocumentV2{DocumentModel: "v2",
		Blocks: []types.AnswerBlock{first, next, {Kind: types.BlockSection, Text: "next"}, blocks[2], blocks[3]}}
	if text := render.RenderAnswerDocument(restart, "zh"); strings.Count(text, pairs) != 2 || strings.Count(text, "配对统计见上方") != 2 {
		t.Fatal("each new run needs its own complete first table")
	}
	var replay types.AnswerDocumentV2
	if err := json.Unmarshal(raw, &replay); err != nil || !types.RebindRuntimeAnswerReceipts(&replay, view) ||
		render.RenderAnswerDocument(&replay, "zh") != render.RenderAnswerDocument(doc, "zh") {
		t.Fatal("replay diverged")
	}
}
