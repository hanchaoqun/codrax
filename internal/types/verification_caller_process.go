package types

// CallerProcessCount can disprove "once", never prove a return, an
// assertion, or even a successful test. Negative counts mean unknown.
// A value-only row also survives workflow cloning and interrupted planning.
type CallerProcessCount struct {
	Delivery     string `json:"delivery"`
	InvocationID string `json:"invocation_id"`
	Target       string `json:"target"`
	Count        int    `json:"count"`
	Digest       string `json:"digest"`
}

func (r CallerProcessCount) digest() string {
	r.Digest = ""
	return commandDigest(r)
}

// The target observer has already checked the source files, mapping, nonce
// and process exit. Bind even a lost hook to the attempted delivery; never
// reconstruct a zero from an absent function or an incomplete observation.
func CallerProcessCounts(plan *ChangePlan, id string, observation *VerificationProbeTargetExecutionReceipt) []CallerProcessCount {
	if plan == nil || plan.WriteAnalysisIR == nil {
		return nil
	}
	requested, _ := RequestedCallerObservations(plan.WriteAnalysisIR.Request)
	if len(requested) == 0 {
		return nil
	}
	d, ok := ResolveVerificationDelivery(plan)
	if !ok || !d.Valid() {
		return nil
	}
	digest := commandDigest(d)
	var rows []CallerProcessCount
	for _, c := range requested {
		row := CallerProcessCount{Delivery: digest, InvocationID: id, Target: c.Target, Count: -1}
		if observation != nil && observation.Status == "complete" && observation.PlanID == plan.ID &&
			observation.SourcePlanID == d.SourcePlanID && observation.SourceCommitSHA == d.AppliedCommitSHA &&
			observation.PatchEffectID == d.PatchEffect.RecordID && observation.DiffFingerprint == d.PatchEffect.DiffFingerprint &&
			observation.ManifestSHA256 == VerificationProbeTargetManifestSHA256(observation) {
			matches := 0
			for _, target := range observation.Targets {
				if !target.MappingComplete || target.Path != c.Path {
					continue
				}
				for _, owner := range target.Owners {
					if caller := owner.Caller; owner.Kind == "function" && caller != nil && caller.Target == c.Target {
						matches++
						row.Count = caller.Count
					}
				}
			}
			if matches != 1 {
				row.Count = -1
			}
		}
		row.Digest = row.digest()
		rows = append(rows, row)
	}
	return rows
}

func tallyAdditionalCalls(d VerificationDeliverySnapshot, calls map[string]*callerTally, rows []CallerProcessCount, nativeID string) {
	if len(rows) == 0 && nativeID == "" {
		return
	}
	digest := commandDigest(d)
	for target, t := range calls {
		found := false
		for _, row := range rows {
			if row.Digest == "" || row.Digest != row.digest() || nativeID != "" && (row.InvocationID != nativeID || row.Delivery != digest) {
				t.conflict = true
				continue
			}
			if row.Delivery != digest || row.Target != target {
				continue
			}
			found = true
			t.record(VerificationCallerReceipt{Target: target, Count: row.Count}, row.InvocationID, row.Digest, false)
		}
		if nativeID != "" && !found {
			// Older reports identify the process, but did not observe it.
			// This cannot erase calls attested by independent processes.
			t.missingCount = true
		}
	}
}

// The source lives for one controller planning scope only. Capture just
// the retained delivery and observation selectors, never the draft or its
// probe/test declarations. Callers cannot install this as a verification.
func (m *MutableState) SetPlannerCallerSource(plan *ChangePlan) {
	var source *ChangePlan
	if plan != nil && plan.WriteAnalysisIR != nil {
		if selected, _ := RequestedCallerObservations(plan.WriteAnalysisIR.Request); len(selected) > 0 {
			if d, ok := ResolveVerificationDelivery(plan); ok && d.Valid() {
				source = &ChangePlan{ID: d.SourcePlanID, AppliedCommitSHA: d.AppliedCommitSHA, PatchEffect: d.PatchEffect,
					WorktreePath: plan.WorktreePath, TargetPaths: append([]string(nil), plan.TargetPaths...),
					WriteAnalysisIR: &WriteAnalysisIR{Request: WriteRequestModel{RawRequest: plan.WriteAnalysisIR.Request.RawRequest,
						Constraints: append([]WriteConstraint(nil), plan.WriteAnalysisIR.Request.Constraints...)}}}
			}
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.plannerCallerSource = source
}

func (m *MutableState) PlannerCallerSource() *ChangePlan {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.plannerCallerSource
}
