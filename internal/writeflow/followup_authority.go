package writeflow

import (
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

const (
	proofRequested  = "verification_proof_followup_requested"
	probeRequested  = "verification_proof_probe_plan_requested"
	impactRequested = "impact_obligation_followup_requested"
)

// The controller decision ledger also contains model-supplied reason codes.
// Only scheduler progress can issue a follow-up. Old ledgers did not store
// either field; don't apply that compatibility path to partially typed events.
func schedulerRequest(e types.WriteWorkflowProgress, reason string) bool {
	if strings.TrimSpace(e.ReasonCode) != reason {
		return false
	}
	if e.Stage == "" && e.Status == "" {
		return e.FollowupBatchID == ""
	}
	return e.Stage == string(types.StageWriteController) && e.Status == "progress"
}

// ControllerRequestedFollowup is run-wide for one-shot suppression only.
// Never use it to assign evidence, proof scope or plan identity.
func ControllerRequestedFollowup(run *types.WriteWorkflowRun, reason string) bool {
	if run != nil {
		for _, e := range run.ProgressLedger {
			if schedulerRequest(e, reason) {
				return true
			}
		}
	}
	return false
}

// For the same kind of request, prefer the addressed generation exclusively.
// A legacy unaddressed receipt cannot rescue a mismatched modern target.
func requestedFrom(run *types.WriteWorkflowRun, batch types.WriteWorkflowBatch, reason string) (string, bool) {
	id := strings.TrimSpace(batch.ID)
	if id == "" {
		return "", false
	}
	var source string
	var bound, found, conflict bool
	for _, e := range run.ProgressLedger {
		if !schedulerRequest(e, reason) {
			continue
		}
		target := strings.TrimSpace(e.FollowupBatchID)
		if target != "" && !bound {
			bound, found, conflict = true, false, false
		}
		if bound && target != id {
			continue
		}
		owner := strings.TrimSpace(e.BatchID)
		if (bound && (owner == "" || owner == id)) || len(batch.DependsOn) > 0 && (len(batch.DependsOn) != 1 || strings.TrimSpace(batch.DependsOn[0]) != owner) {
			continue
		}
		if found && owner != source {
			conflict = true
		}
		found, source = true, owner
	}
	return source, found && !conflict
}

// ProofFollowupSource returns the batch that requested the proof, not a
// verdict. A probe after a verification-only review is a separate issued hop;
// the second request names the review, not the original applied batch.
func ProofFollowupSource(run *types.WriteWorkflowRun, batch types.WriteWorkflowBatch) (string, bool) {
	if run == nil || !isControllerProofPurpose(batch.Purpose) {
		return "", false
	}
	if len(batch.DependsOn) == 1 {
		parentID := strings.TrimSpace(batch.DependsOn[0])
		var review *types.WriteWorkflowBatch
		for i := range run.Batches {
			if strings.TrimSpace(run.Batches[i].ID) != parentID {
				continue
			}
			if review != nil {
				return "", false
			}
			review = &run.Batches[i]
		}
		if review != nil && review.ExecutionMode == types.WriteWorkflowBatchExecutionVerifyOnly {
			if !isControllerProofPurpose(review.Purpose) || parentID == strings.TrimSpace(batch.ID) {
				return "", false
			}
			if _, ok := requestedFrom(run, batch, probeRequested); !ok {
				return "", false
			}
			return requestedFrom(run, *review, proofRequested)
		}
	}
	return requestedFrom(run, batch, proofRequested)
}

// AddressedProofSource requires a controller-issued target at every hop.
// Legacy receipts remain useful for accounting but cannot bind an execution
// restriction to a particular new draft. Use the same conflict and ownership
// rules as proof review, including the optional verify-only parent.
func AddressedProofSource(run *types.WriteWorkflowRun, batch types.WriteWorkflowBatch) (string, bool) {
	if run == nil || !isControllerProofPurpose(batch.Purpose) {
		return "", false
	}
	view := types.WriteWorkflowRun{Batches: run.Batches}
	for _, e := range run.ProgressLedger {
		if strings.TrimSpace(e.FollowupBatchID) != "" {
			view.ProgressLedger = append(view.ProgressLedger, e)
		}
	}
	return ProofFollowupSource(&view, batch)
}

// Keep the historical, conservative write restriction even when a receipt
// is incomplete or addressed elsewhere. This predicate can only lock fields.
func FollowupMetadataProtected(run *types.WriteWorkflowRun, batch types.WriteWorkflowBatch) bool {
	if run == nil {
		return false
	}
	reason := proofRequested
	if strings.TrimSpace(batch.Purpose) == "impact_obligation_followup" {
		reason = impactRequested
	} else if !isControllerProofPurpose(batch.Purpose) {
		return false
	}
	for _, e := range run.ProgressLedger {
		if strings.TrimSpace(e.ReasonCode) == reason {
			return true
		}
	}
	return false
}

func isControllerProofPurpose(purpose string) bool {
	switch strings.TrimSpace(purpose) {
	case "verification_proof_followup", "impact_and_verification_proof_followup":
		return true
	}
	return false
}
