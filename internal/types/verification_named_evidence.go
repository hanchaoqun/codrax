package types

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/reportartifact/identity"
)

// Named execution discharges only a specific declaration in the selected
// plan. It is neither a whole-path capability nor a behavior observation.
const namedExecution = "python_named_function_executed"

type namedExecutionHit struct {
	path    string
	probe   VerificationProbe
	command ExecutedCommand
}

func uniqueProbeByID(list []VerificationProbe, id string) (VerificationProbe, bool) {
	var found VerificationProbe
	for _, p := range list {
		if strings.TrimSpace(p.ID) != id {
			continue
		}
		if found.ID != "" || p.ID != id || id == "" {
			return VerificationProbe{}, false
		}
		found = p
	}
	return found, found.ID != ""
}

// InheritedVerificationProbe checks the raw declarations before the runner's
// first-ID-wins projection. A local declaration always shadows inherited work.
// Compare wire forms because empty optional slices disappear on persistence.
func InheritedVerificationProbe(plan, owner *ChangePlan, probe VerificationProbe) (VerificationProbe, bool) {
	var none VerificationProbe
	if plan == nil || owner == nil || plan.CumulativeVerificationScope == nil ||
		slices.ContainsFunc(plan.VerificationProbes, func(p VerificationProbe) bool { return strings.TrimSpace(p.ID) == probe.ID }) {
		return none, false
	}
	want, err := json.Marshal(probe)
	if err != nil {
		return none, false
	}
	match := func(list []VerificationProbe) (VerificationProbe, bool) {
		p, ok := uniqueProbeByID(list, probe.ID)
		if !ok {
			return none, false
		}
		got, err := json.Marshal(p)
		return p, err == nil && bytes.Equal(got, want)
	}
	if _, ok := match(plan.CumulativeVerificationScope.VerificationProbes); !ok {
		return none, false
	}
	return match(owner.VerificationProbes)
}

func passedNamedReport(plan *ChangePlan, report *ChangeReport) bool {
	return plan != nil && report != nil && report.PlanID == plan.ID && plan.Status == PlanStatusApplied &&
		report.Passed && report.Channel == ChangeReportChannelPostApplyVerify && report.NormalizeVerificationStatus() == VerificationStatusPassed
}

// Only unique, explicitly named module functions can use this join. The
// complete target roster must be valid, even when only one owner ran.
func localNamedHits(plan *ChangePlan, report *ChangeReport) map[string]namedExecutionHit {
	if !passedNamedReport(plan, report) || len(plan.VerificationProbes) == 0 {
		return nil
	}
	d, ok := ResolveVerificationDelivery(plan)
	if !ok || !d.Valid() || plan.WorktreePath == "" {
		return nil
	}
	paths := PythonProbeManifestPaths(plan.TargetPaths)
	if len(paths) == 0 {
		return nil
	}
	hits := map[string]namedExecutionHit{}
	counts := map[string]int{}
	for _, p := range ChangePlanVerificationProbes(plan) {
		for _, ref := range p.ChangedSymbolRefs {
			counts[ref]++
		}
	}
	for _, p := range plan.VerificationProbes {
		if _, unique := uniqueProbeByID(plan.VerificationProbes, p.ID); !unique || !VerificationProbeLanguageIsPython(p.Language) {
			continue
		}
		r := resolveProbeTargets(plan, p, report)
		if r.targetCount != len(paths) || !slices.Equal(paths, r.mappedPaths) || len(r.namedHits) == 0 {
			continue
		}
		cmd, ok := uniqueNamedCommand(report, p.ID)
		if !ok || cmd.ReviewedProbeReportID != "" || cmd.ProbeExecution.TargetExecution.SourceCommitSHA != d.AppliedCommitSHA {
			continue
		}
		for _, name := range p.ChangedSymbolRefs {
			path := r.namedHits[name]
			if counts[name] == 1 && path != "" && slices.Contains(p.ChangedSymbolRefs, "path:"+path) {
				hits[name] = namedExecutionHit{path, p, cmd}
			}
		}
	}
	return hits
}

func uniqueNamedCommand(report *ChangeReport, id string) (ExecutedCommand, bool) {
	var cmd ExecutedCommand
	n := 0
	for _, r := range report.TestResults {
		if r.Suite == "verification_probe/python" && r.AssertionID == id {
			if !r.Passed {
				return cmd, false
			}
			n++
		}
	}
	if n != 1 {
		return cmd, false
	}
	for _, c := range report.ExecutedCommands {
		if !currentCallerProbe(c) {
			continue
		}
		if x := c.ProbeExecution.TargetExecution; x != nil && x.ProbeID == id {
			if cmd.ProbeExecution != nil {
				return cmd, false
			}
			cmd = c
		}
	}
	return cmd, cmd.ProbeExecution != nil
}

// NamedProbeFunctionExecuted joins one exact live declaration to a local
// observation. No inferred alias, inherited execution or adjacent span.
func NamedProbeFunctionExecuted(p *ChangePlan, r *ChangeReport, path, hash, name string, first, last int) bool {
	hit, ok := localNamedHits(p, r)[name]
	if !ok || hit.path != path {
		return false
	}
	for _, t := range hit.command.ProbeExecution.TargetExecution.Targets {
		if t.Path != path || t.SourceSHA256 != hash {
			continue
		}
		for _, owner := range t.Owners {
			if owner.ModuleFunction == name && owner.FirstLine == first && owner.LastLine == last {
				return true
			}
		}
	}
	return false
}

