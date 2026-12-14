package tool

import (
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC396IndependentChannelComparisons(t *testing.T) {
	ctx, p, _ := reviewedCommandFixture(t, commandBody396)
	var assertions []types.WriteBehaviorContract
	for _, test := range []struct {
		id       string
		op       types.WriteBehaviorOperator
		expected string
		exit     bool
	}{
		{"found", types.WriteBehaviorOpContains, "8", false},
		{"not-stderr", types.WriteBehaviorOpNotContains, "different", false},
		{"matched-exact", types.WriteBehaviorOpEquals, "8\n", false},
		{"not-exact", types.WriteBehaviorOpEquals, "8", false},
		{"in-stderr", types.WriteBehaviorOpContains, "different", false},
		{"blank", types.WriteBehaviorOpContains, "", false},
		{"preserve-space", types.WriteBehaviorOpContains, " 8", false},
		{"has-LF", types.WriteBehaviorOpNotContains, "\n", false},
		{"not-code", types.WriteBehaviorOpContains, "0", true},
	} {
		c := p.BehaviorContracts[0]
		if test.exit {
			c = p.BehaviorContracts[1]
		}
		c.ID, c.Operator, c.Expected = test.id, test.op, test.expected
		assertions = append(assertions, c)
	}
	p.BehaviorContracts = assertions
	ctx.Mutable.SetChangePlan(p)
	report := existingTestDeliveryPublicRun(t, ctx)
	covered := types.CoveredWriteBehaviorContractIDs(p.BehaviorContracts, types.EffectiveVerificationConfidence(p, report))
	for _, id := range []string{"found", "not-stderr", "matched-exact"} {
		if _, ok := covered[id]; !ok {
			t.Errorf("missing %s: %v", id, covered)
		}
	}
	if len(covered) != 3 {
		t.Errorf("incorrect channel or comparator: %v", covered)
	}
}
