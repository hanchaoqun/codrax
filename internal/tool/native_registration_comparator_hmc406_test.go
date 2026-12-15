package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A source location for the implementation is not a reference to the method
// supplying the comparison. Both methods really pass and call the same target.
func TestHMC406CallerAssertionRegistration(t *testing.T) {
	for _, tc := range []struct {
		method, primary string
		want            bool
	}{
		{"test_negative", "widget.py:1-2", true},
		{"test_positive", "widget.py:1-2", false},
		{"test_positive", "test_widget.py:8", false},
	} {
		t.Run(tc.method+"/"+tc.primary, func(t *testing.T) {
			method := tc.method
			const path = "test_widget.py"
			const body = "import unittest\nfrom widget import increment\nclass Calls(unittest.TestCase):\n    def test_negative(self):\n        for v in (-5,-1):\n            self.assertEqual(increment(v),v+1)\n    def test_positive(self):\n        self.assertEqual(increment(7),8)\n"
			ctx, source, delivery := nativeRegistrationPublicFixtureWithFiles(t, body, path, nil, map[string]string{path: body})
			c := &source.BehaviorContracts[0]
			c.Operator, c.Expected, c.EvidenceRef = types.WriteBehaviorOpSatisfies, "increment(-5) returns -4", tc.primary
			c.Comparator = &types.WriteBehaviorComparator{Subject: "existing caller", Operator: types.WriteBehaviorOpSatisfies, Expected: "value plus one for -5", Relation: types.WriteBehaviorComparatorSameAs, EvidenceRef: path + ":6"}
			ir := ctx.Mutable.WriteAnalysisIR()
			ir.Request.BehaviorContracts = source.BehaviorContracts
			ctx.Mutable.SetWriteAnalysisIR(ir)
			source.WriteAnalysisIR = ir
			ctx.Mutable.SetChangePlan(source)
			if err := ctx.Mutable.AuthorizeNativeTestRegistration(ctx.RepoRoot, delivery, source.BehaviorContracts, source.TargetPaths); err != nil {
				t.Fatal(err)
			}
			ctx.PipelineStage = types.StageVerify
			old := existingTestDeliveryPublicRun(t, ctx)
			ctx.PipelineStage = types.StagePlan
			grant := ctx.Mutable.NativeTestRegistrationAuthorization()
			ctx.Mutable.InstallNativeTestRegistrationIdentity(grant.ID, old)
			nav := ctx.Mutable.NativeTestRegistrationIdentitySnapshot(ctx.RepoRoot)
			if strings.Count(nav, `"comparator_in_range":["increment-result"]`) != 1 || !strings.Contains(nav, `"lines":[4,6],"in_range":[],"comparator_in_range":["increment-result"]`) {
				t.Errorf("comparison is not navigable independently of its implementation: %s", nav)
			}
			var choice types.NativeTestIdentityChoice
			for _, v := range ctx.Mutable.NativeTestRegistrationIdentityChoices(ctx.RepoRoot) {
				if v.AssertionID == method {
					choice = v
				}
			}
			if choice.Ref == "" {
				t.Fatal("missing method selector")
			}
			nativeRegistrationPublicReadPath(t, ctx, path, true, 100)
			if res := nativeRegistrationPublicEmit(t, ctx, "full", nativeRegistrationSelectionPayload(path, choice)); !res.Success {
				t.Fatal(res.Summary)
			}
			plan := ctx.Mutable.ChangePlan()
			if types.BehaviorContractRefHasVerificationWitness(plan, old, c.ID) {
				t.Fatal("historical execution borrowed")
			}
			nativeRegistrationPublicAuthorizeExecution(t, ctx, delivery, source.BehaviorContracts)
			fresh := existingTestDeliveryPublicRun(t, ctx)
			if got := types.BehaviorContractRefHasVerificationWitness(plan, fresh, c.ID); got != tc.want {
				t.Errorf("fresh method applicability for %s: got %v", method, got)
			}
		})
	}
}
