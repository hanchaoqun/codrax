package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC409IOGroupBoundariesAcrossStages(t *testing.T) {
	// The two groups both cover the full window. Only one has a
	// single accepted interval that can do so. Family diagnostics do
	// not partition either group's starts.
	ctx, _, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementMembers)
	if len(sel) != 1 || len(refs) != 1 {
		t.Fatal("expected the original grouped roster")
	}
	r := sel[0]
	if !types.BindRuntimeMeasurementReceipt(&r, types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract) {
		t.Fatal("unbound roster")
	}
	table := r.BoundTable
	rows := table.RowDetails()
	if len(rows) != 4 || !strings.Contains(rows[0], "完整驻留 4–6 ms") || !strings.Contains(rows[1], "完整驻留 10–10 ms") ||
		!strings.Contains(rows[0], "窗内发起 6＝配对 3＋未纳入 3") || !strings.Contains(rows[0], "本组零贡献 0 ms") || !strings.Contains(rows[1], "本组零贡献 0 ms") {
		t.Fatalf("lost distinct populations or their balance: %v", rows)
	}
	const diagnostic = "未配对发起 1、完成 0，配对歧义 1 组，抑制配对 2 次"
	if !strings.Contains(strings.Join(table.Notes, " "), diagnostic) || strings.Contains(strings.Join(rows, " "), diagnostic) {
		t.Fatal("lost family coverage or allocated it to a group")
	}
	explore := ctx.ShallowClone()
	explore.AgentName, explore.Stage = types.AgentExplorer, types.StageExplore
	emit := &tool.EmitInvestigationComplete{}
	schema := (&explorerEvaluator{}).FilterToolSchemas(explore, []llm.ToolSchema{{Name: emit.Name(), Description: emit.Description(), Parameters: emit.Parameters()}})[0]
	refs[0].RowIndices = []int{0, 1}
	hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Compare these groups.", NativeRefs: refs})
	final := dependencyObservationMessages(t, ctx.ShallowClone())
	for stage, input := range map[string]string{"investigation": schema.Description, "final": final} {
		for _, limit := range []string{
			"excluded starts include in-scope unpaired or ambiguity-suppressed starts",
			"no bias direction or lower bound follows",
			"RQ and BIO link or independence unknown",
			"Never add or allocate family counts",
			"depth counts requests at an instant, not union time",
			"peak = maximum simultaneous count (no denominator); mean = cumulative request time / window duration",
			"Full union may join successive requests",
			"Even at low depth: " + types.IORequestStateBoundary,
		} {
			if strings.Count(input, limit) != 1 {
				t.Errorf("%s missing or repeated: %s", stage, limit)
			}
		}
	}
	if len(table.GroupInterpretationTeaching()) > 396+len(types.IORequestStateBoundary) {
		t.Fatal("expanded the shared group teaching budget")
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("changed trace causal projection")
	}
}
