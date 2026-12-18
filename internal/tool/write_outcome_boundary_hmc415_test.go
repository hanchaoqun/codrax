package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// An import may be part of the caller check or an independent outcome.
// The analyzer owns that distinction, never a parser of request or result text.
func TestHMC415OutcomeBoundaryEmit(t *testing.T) {
	const caller = `{"id":"caller","kind":"observable","operator":"satisfies","expected":"import and call the public API from the package","required":true}`
	const standalone = `,{"id":"load","kind":"observable","operator":"satisfies","expected":"import alone must work before initialization","required":true,"evidence_ref":"test_api.py:2"}`
	for _, extra := range []string{"", standalone} {
		ctx := newTestBusForWriteAnalysis()
		params := json.RawMessage(`{
			"task":{"kind":"bugfix","scope":"micro","summary":"fix public entry point"},
			"risk":{"overall":"low"},
			"constraints":[{"kind":"preserve_config","target":"setup.py"}],
			"behavior_contracts":[` + caller + extra + `]
		}`)
		res, err := (&EmitWriteAnalysis{}).Execute(ctx, params)
		if err != nil || !res.Success {
			t.Fatalf("emit failed: %v %+v", err, res)
		}
		req := ctx.Mutable.WriteAnalysisIR().Request
		required := types.RequiredWriteBehaviorContractIDs(req.BehaviorContracts, true)
		if len(req.Constraints) != 1 || req.Constraints[0].Target != "setup.py" || len(required) != len(req.BehaviorContracts) {
			t.Fatalf("unexpected constraints or obligations: %+v", req)
		}
		if _, ok := required["caller"]; !ok {
			t.Fatal("caller disappeared")
		}
		if _, ok := required["load"]; ok != (extra != "") {
			t.Fatalf("standalone obligation rewritten: %v", required)
		}
	}
}

func TestHMC415OutcomeBoundaryProbeFeedback(t *testing.T) {
	for _, language := range []string{"python", "javascript"} {
		path := map[string]string{"python": "api.py", "javascript": "api.js"}[language]
		plan := &types.ChangePlan{
			ID: "plan", TargetPaths: []string{path},
			BehaviorContracts: []types.WriteBehaviorContract{
				{ID: "caller", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpSatisfies, Required: true, Expected: "call public API"},
				{ID: "draft", Kind: types.WriteBehaviorObservable, Operator: types.WriteBehaviorOpSatisfies, Required: true, Source: types.WriteBehaviorContractSourceExpectedOutcomeFallback},
			},
			VerificationProbes: []types.VerificationProbe{{
				ID: "check", Language: language, ContractRefs: []string{"caller"}, ChangedSymbolRefs: []string{"path:" + path},
			}},
		}
		report := &types.ChangeReport{
			Passed:           true,
			TestResults:      []types.TestResult{{AssertionID: "check", Suite: "verification_probe/" + language, Passed: true}},
			ExecutedCommands: []types.ExecutedCommand{{Runner: "verification_probe", Framework: language, Source: "pre_suite_verification_probe", Outcome: "executed"}},
		}
		count := 0
		for _, r := range verificationConfidenceRecordsFromReport(plan, report) {
			if r.Category != "probe_soft_contract_refs" {
				continue
			}
			count++
			if len(r.ContractRefs) != 1 || r.ContractRefs[0] != "caller" || !strings.Contains(r.Detail, "required behavior") || strings.Contains(r.Detail, "fallback") {
				t.Errorf("draft and required contract confused: %+v", r)
			}
			if language == "python" {
				if r.Status != "missing" || r.ReasonCode != "verification_probe_missing_soft_contract_ref" {
					t.Errorf("Python declaration minted proof: %+v", r)
				}
			} else if r.Status != "satisfied" || r.ReasonCode != "verification_probe_soft_contract_ref_covered" {
				t.Errorf("supported probe lost coverage: %+v", r)
			}
		}
		if count != 1 {
			t.Errorf("%s: got %d records, want one", language, count)
		}
	}
}
