package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// The first applied plan already has the same physical method receipts as
// read-only registration. An exact method name is not evidence for a line
// in a different method (or for an import that supplied the function).
func TestHMC407OrdinaryMethodScopePublic(t *testing.T) {
	for _, dir := range []string{"", "checks/"} {
		for _, failed := range []bool{false, true} {
			name := "pass"
			if failed {
				name = "failure"
			}
			t.Run(dir+name, func(t *testing.T) {
				path := dir + "test_widget.py"
				body := "import unittest\nfrom widget import increment\nclass Calls(unittest.TestCase):\n    def test_negative(self):\n        self.assertEqual(increment(-5), -4)\n    def test_positive(self):\n        self.assertEqual(increment(7), 8)\n"
				if failed {
					body = strings.Replace(body, ", -4)", ", -3)", 1)
				}
				ctx, plan, _ := nativeRegistrationPublicFixtureWithFiles(t, body, path, nil, map[string]string{path: body})
				ctx.Mutable.RevokeNativeTestRegistrationAuthorization()
				var refs []string
				contract := plan.BehaviorContracts[0]
				plan.BehaviorContracts = nil
				for _, spec := range []struct{ id, main, comparison string }{
					{"direct", path + ":4-5", ""},
					{"setup", path + ":2", ""},
					{"sibling", path + ":7", ""},
					{"alias", dir + "./test_widget.py:7", ""},
					{"alias_comparison", "widget.py:2", dir + ".//test_widget.py:7"},
					{"valid_alias", dir + "./test_widget.py:5", ""},
					{"cross", path + ":5-6", ""},
					{"comparison", "widget.py:2", path + ":5"},
					{"conflict", path + ":5", path + ":7"},
					{"ordinary", "widget.py:2", ""},
				} {
					c := contract
					c.ID, c.Expected, c.EvidenceRef = spec.id, "increment(-5) == -4", spec.main
					if spec.comparison != "" {
						c.Comparator = &types.WriteBehaviorComparator{Relation: types.WriteBehaviorComparatorSameAs, EvidenceRef: spec.comparison, Expected: "-4"}
					}
					plan.BehaviorContracts = append(plan.BehaviorContracts, c)
					refs = append(refs, c.ID)
				}
				ir := ctx.Mutable.WriteAnalysisIR()
				ir.Request.BehaviorContracts = plan.BehaviorContracts
				plan.WriteAnalysisIR = ir
				plan.ProjectTestObservations = []types.ProjectTestObservation{{ID: "declared", TestPath: path, AssertionSuite: strings.ReplaceAll(dir, "/", ".") + "test_widget.Calls", AssertionID: "test_negative", ContractRefs: refs}}
				if !failed {
					plan.ProjectTestObservations[0].AssertionSuite = "Calls" // ordinary plans may omit the module
				}
				ctx.Mutable.SetWriteAnalysisIR(ir)
				ctx.Mutable.SetChangePlan(plan)
				ctx.PipelineStage = types.StageVerify
				r := existingTestDeliveryPublicRun(t, ctx)
				if r.Passed == failed || len(r.ExistingTestExecutions) != 1 || len(r.ExistingTestExecutions[0].AssertionSourceRanges) != 2 || r.ExistingTestExecutions[0].NativeTestRegistrationDigest != "" {
					t.Fatalf("expected ordinary exact-file execution with both methods: %+v", r.ExistingTestExecutions)
				}
				check := func(label string, report *types.ChangeReport, anchored bool) {
					t.Helper()
					relevance := BuildVerifyFailureContractRelevance(report, plan)
					hits := relevance.HitByContractID()
					for _, ref := range refs {
						want := ref == "ordinary" || anchored && (ref == "direct" || ref == "comparison" || ref == "valid_alias")
						got := types.BehaviorContractRefHasVerificationWitness(plan, report, ref)
						if got != (want && !failed) {
							t.Errorf("%s: observed %s=%v", label, ref, got)
						}
						if _, hit := hits[ref]; hit != (want && failed) {
							t.Errorf("%s: attributed failure to %s=%v", label, ref, hit)
						}
					}
				}
				check("current", r, true)
				// The raw producer and the restored proof view must agree. A
				// stale positive label cannot replace an in-method line binding.
				if !failed {
					for _, c := range plan.BehaviorContracts {
						ok := false
						for _, record := range r.VerificationConfidence {
							if types.VerificationConfidenceRecordCoversContract(record, c) {
								ok = true
							}
						}
						if ok != (c.ID == "direct" || c.ID == "comparison" || c.ID == "valid_alias" || c.ID == "ordinary") {
							t.Errorf("raw confidence %s=%v", c.ID, ok)
						}
					}
					restored := *r
					restored.VerificationConfidence = []types.VerificationConfidenceRecord{{
						Category: "project_test_contract_refs", Status: "satisfied", ContractRefs: refs,
					}}
					check("restored labels", &restored, true)
				}
				raw, err := json.Marshal(r)
				if err != nil {
					t.Fatal(err)
				}
				for name, alter := range map[string]func(*types.ChangeReport){
					"absent-range-binding": func(r *types.ChangeReport) { r.ExistingTestExecutions[0].AssertionSourceSHA256 = "" },
					"rebound": func(r *types.ChangeReport) {
						spans := r.ExistingTestExecutions[0].AssertionSourceRanges
						spans[0].LineStart, spans[1].LineStart = spans[1].LineStart, spans[0].LineStart
						spans[0].LineEnd, spans[1].LineEnd = spans[1].LineEnd, spans[0].LineEnd
					},
					"planner":   func(r *types.ChangeReport) { r.Channel = types.ChangeReportChannelPlannerProbe },
					"unstamped": func(r *types.ChangeReport) { r.Channel = "" },
					"stale":     func(r *types.ChangeReport) { r.ExistingTestExecutions[0].AppliedCommitSHA = "unknown" },
					"missing":   func(r *types.ChangeReport) { r.ExistingTestExecutions = nil },
					"ambiguous": func(r *types.ChangeReport) {
						r.ExistingTestExecutions = append(r.ExistingTestExecutions, r.ExistingTestExecutions[0])
					},
				} {
					var copy types.ChangeReport
					if err := json.Unmarshal(raw, &copy); err != nil {
						t.Fatal(err)
					}
					alter(&copy)
					check(name, &copy, false)
				}
			})
		}
	}

}
