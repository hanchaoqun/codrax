package orchestrator

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tool/repomap"
	"github.com/hanchaoqun/codrax/internal/types"
	"github.com/hanchaoqun/codrax/internal/writeflow"
)

// Synthetic cumulative IDs cannot own probe receipts. After the real
// verify-only rerun, remove a redundant authoring request, never a finding,
// proof obligation or assertion. Compare exact controller-generated rows:
// another source, path, subject or diagnostic remains pending.
func (o *Orchestrator) remainingReviewCriteria(run *types.WriteWorkflowRun, plan *types.ChangePlan, report *types.ChangeReport, next *writeflow.WriteBatchPlan) []string {
	rows := next.SuccessCriteria
	if plan.PatchEffect == nil || plan.PatchReview == nil || plan.PatchReview.HardBlock ||
		plan.PatchReview.PlanID != plan.ID || plan.PatchReview.PatchEffectID != plan.PatchEffect.RecordID ||
		plan.PatchReview.DiffFingerprint != plan.PatchEffect.DiffFingerprint ||
		plan.ImpactAnalysis == nil || plan.ImpactAnalysis.PlanID != plan.ID ||
		plan.ImpactAnalysis.PatchEffectID != plan.PatchEffect.RecordID || len(plan.VerificationProbes) == 0 {
		return rows
	}
	scope := planSourceRepairPaths(plan, 0)
	if len(scope) == 0 || len(scope) > 4 || !slices.Equal(scope, next.ExpectedPaths) {
		return rows
	}
	candidates := reviewSymbolAliases(plan, scope, rows)
	if len(candidates) == 0 {
		return rows
	}
	owner := o.reviewSourceOwner(run, plan, report, "unverified")
	if owner == nil || owner.ID != plan.ID || !reflect.DeepEqual(owner.VerificationProbes, plan.VerificationProbes) ||
		!slices.Equal(scope, planSourceRepairPaths(owner, 0)) {
		return rows
	}
	// The search graph can predate the patch. Resolve names against the
	// checked-out delivery, never a similarly named pre-edit declaration.
	var entries []repomap.FileEntry
	for _, path := range scope {
		if !filepath.IsLocal(path) || filepath.Ext(path) != ".py" {
			return rows
		}
		full := filepath.Join(owner.WorktreePath, path)
		physical, err := filepath.EvalSymlinks(full)
		if err != nil || physical != full {
			return rows
		}
		info, err := os.Stat(full)
		if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
			return rows
		}
		entries = append(entries, repomap.FileEntry{AbsPath: full, RelPath: path, Language: repomap.LangPython, Size: info.Size()})
	}
	files := repomap.ParseFiles(entries, owner.WorktreePath)
	if len(files) != len(entries) {
		return rows
	}
	for _, file := range files {
		if file == nil || file.Hash == "" || file.ParseTier > 1 || len(file.Symbols) == 0 {
			return rows
		}
	}
	return slices.DeleteFunc(slices.Clone(rows), func(row string) bool {
		req := candidates[row]
		return req.name != "" && reviewSymbolExecuted(owner, report, files, req.name, req.probe)
	})
}

type reviewSymbolRequest struct{ name, probe string }

func reviewSymbolAliases(plan *types.ChangePlan, scope, rows []string) map[string]reviewSymbolRequest {
	// Declared symbol refs do not carry a path. Reconstruct only their
	// canonical aliases; precise graph obligations are separate evidence.
	candidates := map[string]reviewSymbolRequest{}
	for _, f := range plan.PatchReview.Findings {
		if f.Code != "changed_symbol_without_probe_coverage" || f.Relation != "symbol_ref" ||
			f.Category != types.PatchReviewCategorySemanticCoverage || f.ImpactKind != "changed_symbol" ||
			f.SubjectSymbol == "" || f.SubjectSymbol != f.EvidenceRef || f.Path != "" || f.RelatedPath != "" {
			continue
		}
		item := impactRepairQueueItemFromFinding(f)
		item.Paths = scope
		row := impactRepairSuccessCriteria([]impactRepairQueueItem{item})[0]
		if slices.Contains(rows, row) {
			candidates[row] = reviewSymbolRequest{name: f.SubjectSymbol}
		}
	}
	if plan.ImpactAnalysis == nil {
		return candidates
	}
	for _, t := range plan.ImpactAnalysis.VerificationTargets {
		if t.Kind != "changed_symbol" || t.Source != "verification_probe" || t.Path != "" || t.ProbeID == "" ||
			t.RelatedPath != "" || t.Symbol == "" || t.Symbol != t.EvidenceRef {
			continue
		}
		row := impactRepairSuccessCriteria([]impactRepairQueueItem{impactRepairQueueItemFromTarget(t)})[0]
		if slices.Contains(rows, row) {
			candidates[row] = reviewSymbolRequest{name: t.Symbol, probe: t.ProbeID}
		}
	}
	return candidates
}

// A previous cumulative check in the same workflow does not make another
// verify-only batch a cumulative one. Replay the controller's own ID mint
// against the roster at append time, including any suffix collisions.
func activeCumulativeReview(run *types.WriteWorkflowRun, active types.WriteWorkflowBatch) bool {
	const reason = "cumulative_actual_diff_review_followup_requested"
	if run == nil || run.ActiveBatchID != active.ID || workflowProgressReasonCount(run, "", reason) != 1 {
		return false
	}
	for _, event := range run.ProgressLedger {
		if event.ReasonCode != reason || event.BatchID == "" {
			continue
		}
		for i, batch := range run.Batches {
			if batch.ID == active.ID {
				before := *run
				before.Batches = run.Batches[:i]
				return active.ID == nextRepairBatchID(&before, event.BatchID, "cumulative-review")
			}
		}
	}
	return false
}

