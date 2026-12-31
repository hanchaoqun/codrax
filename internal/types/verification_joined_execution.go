package types

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/reportartifact/identity"
)

const joinedExecution = "python_changed_owners_joined"

// Ephemeral authority, never deserialized from either report. A join proves
// execution only. It cannot add a process, a return value, or an assertion.
type joinedProbeExecution struct {
	originalID, followID string
	paths                map[string]bool
	binding              string
	probes               map[string]string
	reviewed             map[string]string
	names                map[string]map[string]string
}

// Impact and review are projected on copies after binding. Keep only
// execution inputs here, including raw declarations before ID deduplication.
func executionInputs(source, follow *ChangePlan) string {
	var inputs []any
	for _, plan := range []*ChangePlan{source, follow} {
		d, ok := ResolveVerificationDelivery(plan)
		if !ok {
			return ""
		}
		inputs = append(inputs, plan.ID, plan.WorktreePath, d, plan.TargetPaths, plan.VerificationProbes)
		if scope := plan.CumulativeVerificationScope; scope != nil {
			inputs = append(inputs, scope.VerificationProbes)
		}
	}
	b, err := json.Marshal(inputs)
	if err != nil {
		return ""
	}
	return string(b)
}

type observedOwners struct {
	roster           VerificationProbeTargetExecutionTarget
	seen             map[string]bool
	inherited, fresh bool
}

func (j *joinedProbeExecution) covers(id string, rec VerificationConfidenceRecord) bool {
	if j.names[id] == nil || rec.Source != "verification_probe" || rec.Category != "probe_changed_symbol" || rec.Status != "missing" || len(rec.ContractRefs) != 0 || len(rec.ChangedSymbolRefs) == 0 {
		return false
	}
	for _, ref := range rec.ChangedSymbolRefs {
		if !j.paths[ref] && !j.paths["path:"+j.names[id][ref]] {
			return false
		}
	}
	return true
}

func (o *observedOwners) observe(t VerificationProbeTargetExecutionTarget) bool {
	if o.seen == nil {
		o.roster = t
		o.seen = make(map[string]bool)
	}
	if t.SourceSHA256 != o.roster.SourceSHA256 || len(t.Owners) != len(o.roster.Owners) {
		return false
	}
	for i, v := range t.Owners {
		def := o.roster.Owners[i]
		if v.CodeSHA256 != def.CodeSHA256 || v.Kind != def.Kind || v.ModuleFunction != def.ModuleFunction || v.FirstLine != def.FirstLine || v.LastLine != def.LastLine || !slices.Equal(v.ChangedLines, def.ChangedLines) {
			return false
		}
		// A module can own blank lines between definitions. For functions
		// additionally require an executed changed line in this exact code object.
		if v.Kind == "function" || v.Kind == "async_function" {
			if !slices.ContainsFunc(v.ExecutedLines, func(n int) bool { return slices.Contains(v.ChangedLines, n) }) {
				continue
			}
		}
		if len(v.ExecutedLines) > 0 {
			o.seen[v.CodeSHA256] = true
		}
	}
	return true
}

func (a *VerificationProofArtifact) BindJoinedProbeExecution(p *ChangePlan, r *ChangeReport, current func(path, sha string) bool) bool {
	a.joined = nil
	if !passedNamedReport(a.Plan, a.Report) || !passedNamedReport(p, r) || !IsPersistedProofProbeOnlyPlan(p) || current == nil || a.Plan.WorktreePath == "" || a.Plan.WorktreePath != p.WorktreePath {
		return false
	}
	d, ok := ResolveVerificationDelivery(p)
	parent, valid := VerificationDeliverySnapshotFromAppliedPlan(a.Plan)
	paths := PythonProbeManifestPaths(p.TargetPaths)
	if !ok || !valid || !d.Equal(parent) || len(paths) == 0 || !slices.Equal(paths, PythonProbeManifestPaths(a.Plan.TargetPaths)) {
		return false
	}
	j := &joinedProbeExecution{paths: map[string]bool{}}
	var err error
	if j.originalID, _, err = identity.Snapshot(a.Plan.ID, a.Report); err != nil {
		return false
	}
	if j.followID, _, err = identity.Snapshot(p.ID, r); err != nil {
		return false
	}
	owners := map[string]*observedOwners{}
	processes := map[string]bool{}
	inherited, fresh := 0, 0

	for _, probe := range ChangePlanVerificationProbes(p) {
		if !VerificationProbeLanguageIsPython(probe.Language) {
			continue
		}
		plan, report := p, r
		_, old := InheritedVerificationProbe(p, a.Plan, probe)
		if old {
			plan, report = a.Plan, a.Report
			inherited++
		} else {
			fresh++
		}
		if _, unique := uniqueProbeByID(plan.VerificationProbes, probe.ID); !unique {
			return false
		}
		cmd, ok := uniqueNamedCommand(report, probe.ID)
		if !ok || cmd.ReviewedProbeReportID != "" || old && !reviewedCommandMatches(r, probe.ID, j.originalID, cmd) {
			return false
		}
		resolution := resolveProbeTargets(plan, probe, report)
		x := cmd.ProbeExecution.TargetExecution
		if resolution.executionID == "" || processes[resolution.executionID] || resolution.targetCount != len(paths) || !slices.Equal(paths, resolution.mappedPaths) || x.SourceCommitSHA != d.AppliedCommitSHA {
			return false
		}
		processes[resolution.executionID] = true
		for _, t := range x.Targets {
			if !slices.Contains(probe.ChangedSymbolRefs, "path:"+t.Path) {
				continue
			}
			if owners[t.Path] == nil {
				owners[t.Path] = &observedOwners{}
			}
			if old {
				owners[t.Path].inherited = true
			} else {
				owners[t.Path].fresh = true
			}
			if !owners[t.Path].observe(t) {
				return false
			}
		}
	}
	if inherited == 0 || fresh == 0 {
		return false
	}
	for path, o := range owners {
		if o.inherited && o.fresh && len(o.seen) == len(o.roster.Owners) && current(path, o.roster.SourceSHA256) {
			j.paths["path:"+path] = true
		}
	}
	if len(j.paths) == 0 {
		return false
	}
	j.binding = executionInputs(a.Plan, p)
	if j.binding == "" {
		return false
	}
	j.names = map[string]map[string]string{a.Plan.ID: {}, p.ID: {}}
	original := localNamedHits(a.Plan, a.Report)
	for name, h := range original {
		j.names[a.Plan.ID][name] = h.path
	}
	j.probes = map[string]string{}
	for name, h := range localNamedHits(p, r) {
		j.names[p.ID][name] = h.path
		j.probes[name] = h.probe.ID
	}
	j.reviewed = map[string]string{}
	for name, h := range reviewedNamedHits(VerificationProofArtifact{Plan: p, Report: r}, *a, original) {
		j.reviewed[name] = h.path
		j.names[p.ID][name] = h.path
		j.probes[name] = h.probe.ID
	}
	a.joined = j
	return true
}