// Inherited reports never speak for themselves: the original selected
// execution, not a report filename or a repeated name, is the authority.
func reviewedNamedHits(a, source VerificationProofArtifact, orig map[string]namedExecutionHit) map[string]namedExecutionHit {
	if len(orig) == 0 || !passedNamedReport(a.Plan, a.Report) || !IsPersistedProofProbeOnlyPlan(a.Plan) ||
		a.Plan.WorktreePath != source.Plan.WorktreePath {
		return nil
	}
	d, ok := ResolveVerificationDelivery(a.Plan)
	parent, valid := VerificationDeliverySnapshotFromAppliedPlan(source.Plan)
	if !ok || !valid || !d.Equal(parent) || !slices.Equal(PythonProbeManifestPaths(a.Plan.TargetPaths), PythonProbeManifestPaths(source.Plan.TargetPaths)) {
		return nil
	}
	hits := map[string]namedExecutionHit{}
	originalID, _, err := identity.Snapshot(source.Plan.ID, source.Report)
	if err != nil {
		return nil
	}
	for name, hit := range orig {
		declared := 0
		for _, p := range ChangePlanVerificationProbes(a.Plan) {
			for _, s := range p.ChangedSymbolRefs {
				if s == name {
					declared++
				}
			}
		}
		if _, inherited := InheritedVerificationProbe(a.Plan, source.Plan, hit.probe); declared != 1 || !inherited {
			continue
		}
		if reviewedCommandMatches(a.Report, hit.probe.ID, originalID, hit.command) {
			hits[name] = hit
		}
	}
	return hits
}

func reviewedCommandMatches(report *ChangeReport, id, originalID string, original ExecutedCommand) bool {
	cmd, ok := uniqueNamedCommand(report, id)
	if !ok || originalID == "" || cmd.ReviewedProbeReportID != originalID {
		return false
	}
	cmd.ReviewedProbeReportID = ""
	return reflect.DeepEqual(cmd, original)
}

// Resolve the execution rows in place on the derived ledger only. Never
// publish a global bare-symbol witness, or reinterpret a path as a method.
func (l *VerificationProofLedger) resolveNamedExecutions(artifacts []VerificationProofArtifact) {
	byID := map[string]VerificationProofArtifact{}
	local := map[string]map[string]namedExecutionHit{}
	for _, a := range artifacts {
		if a.Plan == nil || a.Report == nil {
			continue
		}
		byID[a.Plan.ID] = a
		local[a.Plan.ID] = localNamedHits(a.Plan, a.Report)
	}
	for id, a := range byID {
		hits := local[id]
		if IsPersistedProofProbeOnlyPlan(a.Plan) {
			d, ok := ResolveVerificationDelivery(a.Plan)
			if !ok {
				continue
			}
			for name, hit := range reviewedNamedHits(a, byID[d.SourcePlanID], local[d.SourcePlanID]) {
				if hits == nil {
					hits = make(map[string]namedExecutionHit)
				}
				hits[name] = hit
			}
		}
		if len(hits) == 0 {
			continue
		}
		for i := range l.Obligations {
			row := &l.Obligations[i]
			hit, ok := hits[row.Symbol]
			if !ok || row.Kind != "changed_symbol" || row.Path != "" || row.RelatedPath != "" || row.ContractRef != "" {
				continue
			}
			if row.Source == "verification_probe" && row.ReportPlanID == id && row.Category == "probe_changed_symbol" &&
				row.Status == VerificationProofLedgerItemMissing && row.ReasonCode == "verification_probe_target_execution_unobserved" {
				row.Status, row.ReasonCode = VerificationProofLedgerItemCovered, namedExecution
				row.Detail = "Executed the changed function on " + hit.path + "; not a file or assertion witness."
			}
			if row.PlanID != id || row.Status != VerificationProofLedgerItemUnverified || row.EvidenceRef != row.Symbol || !ownedAlias(a.Plan, row.Symbol, hit.probe.ID) {
				continue
			}
			if (row.Source == "verification_probe" && row.Detail == hit.probe.ID && row.ReasonCode == "unverified") ||
				(row.Source == "patch_review" && row.ReasonCode == "changed_symbol_without_probe_coverage" && row.Category == string(PatchReviewCategorySemanticCoverage)) {
				row.Status, row.ReasonCode = VerificationProofLedgerItemCovered, namedExecution
			}
		}
	}
}

func ownedAlias(p *ChangePlan, name, probe string) bool {
	a := p.ImpactAnalysis
	d, ok := ResolveVerificationDelivery(p)
	if !ok || a == nil || a.PlanID != p.ID || (p.ID == d.SourcePlanID || a.PatchEffectID != "") && a.PatchEffectID != d.PatchEffect.RecordID {
		return false
	}
	n := 0
	for _, t := range a.VerificationTargets {
		if t.Kind != "changed_symbol" || t.Symbol != name || t.Path != "" {
			continue
		}
		if t.Source != "verification_probe" || t.ProbeID != probe || t.RelatedPath != "" || t.ContractRef != "" || t.Strength != "declared" || t.EvidenceRef != name || t.CoverageStatus != "unverified" {
			return false
		}
		n++
	}
	if r := p.PatchReview; r != nil {
		if r.HardBlock || r.Status == "failed" || r.PlanID != p.ID || r.PatchEffectID != d.PatchEffect.RecordID || r.DiffFingerprint != d.PatchEffect.DiffFingerprint {
			return false
		}
		seen := false
		for _, f := range r.Findings {
			if f.ImpactKind != "changed_symbol" || f.SubjectSymbol != name || f.Path != "" {
				continue
			}
			if seen || f.Relation != "symbol_ref" || f.Strength != "declared" || f.EvidenceRef != name || f.RelatedPath != "" || f.CoverageStatus != PatchReviewCoverageUnverified {
				return false
			}
			seen = true
		}
	}
	return n == 1
}
