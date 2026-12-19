package tool

import (
	"encoding/json"
	"html"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC445PublicGroupedDetailDisplay(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	query := func() (*types.AnswerSemanticView, []types.AnswerBlock) {
		bus, result, _ := ioActivityPublicQuery(t, string(body), map[string]any{"time_start": 1, "time_end": 1.01})
		view := types.BuildAnswerSemanticViewForBusContext(bus)
		doc := &types.AnswerDocumentV2{DocumentModel: "v2"}
		for _, r := range result.Observations {
			if r.Predicate == types.RuntimeIOInFlightGroupsPredicate {
				for _, v := range []types.RuntimeMeasurementView{types.RuntimeMeasurementMembers, types.RuntimeMeasurementDistribution} {
					doc.Blocks = append(doc.Blocks, types.AnswerBlock{ID: string(v), Kind: types.BlockTable,
						RuntimeMeasurement: &types.AnswerRuntimeMeasurementReceipt{ObservationID: r.ID, View: v}})
				}
			}
		}
		if err := bindRuntimeMeasurementReceipts(doc, view); err != nil || len(doc.Blocks) != 2 {
			t.Fatalf("native binding failed: %v", err)
		}
		return view, doc.Blocks
	}
	view, blocks := query()
	m, d := blocks[0], blocks[1]
	member, dist := m.RuntimeMeasurement.BoundTable, d.RuntimeMeasurement.BoundTable
	if !member.HasNativeMeasurementFacts() || !dist.HasNativeMeasurementFacts() {
		t.Fatalf("missing native display authority %t/%t", member.HasNativeMeasurementFacts(), dist.HasNativeMeasurementFacts())
	}
	shared, totals := member.RowDetails(), dist.RowDetails()
	if len(shared) != 4 || len(totals) != 5 {
		t.Fatalf("expected four groups and a subtotal, got %d/%d", len(shared), len(totals))
	}
	show := func(blocks ...types.AnswerBlock) string {
		doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: blocks}
		return html.UnescapeString(render.RenderAnswerDocument(doc, "zh"))
	}
	first, second := show(m), show(d)
	paired := show(m, d)
	for i, note := range totals {
		if note == "" || strings.Count(second, note) != 1 || i < len(shared) && !strings.Contains(first, shared[i]) {
			t.Fatalf("single table lost row %d", i+1)
		}
		if n := strings.Count(paired, note); n != 1 {
			t.Errorf("displayed row %d detail %d times, want exactly once", i+1, n)
		}
	}
	for _, table := range []*types.RuntimeMeasurementTable{member, dist} {
		for _, row := range table.Rows {
			if !strings.Contains(paired, "| "+strings.Join(row, " | ")+" |") {
				t.Fatalf("missing original row: %v", row)
			}
		}
		for _, text := range table.RowAnnotations() {
			if !strings.Contains(paired, text) {
				t.Fatalf("lost original row annotation: %s", text)
			}
		}
	}
	if !strings.Contains(paired, first) || !strings.Contains(paired, "不能再与明细相加") || strings.Count(paired, "原始来源：") != 2 {
		t.Error("first table, independent sources or subtotal boundary lost")
	}
	for i, size := range member.SharedRowDetailBytes {
		if size != len(totals[i]) || shared[i][:size] != totals[i] {
			t.Fatalf("producer boundary changed at row %d", i+1)
		}
	}
	if !strings.Contains(paired, "逐行说明见上表对应行") || len(member.SharedRowDetailBytes) != len(shared) {
		t.Fatal("missing reference to the exact preceding rows")
	}
	copy := member.Clone()
	copy.SharedRowDetailBytes[0]--
	if _, reuse := dist.DistributionNotesAfter(copy); reuse || !member.IsValid() {
		t.Error("stale or aliased producer boundaries")
	}
	data, err := json.Marshal(member)
	if err != nil || json.Unmarshal(data, &copy) != nil {
		t.Fatal("table round trip failed")
	}
	if _, reuse := dist.DistributionNotesAfter(copy); reuse {
		t.Error("serialized row offsets alone acquired display authority")
	}
	_, other := query()
	system := m
	system.SystemGeneratedKind = types.AnswerSystemGeneratedNativeFacts
	if strings.Count(show(other[0], d), totals[0]) != 2 || strings.Count(show(system, d), totals[0]) != 2 {
		t.Error("shared a detail across different queries or answer surfaces")
	}
	raw, err := json.Marshal(types.AnswerDocumentV2{DocumentModel: "v2", Blocks: blocks})
	var restored types.AnswerDocumentV2
	if err != nil || json.Unmarshal(raw, &restored) != nil || restored.Blocks[0].RuntimeMeasurement.IsBound() ||
		!types.RebindRuntimeAnswerReceipts(&restored, view) || show(restored.Blocks...) != paired || show(d) != second {
		t.Error("projection changed the bound evidence or failed replay")
	}
}
