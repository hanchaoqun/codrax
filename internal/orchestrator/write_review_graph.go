package orchestrator

import (
	"fmt"
	"slices"

	"github.com/hanchaoqun/codrax/internal/tool/repomap"
	repotypes "github.com/hanchaoqun/codrax/internal/tool/repomap/types"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A patch-hunk request is not a name alias or a provisional file request.
// Retire only its exact dispatch row when the current review already covers
// both producers and the delivered function's changed code actually ran.
// This never grants assertion, project-test or command evidence.
func executedGraphRequests(plan, owner *types.ChangePlan, report *types.ChangeReport, ledger types.VerificationProofLedger, rows []string, covered, missing map[string]bool) map[string]bool {
	review, impact := plan.PatchReview, plan.ImpactAnalysis
	if review == nil || impact == nil || impact.PlanID != plan.ID || impact.PatchEffectID != plan.PatchEffect.RecordID {
		return nil
	}
	done := map[string]bool{}
	// Parse and validate a delivered file only once even when several
	// changed declarations in it have independent review criteria.
	files := map[string]*repomap.FileInfo{}
	targets := map[string]*types.VerificationProbeTargetExecutionTarget{}
	for _, f := range review.Findings {
		ref := "path:" + f.Path
		if !covered[ref] || missing[ref] || f.Code != "changed_symbol_without_probe_coverage" ||
			f.Category != types.PatchReviewCategorySemanticCoverage || f.ImpactKind != "changed_symbol" ||
			f.Relation != "patch_hunk" || f.Strength != "precise" || f.RelatedPath != "" || f.SubjectSymbol == "" {
			continue
		}
		row := impactRepairSuccessCriteria([]impactRepairQueueItem{impactRepairQueueItemFromFinding(f)})[0]
		if !slices.Contains(rows, row) || !reviewGraphCovered(f, impact, ledger) {
			continue
		}
		if _, seen := files[f.Path]; !seen {
			files[f.Path], targets[f.Path] = reviewExecutionFile(owner, report, f.Path)
		}
		if target := targets[f.Path]; target != nil && exactReviewFunctionRan(f, files[f.Path], target) {
			done[row] = true
		}
	}
	return done
}

func reviewExecutionFile(owner *types.ChangePlan, report *types.ChangeReport, path string) (*repomap.FileInfo, *types.VerificationProbeTargetExecutionTarget) {
	entry, ok := reviewSourceEntry(owner, path)
	if !ok {
		return nil, nil
	}
	parsed := repomap.ParseFiles([]repomap.FileEntry{entry}, owner.WorktreePath)
	if len(parsed) != 1 || parsed[0] == nil || parsed[0].RelPath != path || parsed[0].Hash == "" || parsed[0].ParseTier > 1 {
		return nil, nil
	}
	return parsed[0], reviewExecutedTarget(owner, report, "path:"+path, path, "", parsed[0].Hash)
}

func reviewGraphCovered(f types.PatchReviewFinding, impact *types.ImpactAnalysisResult, ledger types.VerificationProofLedger) bool {
	precise := 0
	for _, t := range impact.VerificationTargets {
		if t.Kind == f.ImpactKind && t.Path == f.Path && t.Symbol == f.SubjectSymbol && t.EvidenceRef == f.EvidenceRef &&
			t.Source == "impact_engine" && t.Strength == "precise" && t.RelatedPath == "" && t.ContractRef == "" && t.ProbeID == "" {
			precise++
		}
	}
	if precise != 1 {
		return false
	}
	var patch, graph int
	for _, x := range ledger.Obligations {
		if x.Kind != f.ImpactKind || x.PlanID != impact.PlanID || x.Path != f.Path || x.RelatedPath != "" ||
			x.Symbol != f.SubjectSymbol || x.EvidenceRef != f.EvidenceRef || x.ContractRef != "" {
			continue
		}
		if x.Status != types.VerificationProofLedgerItemCovered {
			return false
		}
		if x.Source == "patch_review" && x.ReasonCode == f.Code && x.Category == string(f.Category) {
			patch++
		}
		if x.Source == "impact_engine" && x.ReasonCode == "verified" {
			graph++
		}
	}
	return patch == 1 && graph == 1
}

func exactReviewFunctionRan(f types.PatchReviewFinding, file *repomap.FileInfo, target *types.VerificationProbeTargetExecutionTarget) bool {
	return executedReviewFunction(f, file, target) != nil
}

func declaredReviewFunction(f types.PatchReviewFinding, file *repomap.FileInfo) *repomap.Symbol {
	var match *repomap.Symbol
	for i := range file.Symbols {
		sym := &file.Symbols[i]
		if string(repotypes.DeriveSymbolID(file, sym)) != f.SubjectSymbol {
			continue
		}
		if match != nil || sym.File != f.Path || (sym.Kind != "function" && sym.Kind != "method") {
			return nil
		}
		match = sym
	}
	if match == nil || f.EvidenceRef != fmt.Sprintf("%s:%d", f.Path, match.Line) {
		return nil
	}
	return match
}

func executedReviewFunction(f types.PatchReviewFinding, file *repomap.FileInfo, target *types.VerificationProbeTargetExecutionTarget) *repomap.Symbol {
	match := declaredReviewFunction(f, file)
	if match == nil {
		return nil
	}
	var fn *types.VerificationProbeTargetExecutionOwner
	for i := range target.Owners {
		o := &target.Owners[i]
		if o.FirstLine == match.Line && o.LastLine == match.EndLine {
			if fn != nil || (o.Kind != "function" && o.Kind != "async_function") {
				return nil
			}
			fn = o
		}
	}
	if fn != nil {
		for _, line := range fn.ExecutedLines {
			if slices.Contains(fn.ChangedLines, line) {
				return match
			}
		}
	}
	return nil
}
