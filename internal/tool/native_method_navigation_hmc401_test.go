package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Start with real source execution and persisted report bytes. Navigation
// should identify the containing method, not lend the result to the plan.
func TestHMC401MethodNavigation(t *testing.T) {
	const path = "test_widget.py"
	const body = "import unittest\nfrom widget import increment\nclass Tests(unittest.TestCase):\n    def test_alpha(self):\n        self.assertEqual(increment(2), 3)\n    def test_beta(self):\n        self.assertEqual(increment(6), 7)\n"
	ctx, source, delivery := nativeRegistrationPublicFixtureWithFiles(t, body, path, nil, map[string]string{path: body})
	// The controller normally pins this analyzed execution intent.
	source.WriteAnalysisIR = ctx.Mutable.WriteAnalysisIR()
	ctx.Mutable.SetChangePlan(source)
	contracts := source.BehaviorContracts
	contracts[0].EvidenceRef = path + ":5"
	for id, loc := range map[string]string{"cross": path + ":5-6", "other": "other.py:5", "end": path + ":6-7"} {
		c := contracts[0]
		c.ID, c.EvidenceRef = id, loc
		contracts = append(contracts, c)
	}
	if err := ctx.Mutable.AuthorizeNativeTestRegistration(ctx.RepoRoot, delivery, contracts, source.TargetPaths); err != nil {
		t.Fatal(err)
	}
	ctx.PipelineStage = types.StageVerify
	report := existingTestDeliveryPublicRun(t, ctx)
	ctx.PipelineStage = types.StagePlan
	if len(report.ExistingTestExecutions) != 1 {
		t.Fatalf("missing exact execution: %d paths %v", len(report.ExistingTestExecutions), nativeObservedTestPaths(source))
	}
	before, _ := json.Marshal(report)
	grant := ctx.Mutable.NativeTestRegistrationAuthorization()
	show := func(r *types.ChangeReport) string {
		ctx.Mutable.InstallNativeTestRegistrationIdentity(grant.ID, r)
		return ctx.Mutable.NativeTestRegistrationIdentitySnapshot(ctx.RepoRoot)
	}
	snapshot := show(report)
	choices := ctx.Mutable.NativeTestRegistrationIdentityChoices(ctx.RepoRoot)
	if len(choices) != 2 {
		t.Fatalf("selectors: %v", choices)
	}
	for _, c := range choices {
		expected := map[string]string{"test_alpha": `"lines":[4,5],"in_range":["increment-result"]`, "test_beta": `"lines":[6,7],"in_range":["end"]`}[c.AssertionID]
		want := `"assertion_ref":"` + c.Ref + `","file":"test_widget.py",` + expected
		if expected == "" || !strings.Contains(snapshot, want) {
			t.Errorf("missing scoped method: %s", want)
		}
	}

	after, _ := json.Marshal(report)
	if string(before) != string(after) || types.BehaviorContractRefHasVerificationWitness(source, report, "increment-result") {
		t.Fatal("historical source proof changed")
	}
	if len(snapshot) > 8*1024 {
		t.Fatal("identity budget exceeded")
	}
	for name, alter := range map[string]func(*types.ChangeReport){
		"commit": func(r *types.ChangeReport) { r.ExistingTestExecutions[0].AppliedCommitSHA = "other" },
		"duplicate": func(r *types.ChangeReport) {
			r.ExistingTestExecutions = append(r.ExistingTestExecutions, r.ExistingTestExecutions[0])
		},
		"unknown": func(r *types.ChangeReport) { r.ExistingTestExecutions[0].AssertionSourceRanges = nil },
		"digest":  func(r *types.ChangeReport) { r.ExistingTestExecutions[0].TestFileSHA256 = "invalid" },
		"invocation": func(r *types.ChangeReport) {
			r.ExecutedCommands[r.ExistingTestExecutions[0].CommandIndex].InvocationID = "different"
		},
		"duplicate-span": func(r *types.ChangeReport) {
			spans := r.ExistingTestExecutions[0].AssertionSourceRanges
			if len(spans) != 2 {
				t.Fatal("missing real ranges")
			}
			spans[1] = spans[0]
		},
		"foreign":  func(r *types.ChangeReport) { r.ExistingTestExecutions[0].SourcePlanID = "other" },
		"selector": func(r *types.ChangeReport) { r.ExistingTestExecutions[0].TestPath = "other.py" },
		"conflict": func(r *types.ChangeReport) {
			r.ExistingTestExecutions[0].AssertionSourceRanges = append(r.ExistingTestExecutions[0].AssertionSourceRanges, types.ExistingTestAssertionSourceRange{})
		},
	} {
		t.Run(name, func(t *testing.T) {
			var copy types.ChangeReport
			if err := json.Unmarshal(before, &copy); err != nil {
				t.Fatal(err)
			}
			alter(&copy)
			if strings.Contains(show(&copy), `"lines":`) {
				t.Fatal("invented historical method location")
			}
		})
	}
	show(report)
	if result := nativeRegistrationPublicEmit(t, ctx, "full", nativeRegistrationSelectionPayload(path, choices[0])); result.Success || !strings.Contains(result.Summary, "fully delivered") {
		t.Fatal("method range substituted for current read")
	}
	ctx.Mutable.RevokeNativeTestRegistrationAuthorization()
	if show(report) != "" {
		t.Fatal("expired method navigation survived revocation")
	}
}
