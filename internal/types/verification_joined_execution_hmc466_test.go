package types

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestHMC466JoinedSourceIsPerFile(t *testing.T) {
	a := VerificationProofArtifact{joined: &joinedProbeExecution{
		paths:    map[string]bool{"path:a.py": true},
		reviewed: map[string]string{"first": "a.py", "second": "b.py"},
	}}
	if !a.JoinedSourceFunction("a.py", "first") || a.JoinedSourceFunction("a.py", "second") || a.JoinedSourceFunction("b.py", "second") || a.JoinedSourceFunction("a.py", "notReviewed") {
		t.Fatal("joined execution escaped its selected path and reviewed declaration")
	}
}

// Two real processes from §465 B, each observing a different changed owner.
// Only read the selected JSON snapshots. The expected content digest was
// independently measured on the materialized delivery, not taken from a probe.
func TestHMC466JoinedExecutionArchive(t *testing.T) {
	dir := os.Getenv("CODRAX_HMC466_PLANS")
	if dir == "" {
		t.Skip("requires §465 B original plans and immutable reports")
	}
	const path = "packages/widget/widget.py"
	const sha = "08877b4e948c9dbd93e19d66ab3a287607cac17942182bbcb7c1a7185b7de630"
	load := func(id, digest string) VerificationProofArtifact {
		t.Helper()
		var a VerificationProofArtifact
		for name, dst := range map[string]any{id + ".json": &a.Plan, id + "." + digest + ".report.json": &a.Report} {
			raw, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, dst); err != nil {
				t.Fatal(err)
			}
		}
		return a
	}
	for _, tc := range []string{
		"selected", "not_bound", "stale_commit", "stale_source", "wrong_root", "lost_hit",
		"missing_review", "borrowed_review", "different_owner", "duplicate_invocation",
		"changed_followup_report", "changed_source_report", "failed_rebind", "serialized",
		"changed_followup_declaration", "changed_source_declaration", "changed_inherited_declaration",
		"changed_target_paths", "detached_source_report",
	} {
		t.Run(tc, func(t *testing.T) {
			source := load("plan-1798707382313066000-88077", "9220dbc37c6d14af9257a03a74abf75467daa9d6c3e5fb2e53fa7119ddc5b115")
			next := load("plan-1798707564739551000-88077", "60d68f13db96f01484fdca371a349756e7cfabb7a6df33cc6c1e9ca9434b6afd")
			local, reviewed := next.Report.ExecutedCommands[0].ProbeExecution, &next.Report.ExecutedCommands[1]
			if local.TargetExecution.Targets[0].Owners[0].ModuleFunction != "increment" || reviewed.ReviewedProbeReportID == "" {
				t.Fatal("not the expected disjoint owner fixture")
			}
			switch tc {
			case "stale_commit":
				source.Plan.AppliedCommitSHA = strings.Repeat("b", 40)
				source.Plan.PatchEffect.HeadRef = source.Plan.AppliedCommitSHA
			case "wrong_root":
				source.Plan.WorktreePath += ".other"
			case "lost_hit":
				local.TargetExecution.Targets[0].Owners[0].ExecutedLines = nil
			case "missing_review":
				reviewed.ReviewedProbeReportID = ""
			case "borrowed_review":
				reviewed.ReviewedProbeReportID = source.Plan.ID + ".8baedc1fac3fa8464f9ee3474bb0ea8cb6de66bbb2595bdca1df7a423a3dc670.report.json"
			case "different_owner":
				local.TargetExecution.Targets[0].Owners[2].CodeSHA256 = strings.Repeat("a", 64)
				local.TargetExecution.ManifestSHA256 = VerificationProbeTargetManifestSHA256(local.TargetExecution)
			case "duplicate_invocation":
				local.ExecutionID = reviewed.ProbeExecution.ExecutionID
				local.TargetExecution.InvocationBindingSHA256 = VerificationProbeTargetInvocationSHA256(local)
			}
			ledger := func() VerificationProofLedger {
				return BuildVerificationProofLedger(next.Plan, next.Report, []VerificationProofArtifact{source})
			}
			before := ledger()
			wire := func() string {
				b, err := json.Marshal([]any{source.Plan, source.Report, next.Plan, next.Report})
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			original := wire()
			current := func(p, digest string) bool {
				return tc != "stale_source" && p == path && digest == sha
			}
			wantBind := false
			switch tc {
			case "selected", "changed_followup_report", "changed_source_report", "failed_rebind", "serialized",
				"changed_followup_declaration", "changed_source_declaration", "changed_inherited_declaration",
				"changed_target_paths", "detached_source_report":
				wantBind = true
			}
			bound := tc != "not_bound" && source.BindJoinedProbeExecution(next.Plan, next.Report, current)
			if bound != wantBind || wire() != original {
				t.Fatalf("bound=%v want=%v original payload changed=%v", bound, wantBind, wire() != original)
			}
			switch tc {
			case "changed_followup_report":
				next.Report.GeneratedAt = next.Report.GeneratedAt.Add(time.Second)
			case "changed_source_report":
				source.Report.GeneratedAt = source.Report.GeneratedAt.Add(time.Second)
			case "changed_followup_declaration":
				next.Plan.VerificationProbes[0].ChangedSymbolRefs = []string{"increment"}
			case "changed_source_declaration":
				source.Plan.VerificationProbes[0].Code += "\n# changed"
			case "changed_inherited_declaration":
				next.Plan.CumulativeVerificationScope.VerificationProbes[0].ChangedSymbolRefs = []string{"decrement"}
			case "changed_target_paths":
				next.Plan.TargetPaths = []string{"packages/widget/elsewhere.py"}
			case "detached_source_report":
				source.Report = nil
			case "failed_rebind":
				if source.BindJoinedProbeExecution(next.Plan, next.Report, func(string, string) bool { return false }) {
					t.Fatal("rebound on a different delivery")
				}
			case "serialized":
				data, err := json.Marshal(source)
				if err != nil {
					t.Fatal(err)
				}
				source = VerificationProofArtifact{}
				if err = json.Unmarshal(data, &source); err != nil {
					t.Fatal(err)
				}
			}
			original = wire()
			got := ledger()
			if wire() != original || got.State == VerificationProofLedgerVerified {
				t.Fatal("join rewrote history or upgraded the entire workflow")
			}
			joined, missing := map[string]int{}, map[string]int{}
			behaviorDebt := 0
			for _, row := range got.Obligations {
				if row.Kind == "behavior_contract" && row.ContractRef == "decrement_returns_value_minus_one" && row.Status == VerificationProofLedgerItemMissing {
					behaviorDebt++
				}
				if row.Kind == "changed_symbol" && row.Symbol == "path:"+path {
					if row.Status == VerificationProofLedgerItemCovered && row.ReasonCode == "python_changed_owners_joined" {
						joined[row.ReportPlanID]++
					}
					if row.Status == VerificationProofLedgerItemMissing {
						missing[row.ReportPlanID]++
					}
				}
			}
			if tc == "selected" {
				if len(joined) != 2 || joined[source.Plan.ID] != 1 || joined[next.Plan.ID] != 1 || len(missing) != 0 ||
					behaviorDebt == 0 || got.UncoveredCount != before.UncoveredCount-2 {
					t.Fatalf("joined=%v missing=%v behavior debt=%d uncovered=%d -> %d", joined, missing, behaviorDebt, before.UncoveredCount, got.UncoveredCount)
				}
				// Every other row, including the behavior debt and precise graph
				// identity, retains its independent authority.
				unrelated := func(l VerificationProofLedger) map[string]VerificationProofLedgerItem {
					items := map[string]VerificationProofLedgerItem{}
					for _, row := range l.Obligations {
						if row.Kind != "changed_symbol" || row.Symbol != "path:"+path {
							items[row.ID] = row
						}
					}
					return items
				}
				if !reflect.DeepEqual(unrelated(before), unrelated(got)) {
					t.Fatal("execution join changed unrelated proof obligations")
				}
			} else if len(joined) != 0 || len(missing) == 0 {
				t.Fatalf("invalid join: joined=%v missing=%v", joined, missing)
			}
		})
	}
}

func TestHMC466JoinedExecutionDoesNotPropagate(t *testing.T) {
	const path = "path:pkg/client.py"
	l := NormalizeVerificationProofLedger(VerificationProofLedger{Obligations: []VerificationProofLedgerItem{
		{Kind: "changed_symbol", Symbol: path, ReportPlanID: "selected", Status: VerificationProofLedgerItemCovered, ReasonCode: "python_changed_owners_joined"},
		{Kind: "changed_symbol", Symbol: path, ReportPlanID: "unrelated", Status: VerificationProofLedgerItemMissing, ReasonCode: "verification_probe_target_execution_unobserved"},
	}})
	if l.CoveredCount != 1 || l.UncoveredCount != 1 {
		t.Fatalf("a delivery-local file observation resolved an unrelated version: %+v", l.Obligations)
	}
}
