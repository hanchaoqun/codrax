package agent

import (
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameInvestigationPreservesCustomTeaching(t *testing.T) {
	original := traceTeachingSkill(t, "explore-skill")
	compact := original.SingleFrameInvestigation()
	if compact == original || !slices.Equal(compact.Prohibitions, original.Prohibitions) || !slices.Equal(compact.ToolSuggestions, original.ToolSuggestions) || len(compact.WorkflowTierB) != len(original.WorkflowTierB)-1 {
		t.Fatal("unexpected workflow, tool or authority change")
	}
	custom := *original
	custom.Workflow = append(slices.Clone(custom.Workflow), "Keep custom instructions.")
	if custom.SingleFrameInvestigation() != &custom {
		t.Fatal("replaced customer workflow")
	}
	custom = *original
	custom.WorkflowTierB = slices.Clone(custom.WorkflowTierB)
	custom.WorkflowTierB[0].Body += " Keep custom limits."
	if custom.SingleFrameInvestigation() != &custom {
		t.Fatal("replaced customer trace limits")
	}
}

func TestFrameLedgerSharesOnlyExactSourceAndScope(t *testing.T) {
	g := answerDocNativeDeferredGroups{singleFrame: true, identity: &types.AnswerRequestIdentity{}}
	g.identity.EnableFramePresentation()
	for i, id := range []string{"a", "b", "c", "d"} {
		r := types.ObservationPromptRecord{ID: id, Producer: "trace_query", Source: "trace-A", Span: "line-" + id, Claim: "claim-" + id, Negative: i == 1}
		scope := "full"
		if i == 2 {
			scope = "callback"
		}
		if i == 3 {
			r.Source = "trace-B"
		}
		g.generic = append(g.generic, planAnswerDocObservationRecord(r, "local", scope))
	}
	p := g.planGeneric(types.ObservationLedger{}, &answerDocNativePresentationReceipt{})
	p.identity = g.identity
	for _, inventory := range []bool{true, false} {
		got := p.render(inventory)
		if p.bytes(inventory) != len(got) || strings.Count(got, "[L1]") != 2 || strings.Count(got, "trace-A") != 2 || strings.Count(got, "trace-B") != 1 || strings.Count(got, "callback") != 1 || strings.Count(got, "span_role=local") != 4 || strings.Count(got, "negative=true") != 1 {
			t.Fatal(got)
		}
		for _, id := range []string{"a", "b", "c", "d"} {
			if strings.Count(got, "line-"+id) != 1 || strings.Count(got, "claim-"+id) != 1 {
				t.Fatal(got)
			}
		}
	}
}
