package agent

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC402GroupCoordinates(t *testing.T) {
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	contract := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	if len(sel) != 1 || len(refs) != 1 {
		t.Fatal("expected one distribution")
	}
	refs[0].RowIndices = []int{4, 0}
	hmc364CompleteUnit(t, ctx, sel[:1], types.InvestigationInterpretationUnit{Text: "本组读写合计与其中的读不能相加。", NativeRefs: refs[:1]})
	prompt := dependencyObservationMessages(t, ctx.ShallowClone())
	if !strings.Contains(prompt, "members lists its declared population") || strings.Contains(prompt, "members lists the producer's accepted interval or endpoint witnesses") {
		t.Error("a group roster is not a list of individual witnesses")
	}
	for _, view := range []types.RuntimeMeasurementView{types.RuntimeMeasurementMembers, types.RuntimeMeasurementDistribution} {
		r := types.AnswerRuntimeMeasurementReceipt{ObservationID: sel[0].ObservationID, View: view}
		if !types.BindRuntimeMeasurementReceipt(&r, contract) || r.BoundTable.Grouping == nil {
			t.Fatal("missing native grouping")
		}
		var line string
		prefix := fmt.Sprintf("- observation_id=%q view=%q ", r.ObservationID, view)
		for _, l := range strings.Split(prompt, "\n") {
			if strings.HasPrefix(l, prefix) && strings.Contains(l, "; preview=") {
				line = l
				break
			}
		}
		_, raw, ok := strings.Cut(line, "; preview=")
		var p struct {
			Grouping *types.RuntimeMeasurementGrouping
			Rows     [][]string
		}
		if !ok || json.Unmarshal([]byte(raw), &p) != nil || len(p.Rows) == 0 {
			t.Fatalf("missing %s preview: %.210s", view, line)
		}
		if !reflect.DeepEqual(p.Grouping, r.BoundTable.Grouping) {
			t.Errorf("%s lost group boundaries %v", view, p.Grouping)
		}
		notes := hmc282SelectorNotes(t, prompt)[r.ObservationID+"/"+string(view)]
		want := []string{"配对歧义 1 组", "未配对发起 1", "窗内发起 6＝配对 3＋未纳入 3", "相交配对 4＝窗内发起 3＋窗外发起 1"}
		for _, fact := range want {
			if !strings.Contains(strings.Join(notes, "\n"), fact) {
				t.Errorf("unpublished %s: %s", view, fact)
			}
		}
		for _, kind := range []types.AnswerBlockKind{types.BlockSummary, types.BlockTable, types.BlockDiagram} {
			doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "measure", Kind: kind, RuntimeMeasurement: &r}}}
			got := render.RenderAnswerDocument(doc, "zh")
			for _, fact := range want {
				if strings.Count(got, fact) != 1 {
					t.Errorf("%s/%s expected once: %s", view, kind, fact)
				}
			}
			if strings.Contains(got, "-->") || strings.Contains(got, "->>") {
				t.Error("measurements acquired a causal edge")
			}
		}
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Error("changed causal projection")
	}
}