// Re-project missing, declared probe targets from this exact verification,
// never from the cumulative report ID or a previous run. Displaced rows may
// have exhausted every historical seat. Keep other diagnostic work intact.
func (o *Orchestrator) refillReviewTargets(run *types.WriteWorkflowRun, active types.WriteWorkflowBatch, plan *types.ChangePlan, report *types.ChangeReport, ledger types.VerificationProofLedger, rows []string) []string {
	if !activeCumulativeReview(run, active) ||
		len(plan.VerificationProbes) == 0 || plan.PatchReview == nil || plan.PatchReview.HardBlock ||
		plan.PatchEffect == nil || plan.PatchReview.PatchEffectID != plan.PatchEffect.RecordID ||
		plan.PatchReview.PlanID != plan.ID || plan.PatchReview.DiffFingerprint != plan.PatchEffect.DiffFingerprint {
		return rows
	}
	scope := planSourceRepairPaths(plan, 0)
	if len(scope) == 0 || len(scope) > 4 || !slices.Equal(scope, active.ExpectedPaths) {
		return rows
	}
	missing := map[string]bool{}
	for _, x := range ledger.Obligations {
		if x.Status == types.VerificationProofLedgerItemMissing && x.Kind == "changed_symbol" &&
			x.Source == "verification_probe" && x.Category == "probe_changed_symbol" &&
			x.ReportPlanID == plan.ID && x.ReasonCode == "verification_probe_target_execution_unobserved" &&
			x.Path == "" && x.RelatedPath == "" && x.Symbol != "" {
			missing[x.Symbol] = true
		}
	}
	if len(missing) == 0 {
		return rows
	}
	owner := o.reviewSourceOwner(run, plan, report, "unverified")
	if owner == nil || owner.ID != plan.ID || !sameReviewDeclarations(owner, plan) {
		return rows
	}
	declared := map[string]int{}
	for _, p := range owner.VerificationProbes {
		for _, ref := range p.ChangedSymbolRefs {
			declared[ref]++
		}
	}
	exact := map[string]string{}
	var order []string
	for _, item := range verificationConfidenceRepairQueueItems(plan, report) {
		if item.Kind != "changed_symbol" || item.EvidenceRef != "verification_probe:probe_changed_symbol" ||
			item.Code != "verification_probe_target_execution_unobserved" || !missing[item.Symbol] ||
			declared[item.Symbol] != 1 || exact[item.Symbol] != "" {
			continue
		}
		exact[item.Symbol] = impactRepairSuccessCriteria([]impactRepairQueueItem{item})[0]
		order = append(order, item.Symbol)
	}
	aliases := reviewSymbolAliases(plan, scope, rows)
	out := slices.Clone(rows)
	for i, row := range out {
		if canonical := exact[aliases[row].name]; canonical != "" {
			out[i] = canonical
		}
	}
	for _, symbol := range order {
		out = append(out, exact[symbol])
	}
	return out
}

// A file-level pass or another callable in the same file cannot close a
// named request. Require a unique declaration, unique referring probe and
// execution of the changed code owner with exactly that declaration span.
func reviewSymbolExecuted(owner *types.ChangePlan, report *types.ChangeReport, files []*repomap.FileInfo, name, probeID string) bool {
	var match repomap.Symbol
	var hash string
	for _, file := range files {
		for _, sym := range file.Symbols {
			if sym.Name == name {
				if match.Name != "" || sym.File != file.RelPath || sym.Kind != "function" && sym.Kind != "method" {
					return false
				}
				match, hash = sym, file.Hash
			}
		}
	}
	var probe types.VerificationProbe
	for _, p := range owner.VerificationProbes {
		if slices.Contains(p.ChangedSymbolRefs, name) {
			if probe.ID != "" || !slices.Contains(p.ChangedSymbolRefs, "path:"+match.File) {
				return false
			}
			probe = p
		}
	}
	if match.Name == "" || probe.ID == "" || probeID != "" && probeID != probe.ID ||
		!slices.Contains(types.ResolveVerificationProbeTargetExecution(owner, probe, report).Paths, match.File) {
		return false
	}
	// Repomap's hash is a cache prefix; require the full execution digest too.
	body, err := os.ReadFile(filepath.Join(owner.WorktreePath, match.File))
	if err != nil {
		return false
	}
	digest := sha256.Sum256(body)
	sha := hex.EncodeToString(digest[:])
	if hash == "" || !strings.HasPrefix(sha, hash) {
		return false
	}
	for _, cmd := range report.ExecutedCommands {
		if cmd.Runner != "verification_probe" || cmd.Framework != "python" || cmd.ProbeExecution == nil ||
			cmd.Outcome != types.ExecutedCommandOutcomeExecuted {
			continue
		}
		r := cmd.ProbeExecution.TargetExecution
		if r == nil || r.ProbeID != probe.ID || r.SourceCommitSHA != owner.AppliedCommitSHA {
			continue
		}
		for _, target := range r.Targets {
			if target.Path != match.File || target.SourceSHA256 != sha {
				continue
			}
			for _, fn := range target.Owners {
				if (fn.Kind == "function" || fn.Kind == "async_function") && fn.FirstLine == match.Line &&
					fn.LastLine == match.EndLine && len(fn.ExecutedLines) > 0 {
					return true
				}
			}
		}
	}
	return false
}
