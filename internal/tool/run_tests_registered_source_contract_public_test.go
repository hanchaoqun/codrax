package tool

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A retained file is not an editable plan target. Only the bytes of the
// current, authorized and actually executed registration can serve as an
// independent source-line witness; a passing method does not prove its import.
func TestRunTestsRegisteredRetainedSourceContract(t *testing.T) {
	const retained = "test_widget.py"
	for _, mode := range []string{"authorized", "revoked", "dirty", "failed", "skipped", "partial_skip", "missing_base", "dirty_at_analysis", "foreign_repo"} {
		t.Run(mode, func(t *testing.T) {
			body := nativeRegistrationTestBody
			switch mode {
			case "failed":
				body = strings.Replace(body, "increment(2), 3", "increment(2), 200", 1)
			case "skipped":
				body = strings.Replace(body, "    def test_value", "    @unittest.skip('not run')\n    def test_value", 1)
			case "partial_skip":
				body += "    @unittest.skip('not run')\n    def test_another(self): pass\n"
			}
			ctx, source, delivery := nativeRegistrationPublicFixtureWithFiles(t, body, retained, map[string]string{"sibling.py": body})
			ctx.WorktreeBaseSHA = strings.TrimSpace(b1575FixtureGit(t, ctx.RepoRoot, "rev-parse", "HEAD^"))
			if mode == "missing_base" {
				ctx.WorktreeBaseSHA = ""
			} else if mode == "dirty_at_analysis" {
				ctx.WorktreeBaseDirtyPaths = []string{retained}
			}
			want := layoutContract("retained-import", retained+":2", "from widget import increment")
			want.Operator = types.WriteBehaviorOpContains
			explanation := want
			explanation.ID, explanation.Expected = "explanation", "the module still imports increment as before"
			other := want
			other.ID, other.EvidenceRef = "sibling-import", "sibling.py:2"
			runtime := want
			runtime.ID, runtime.Kind = "runtime", types.WriteBehaviorObservable
			absent := explanation
			absent.ID, absent.Operator = "absent-explanation", types.WriteBehaviorOpNotContains
			sparse := want
			sparse.ID, sparse.EvidenceRef = "sparse-background", retained+":2,4"
			source.BehaviorContracts = append(source.BehaviorContracts, want, explanation, other, runtime, absent, sparse)
			if err := ctx.Mutable.AuthorizeNativeTestRegistration(ctx.RepoRoot, delivery, source.BehaviorContracts, source.TargetPaths); err != nil {
				t.Fatal(err)
			}
			nativeRegistrationPublicRead(t, ctx, true, 100)
			if result := nativeRegistrationPublicEmit(t, ctx, "full", nativeRegistrationPublicPayload()); !result.Success {
				t.Fatal(result.Summary)
			}
			plan := ctx.Mutable.ChangePlan()
			originalRoot := ctx.RepoRoot
			beforeHead := sourceContractHead(t, originalRoot)
			nativeRegistrationPublicAuthorizeExecution(t, ctx, delivery, source.BehaviorContracts)
			if mode == "revoked" {
				ctx.Mutable.RevokeNativeTestRegistrationExecution()
			} else if mode == "dirty" {
				body += "# not the registered bytes\n"
				writeVerificationWorktreeFile(t, ctx.RepoRoot, retained, body)
			} else if mode == "foreign_repo" {
				foreign, _, _ := nativeRegistrationPublicFixture(t, body)
				ctx.RepoRoot, ctx.MainRepoRoot = foreign.RepoRoot, foreign.MainRepoRoot
			}
			report := existingTestDeliveryPublicRun(t, ctx)
			for _, comp := range report.RegisteredSourceComparisons {
				if comp.ContractRef == sparse.ID {
					t.Fatalf("a sparse evidence list was executed as a single-line source comparison: %+v", comp)
				}
			}
			for _, records := range [][]types.VerificationConfidenceRecord{report.VerificationConfidence, types.EffectiveVerificationConfidence(plan, report)} {
				var exact, mismatch bool
				for _, rec := range records {
					if rec.Category != "source_contract_refs" {
						continue
					}
					if slices.Contains(rec.ContractRefs, sparse.ID) {
						t.Fatal("sparse evidence list certified or reported as actually compared")
					}
					if slices.Contains(rec.ContractRefs, want.ID) {
						exact = rec.Status == "satisfied" && rec.WitnessKind == types.WriteBehaviorWitnessSourceText
					}
					if slices.Contains(rec.ContractRefs, explanation.ID) {
						mismatch = rec.Status == "missing" && rec.ReasonCode == "post_apply_source_contract_value_mismatch"
					}
					if rec.Status == "satisfied" && (slices.Contains(rec.ContractRefs, explanation.ID) || slices.Contains(rec.ContractRefs, other.ID) || slices.Contains(rec.ContractRefs, runtime.ID) || slices.Contains(rec.ContractRefs, absent.ID)) {
						t.Fatalf("source witness exceeded its contract/file: %+v", rec)
					}
				}
				if exact != (mode == "authorized") || mismatch != (mode == "authorized") {
					t.Errorf("exact source witness=%t, explanation mismatch=%t; want both %t", exact, mismatch, mode == "authorized")
				}
			}
			if mode == "authorized" && (!report.Passed || len(report.ExistingTestExecutions) != 1 || report.ExistingTestExecutions[0].AssertionCount != 1) {
				t.Fatalf("existing method must actually pass independently: %+v", report.ExistingTestExecutions)
			}
			if mode == "authorized" {
				for _, eraseSource := range []bool{false, true} {
					altered := *report
					altered.VerificationConfidence = slices.Clone(report.VerificationConfidence)
					for i, row := range altered.VerificationConfidence {
						if row.Category == "source_contract_refs" && slices.Contains(row.ContractRefs, explanation.ID) {
							altered.VerificationConfidence[i].Status = "satisfied"
							if eraseSource {
								altered.VerificationConfidence[i].Source = ""
							}
						}
					}
					if _, ok := types.CoveredWriteBehaviorContractIDs(plan.BehaviorContracts, types.EffectiveVerificationConfidence(plan, &altered))[explanation.ID]; ok {
						t.Errorf("display status signed the mismatched explanation (source erased=%v)", eraseSource)
					}
				}
				for _, alteration := range []string{"stale_invocation", "missing_receipt", "missing_comparison", "duplicate_comparison", "changed_comparison", "wrong_digest", "duplicate_receipt", "wrong_plan", "different_contract", "orphan_display"} {
					t.Run(alteration, func(t *testing.T) {
						clone := *report
						clone.ExistingTestExecutions = slices.Clone(report.ExistingTestExecutions)
						clone.RegisteredSourceComparisons = slices.Clone(report.RegisteredSourceComparisons)
						recovered := plan
						switch alteration {
						case "orphan_display":
							recovered = nil
							clone.RegisteredSourceComparisons, clone.ExistingTestExecutions = nil, nil
						case "stale_invocation":
							fresh := existingTestDeliveryPublicRun(t, ctx)
							clone = *fresh
							clone.VerificationConfidence = report.VerificationConfidence
							clone.RegisteredSourceComparisons = report.RegisteredSourceComparisons
						case "missing_comparison":
							clone.RegisteredSourceComparisons = nil
						case "duplicate_comparison", "changed_comparison":
							for i, comp := range clone.RegisteredSourceComparisons {
								if comp.ContractRef == want.ID {
									if alteration == "duplicate_comparison" {
										clone.RegisteredSourceComparisons = append(clone.RegisteredSourceComparisons, comp)
									} else {
										clone.RegisteredSourceComparisons[i].Matched = !comp.Matched
									}
								}
							}
						case "missing_receipt":
							clone.ExistingTestExecutions = nil
						case "wrong_digest":
							clone.ExistingTestExecutions[0].TestFileSHA256 = strings.Repeat("a", 64)
						case "duplicate_receipt":
							clone.ExistingTestExecutions = append(clone.ExistingTestExecutions, clone.ExistingTestExecutions[0])
						case "wrong_plan":
							clone.PlanID += "-other"
						case "different_contract":
							p := *plan
							p.BehaviorContracts = slices.Clone(plan.BehaviorContracts)
							p.BehaviorContracts[1].Expected = "different source"
							recovered = &p
						}
						refs := types.CoveredWriteBehaviorContractIDs(plan.BehaviorContracts, types.EffectiveVerificationConfidence(recovered, &clone))
						if _, ok := refs[want.ID]; ok {
							t.Fatal("stored static witness lent authority outside its original registration, invocation, and contract")
						}
					})
				}
				next, nextSource, nextDelivery := nativeRegistrationPublicFixture(t, body)
				next.WorktreeBaseSHA = strings.TrimSpace(b1575FixtureGit(t, next.RepoRoot, "rev-parse", "HEAD^"))
				nextSource.BehaviorContracts = append(nextSource.BehaviorContracts, want)
				if err := next.Mutable.AuthorizeNativeTestRegistration(next.RepoRoot, nextDelivery, nextSource.BehaviorContracts, nextSource.TargetPaths); err != nil {
					t.Fatal(err)
				}
				nativeRegistrationPublicRead(t, next, true, 100)
				if res := nativeRegistrationPublicEmit(t, next, "full", nativeRegistrationPublicPayload()); !res.Success {
					t.Fatal(res.Summary)
				}
				nextPlan := next.Mutable.ChangePlan()
				next.PipelineStage = types.StageVerify // no execution grant for this new generation
				nextReport := existingTestDeliveryPublicRun(t, next)
				ledger := types.BuildVerificationProofLedger(nextPlan, nextReport, []types.VerificationProofArtifact{{Plan: plan, Report: report}})
				ordinary := &types.ChangePlan{ID: "later-ordinary", TargetPaths: []string{"widget.py"}, BehaviorContracts: []types.WriteBehaviorContract{want}}
				ordinaryLedger := types.BuildVerificationProofLedger(ordinary, &types.ChangeReport{PlanID: ordinary.ID}, []types.VerificationProofArtifact{{Plan: plan, Report: report}})
				for _, currentLedger := range []types.VerificationProofLedger{ledger, ordinaryLedger} {
					for _, item := range currentLedger.Obligations {
						if item.ContractRef == want.ID && item.Status == types.VerificationProofLedgerItemCovered {
							t.Error("historical registered source proof signed a new generation without a comparison")
						}
					}
				}
			}
			current, err := os.ReadFile(filepath.Join(originalRoot, retained))
			if err != nil || string(current) != body || sourceContractHead(t, originalRoot) != beforeHead || slices.Contains(plan.TargetPaths, retained) || len(plan.Changes) != 0 {
				t.Fatal("static evidence changed target ownership, working bytes, or HEAD")
			}
		})
	}
}