// JoinedSourceFunction authorizes an original declaration only when that
// exact probe was reviewed AND this specific file's owner roster closed.
func (a VerificationProofArtifact) JoinedSourceFunction(path, name string) bool {
	return a.joined != nil && path != "" && a.joined.paths["path:"+path] && a.joined.reviewed[name] == path
}

// JoinedExecutionPlan is the transient view for the controller's impact
// signal. Its inputs are the same selected artifacts as the final ledger.
func JoinedExecutionPlan(plan *ChangePlan, report *ChangeReport, artifacts []VerificationProofArtifact) (*ChangePlan, bool) {
	j := selectedJoinedExecution(plan, report, verificationProofUniqueArtifacts(plan, report, artifacts))
	return j.profilePlan(plan), j != nil
}

// Use the same alias checks as the obligation ledger when computing the
// aggregate profile. Never discard the impact reason as a whole.
func (j *joinedProbeExecution) profilePlan(p *ChangePlan) *ChangePlan {
	if j == nil || p == nil || p.ImpactAnalysis == nil {
		return p
	}
	a := *p.ImpactAnalysis
	a.VerificationTargets = slices.Clone(a.VerificationTargets)
	for i, t := range a.VerificationTargets {
		if t.Kind == "changed_symbol" && t.Path == "" && t.ProbeID != "" && j.probes[t.Symbol] == t.ProbeID && j.paths["path:"+j.names[p.ID][t.Symbol]] && ownedAlias(p, t.Symbol, t.ProbeID) {
			a.VerificationTargets[i].CoverageStatus = "verified"
		}
	}
	next := *p
	next.ImpactAnalysis = &a
	return &next
}

func selectedJoinedExecution(p *ChangePlan, r *ChangeReport, arts []VerificationProofArtifact) *joinedProbeExecution {
	if !passedNamedReport(p, r) || !IsPersistedProofProbeOnlyPlan(p) {
		return nil
	}
	d, ok := ResolveVerificationDelivery(p)
	if !ok {
		return nil
	}
	for _, a := range arts {
		j := a.joined
		if j == nil || !passedNamedReport(a.Plan, a.Report) || a.Plan.ID != d.SourcePlanID {
			continue
		}
		parent, ok := VerificationDeliverySnapshotFromAppliedPlan(a.Plan)
		if !ok || !d.Equal(parent) || a.Plan.WorktreePath != p.WorktreePath {
			return nil
		}
		first, _, err := identity.Snapshot(a.Plan.ID, a.Report)
		last, _, err2 := identity.Snapshot(p.ID, r)
		if err == nil && err2 == nil && j.originalID == first && j.followID == last && j.binding == executionInputs(a.Plan, p) {
			return j
		}
	}
	return nil
}

func (l *VerificationProofLedger) resolveJoinedExecution(j *joinedProbeExecution, ids ...string) {
	if j == nil {
		return
	}
	for i := range l.Obligations {
		x := &l.Obligations[i]
		if x.Kind == "changed_symbol" && x.Status == VerificationProofLedgerItemMissing && x.Source == "verification_probe" && x.Category == "probe_changed_symbol" && x.ReasonCode == "verification_probe_target_execution_unobserved" && x.PlanID == "" && x.Path == "" && x.RelatedPath == "" && x.ContractRef == "" && slices.Contains(ids, x.ReportPlanID) && j.paths[x.Symbol] {
			x.Status, x.ReasonCode = VerificationProofLedgerItemCovered, joinedExecution
			x.Detail = "Selected probes jointly executed changed code owners in " + strings.TrimPrefix(x.Symbol, "path:") + "; no behavior inferred."
		}
	}
}
