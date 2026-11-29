package agent

import "testing"

// The two steps that close the plan of a first request, at the unit level,
// for the branches no public dispatch reaches: the dynamic context's account
// (closePlan) and the first request's account (closeFirstRequest). A budgeted
// dispatch always writes its head note, so the public entry never builds an
// empty dynamic context, and the dispatch hands the close to a non-nil
// evaluator; both are pinned here.

// An empty dynamic context adds no message to the planned request; a dynamic
// context adds its own user message. The planned request carries the schema
// the plan measured, not the one the allocation charged.
func TestFinalizerPlanOfAnEmptyDynamicContextCountsNoDynamicMessage(t *testing.T) {
	budget := &finalizerPromptBudget{StaticBytes: 1000, SchemaBytes: 300, TailBytes: 40, RequestAllocationBytes: 5000}
	budget.measureFirstRequestSchema = func() int { return 280 }
	trace := &answerDocDynamicTrace{promptBudget: budget}
	for _, tc := range []struct {
		instruction string
		want        int
	}{
		{"", 1000 + 40 + 280},
		{"dynamic context", 1000 + 40 + 280 + len("user") + len("dynamic context")},
	} {
		trace.closePlan(tc.instruction)
		budget.closeFirstRequest()
		if budget.PlannedRequestBytes != tc.want || budget.PlannedSchemaBytes != 280 || budget.DynamicPublishedBytes != len(tc.instruction) ||
			budget.MinimalRequestBytes != tc.want || budget.HeadroomBytes != 5000-tc.want {
			t.Fatalf("dynamic context %q: planned %d (want %d), planned schema %d, published %d, smallest form %d, headroom %d",
				tc.instruction, budget.PlannedRequestBytes, tc.want, budget.PlannedSchemaBytes, budget.DynamicPublishedBytes, budget.MinimalRequestBytes, budget.HeadroomBytes)
		}
	}
}

// A dispatch without a plan closes none: an evaluator that built no budget,
// and no evaluator at all.
func TestFinalizerPlanCloseWithoutAPlanDoesNothing(t *testing.T) {
	(&answerDocumentEvaluator{}).closeFirstRequestPlan()
	var none *answerDocumentEvaluator
	none.closeFirstRequestPlan()
}
