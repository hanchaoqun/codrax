package orchestrator

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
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
	if owner == nil || owner.ID != plan.ID || !sameReviewProbes(owner.VerificationProbes, plan.VerificationProbes) ||
		!slices.Equal(scope, planSourceRepairPaths(owner, 0)) {
		return rows
	}
	// The search graph can predate the patch. Resolve names against the
	// checked-out delivery, never a similarly named pre-edit declaration.
	var entries []repomap.FileEntry
	for _, path := range scope {
		entry, ok := reviewSourceEntry(owner, path)
		if !ok {
			return rows
		}
		entries = append(entries, entry)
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
		len(plan.VerificationProbes) == 0 || plan.PatchEffect == nil {
		return rows
	}
	if r := plan.PatchReview; r != nil && (r.HardBlock || r.PatchEffectID != plan.PatchEffect.RecordID ||
		r.PlanID != plan.ID || r.DiffFingerprint != plan.PatchEffect.DiffFingerprint) {
		return rows
	}
	scope := planSourceRepairPaths(plan, 0)
	if len(scope) == 0 || len(scope) > 4 || !slices.Equal(scope, active.ExpectedPaths) {
		return rows
	}
	missing, covered := reviewExecutionRefs(plan.ID, scope, ledger)
	if len(missing) == 0 && len(covered) == 0 {
		return rows
	}
	owner := o.reviewSourceOwner(run, plan, report, "unverified")
	if owner == nil || owner.ID != plan.ID || !sameReviewDeclarations(owner, plan) {
		return rows
	}
	paths := o.originalReviewPaths(run, owner, scope)
	// A synthetic review may have no equivalent source PatchReview. Never
	// infer graph coverage from the provisional file request alone.
	if len(covered) > 0 {
		executed := executedGraphRequests(plan, owner, report, ledger, rows, covered, missing)
		rows = slices.DeleteFunc(slices.Clone(rows), func(row string) bool {
			if executed[row] {
				return true
			}
			ref := paths[row]
			return covered[ref] && !missing[ref] &&
				reviewExecutedTarget(owner, report, ref, strings.TrimPrefix(ref, "path:"), "", "") != nil
		})
	}
	if plan.PatchReview == nil || len(missing) == 0 {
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
	pathRows := map[string]bool{}
	for _, item := range verificationConfidenceRepairQueueItems(plan, report) {
		if item.Kind != "changed_symbol" || item.EvidenceRef != "verification_probe:probe_changed_symbol" ||
			item.Code != "verification_probe_target_execution_unobserved" || !missing[item.Symbol] ||
			declared[item.Symbol] != 1 || exact[item.Symbol] != "" {
			continue
		}
		exact[item.Symbol] = impactRepairSuccessCriteria([]impactRepairQueueItem{item})[0]
		order = append(order, item.Symbol)
		if path, ok := strings.CutPrefix(item.Symbol, "path:"); ok && slices.Contains(scope, path) && !covered[item.Symbol] {
			pathRows[exact[item.Symbol]] = true
		}
	}
	aliases := reviewSymbolAliases(plan, scope, rows)
	// Only the current verdict supplies the replacement criterion.
	if len(pathRows) > 0 {
		for row, prior := range paths {
			if exact[prior] != "" && !covered[prior] {
				aliases[row] = reviewSymbolRequest{name: prior}
			}
		}
	}
	out := slices.Clone(rows)
	for i, row := range out {
		if canonical := exact[aliases[row].name]; canonical != "" {
			out[i] = canonical
		}
	}
	for _, symbol := range order {
		if !slices.Contains(out, exact[symbol]) {
			out = append(out, exact[symbol])
		}
	}
	// Reserve one seat for current execution work only if every exact
	// missing path would fall outside the deduplicated planning preview.
	if len(out) > reviewSeatLimit && len(pathRows) > 0 {
		out = dedupTrimControllerStrings(out)
		reserveReviewPath(out, pathRows, plan, ledger)
	}
	return out
}

func reserveReviewPath(out []string, pathRows map[string]bool, plan *types.ChangePlan, ledger types.VerificationProofLedger) {
	i := slices.IndexFunc(out, func(row string) bool { return pathRows[row] })
	if i < reviewSeatLimit {
		return
	}
	// Preserve a sole assertion route when reserving the execution seat.
	// Match complete controller rows against the current ledger, not contract
	// names or prose. Unknown rows keep the prior positional policy.
	type route struct{ code, evidence string }
	routes := map[string]route{}
	for _, item := range repairItemsForLedger(plan, ledger) {
		if item.Kind == "behavior_contract" && item.ContractRef != "" && item.EvidenceRef != "" &&
			item.CoverageStatus == impactCoverageUnverified {
			row := impactRepairSuccessCriteria([]impactRepairQueueItem{item})[0]
			routes[row] = route{item.Code, item.EvidenceRef}
		}
	}
	const last = reviewSeatLimit - 1
	displace := last
	if _, known := routes[out[last]]; known {
		seen := map[route]bool{}
		for j, row := range out[:reviewSeatLimit] {
			if r, ok := routes[row]; ok {
				if seen[r] {
					displace = j
				}
				seen[r] = true
			}
		}
	}
	// Stable within both the preview and the deferred work. No obligation
	// is removed from the ledger or the completed review.
	deferred, path := out[displace], out[i]
	copy(out[displace:last], out[displace+1:reviewSeatLimit])
	copy(out[reviewSeatLimit+1:i+1], out[reviewSeatLimit:i])
	out[last], out[reviewSeatLimit] = path, deferred
}

func reviewExecutionRefs(planID string, scope []string, ledger types.VerificationProofLedger) (missing, covered map[string]bool) {
	missing, covered = map[string]bool{}, map[string]bool{}
	for _, x := range ledger.Obligations {
		if x.Kind != "changed_symbol" || x.Source != "verification_probe" || x.Category != "probe_changed_symbol" ||
			x.ReportPlanID != planID || x.Path != "" || x.RelatedPath != "" || x.Symbol == "" {
			continue
		}
		if x.Status == types.VerificationProofLedgerItemMissing && x.ReasonCode == "verification_probe_target_execution_unobserved" {
			missing[x.Symbol] = true
		}
		if x.Status == types.VerificationProofLedgerItemCovered && x.ReasonCode == "verification_probe_changed_symbol_coupled" {
			if path, ok := strings.CutPrefix(x.Symbol, "path:"); ok && slices.Contains(scope, path) {
				covered[x.Symbol] = true
			}
		}
	}
	return missing, covered
}

// Only the selected source attempt identifies the original rows. A synthetic
// plan loses execution authority for a hit, but retains a genuine miss.
// Neither historical result can satisfy the current check.
func (o *Orchestrator) originalReviewPaths(run *types.WriteWorkflowRun, owner *types.ChangePlan, scope []string) map[string]string {
	source := workflowReportOwningBatch(run, owner.ID)
	if source == nil || source.ID == "" || source.ID == run.ActiveBatchID ||
		workflowProgressReasonCount(run, source.ID, "cumulative_actual_diff_review_followup_requested") != 1 {
		return nil
	}
	attempt, ok := selectedWorkflowReportAttempt(run, owner.ID)
	if !ok || attempt.Kind != "verify" || attempt.Status != "passed" || !isExactReportRef(attempt.ReportID) || attempt.ReportID != source.VerifyRef {
		return nil
	}
	first, _ := o.loadWorkflowAttemptReport(attempt)
	if first == nil || !first.Passed || first.PlanID != owner.ID || !o.selectedReviewReport(*source, owner.ID, "passed", first) {
		return nil
	}
	// Replay the exact producer row (including its ledger ID) separately
	// from the authoritative source verdict.
	missing, covered := reviewExecutionRefs(owner.ID, scope, types.BuildVerificationProofLedger(owner, first, nil))
	view := &types.ChangePlan{
		ID: "plan-cumulative-" + sanitizeWorkflowArtifactID(run.RunID), TargetPaths: scope,
		VerificationProbes: types.ChangePlanVerificationProbes(owner),
	}
	refs := map[string]string{}
	for _, item := range verificationProofLedgerRepairQueueItems(view, first) {
		path, ok := strings.CutPrefix(item.Symbol, "path:")
		if !ok || !slices.Contains(scope, path) || item.Kind != "changed_symbol" ||
			item.EvidenceRef != "verification_probe:probe_changed_symbol" {
			continue
		}
		switch item.Code {
		case "python_target_execution_unobserved":
			if reviewExecutedTarget(owner, first, item.Symbol, path, "", "") == nil {
				continue
			}
		case "verification_probe_target_execution_unobserved":
			if !missing[item.Symbol] || covered[item.Symbol] {
				continue
			}
		default:
			continue
		}
		refs[impactRepairSuccessCriteria([]impactRepairQueueItem{item})[0]] = item.Symbol
	}
	return refs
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
	if match.Name == "" || hash == "" {
		return false
	}
	target := reviewExecutedTarget(owner, report, name, match.File, probeID, hash)
	if target == nil {
		return false
	}
	for _, fn := range target.Owners {
		if (fn.Kind == "function" || fn.Kind == "async_function") && fn.FirstLine == match.Line &&
			fn.LastLine == match.EndLine && len(fn.ExecutedLines) > 0 {
			return true
		}
	}
	return false
}

func reviewSourceEntry(owner *types.ChangePlan, path string) (repomap.FileEntry, bool) {
	if !filepath.IsLocal(path) || filepath.Ext(path) != ".py" {
		return repomap.FileEntry{}, false
	}
	full := filepath.Join(owner.WorktreePath, path)
	if physical, err := filepath.EvalSymlinks(full); err != nil || physical != full {
		return repomap.FileEntry{}, false
	}
	info, err := os.Stat(full)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
		return repomap.FileEntry{}, false
	}
	return repomap.FileEntry{AbsPath: full, RelPath: path, Language: repomap.LangPython, Size: info.Size()}, true
}

