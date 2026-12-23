package agent

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC415GroupedTimeStaysOnItsOwnSweep(t *testing.T) {
	ctx, result, _ := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	before := string(hmc218CausalProjection(t, ctx))
	const key = "block/block_rq 8,0 合并"
	for face, body := range map[string]string{"tool": result.Summary, "final": dependencyObservationMessages(t, ctx.ShallowClone())} {
		i := strings.Index(body, key)
		if i < 0 {
			t.Errorf("%s lacks named subtotal", face)
			continue
		}
		line, _, _ := strings.Cut(body[i:], "\n")
		head := string([]rune(line)[:min(110, len([]rune(line)))])
		for _, want := range []string{"本组零贡献 0 ms", "并集 10 ms", "20 请求·ms ÷ 10 ms ≈ 2 个"} {
			if !strings.Contains(head, want) {
				t.Errorf("%s: %q missing from compact prefix %s", face, want, head)
			}
		}
	}
	sel, refs := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	refs[0].RowIndices = []int{4, 2}
	h := hmc364CompleteUnit(t, ctx, sel, types.InvestigationInterpretationUnit{Text: "Compare a subtotal with its write group.", NativeRefs: refs})
	c := types.BuildAnswerSemanticViewForAgentContext(ctx).RuntimeMeasurementContract
	rows := investigationNativeReferenceContexts(h, c)[0][0].RowDetails
	if len(rows) != 2 || !strings.Contains(rows[0], key) || !strings.Contains(rows[0], "本组零贡献 0 ms") || !strings.Contains(rows[1], "block/block_rq 8,0 W") || !strings.Contains(rows[1], "本组零贡献 4 ms") {
		t.Errorf("row attribution: %v", rows)
	}
	if before != string(hmc218CausalProjection(t, ctx)) {
		t.Fatal("group sweep changed causal projection")
	}
}