// Repomap supplies a cache prefix, not the full digest in the execution
// receipt. Read from the same validated delivery for both proof scopes.
func reviewSourceDigest(owner *types.ChangePlan, path, prefix string) string {
	entry, ok := reviewSourceEntry(owner, path)
	if !ok {
		return ""
	}
	body, err := os.ReadFile(entry.AbsPath)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(body)
	sha := hex.EncodeToString(digest[:])
	if !strings.HasPrefix(sha, prefix) {
		return ""
	}
	return sha
}

func reviewExecutedTarget(owner *types.ChangePlan, report *types.ChangeReport, ref, path, probeID, hash string) *types.VerificationProbeTargetExecutionTarget {
	delivery, ok := types.ResolveVerificationDelivery(owner)
	if !ok || delivery.AppliedCommitSHA == "" {
		return nil
	}
	var probe types.VerificationProbe
	for _, p := range owner.VerificationProbes {
		for _, declared := range p.ChangedSymbolRefs {
			if declared == ref {
				if probe.ID != "" || p.ID == "" || !slices.Contains(p.ChangedSymbolRefs, "path:"+path) {
					return nil
				}
				probe = p
			}
		}
	}
	if probe.ID == "" || probeID != "" && probeID != probe.ID ||
		!slices.Contains(types.ResolveVerificationProbeTargetExecution(owner, probe, report).Paths, path) {
		return nil
	}
	sha := reviewSourceDigest(owner, path, hash)
	if sha == "" {
		return nil
	}
	for _, cmd := range report.ExecutedCommands {
		if cmd.Runner != "verification_probe" || cmd.Framework != "python" || cmd.ProbeExecution == nil ||
			cmd.Outcome != types.ExecutedCommandOutcomeExecuted {
			continue
		}
		r := cmd.ProbeExecution.TargetExecution
		if r == nil || r.ProbeID != probe.ID || r.SourceCommitSHA != delivery.AppliedCommitSHA {
			continue
		}
		for i, target := range r.Targets {
			if target.Path == path && target.SourceSHA256 == sha {
				return &r.Targets[i]
			}
		}
	}
	return nil
}
