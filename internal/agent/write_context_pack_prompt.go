package agent

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

func buildWriteContextPackPromptSection(ctx *types.AgentContext, consumer types.WriteContextConsumer, title string, limit int) string {
	if ctx == nil || ctx.Mutable == nil {
		return ""
	}
	pack := ctx.Mutable.WriteContextPack()
	if pack == nil {
		return ""
	}
	run := ctx.Mutable.WriteWorkflowRun()
	var proof *plannerProofPresentation
	if consumer == types.WriteConsumerPlanner {
		proof = currentPlannerProofPresentation(ctx, run)
	}
	if consumer == types.WriteConsumerController || consumer == types.WriteConsumerPlanner || consumer == types.WriteConsumerVerifier {
		// The controller already sees these exact specifications in its
		// uncapped task section. An older declaration in the retained pack
		// must not compete with the current generation or its receipt.
		var controllerCommands map[string]bool
		if consumer == types.WriteConsumerController && ctx.Mutable.WriteAnalysisIR() != nil {
			controllerCommands = make(map[string]bool)
			for _, c := range writeControllerContractGeneration(ctx).Contracts {
				if c.CommandObservation != nil && c.ID != "" {
					controllerCommands[c.ID] = true
				}
			}
		}
		// These observations have a separately bounded, plan-bound section.
		// Do not duplicate it or revive superseded/foreign observations in
		// the ordinary top-N view. The stored pack remains unchanged.
		filtered := *pack
		filtered.Items = nil
		for _, item := range pack.Items {
			if item.Kind == "behavior_contract" && controllerCommands[item.SourceID] {
				continue
			}
			if item.Kind == "verification_probe_execution_observation" ||
				(item.Kind == "verification_failure_observation" && consumer != types.WriteConsumerVerifier) {
				continue
			}
			if proof != nil && item.Kind == "success_criterion" && item.BatchID == proof.batch.ID {
				if proof.ownsCriterion(item.Text) {
					continue
				}
				item.Text = proof.criterion(item.Text)
			}
			filtered.Items = append(filtered.Items, item)
		}
		pack = &filtered
	}
	batchID, sliceID := activeWriteContextScope(ctx)
	view := pack.ViewForScope(consumer, limit, batchID, sliceID)
	if len(view.Items) == 0 {
		return ""
	}
	if strings.TrimSpace(title) == "" {
		title = "Priority write context pack"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n\n", title)
	b.WriteString("Prioritized typed handoff for this write batch. Treat it as planning and verification context only; hard gates still read ChangePlan, ChangeReport, approval records, and other typed artifacts directly.\n")
	if note := writeContextPackConsumerGuidance(view, proof != nil); note != "" {
		b.WriteString(note)
		b.WriteByte('\n')
	}
	if run != nil {
		if batch := currentWriteBatch(run); batch != nil {
			fmt.Fprintf(&b, "- batch_id: %s\n- durable_batch_goal: %s\n", batch.ID, batch.Goal)
		} else {
			b.WriteString("- active_batch_unavailable: historical pack identity does not select a current batch.\n")
		}
		if pack.BatchID != "" {
			fmt.Fprintf(&b, "- source_pack_batch_id: %s\n", pack.BatchID)
		}
	} else {
		if pack.BatchID != "" {
			fmt.Fprintf(&b, "- batch_id: %s\n", pack.BatchID)
		}
		if consumer != types.WriteConsumerController && pack.Goal != "" {
			fmt.Fprintf(&b, "- goal: %s\n", pack.Goal)
		}
	}
	if consumer == types.WriteConsumerController {
		b.WriteString("- authority_boundary: context-pack artifact summaries are evidence for the durable batch, not proof of remaining work; use typed batch status, verification results, and explicit outstanding obligations to choose append versus finish.\n")
	}
	b.WriteString("- items:\n")
	for _, item := range view.Items {
		source := item.SourceStage
		if item.SourceID != "" {
			if source != "" {
				source += "/" + item.SourceID
			} else {
				source = item.SourceID
			}
		}
		label := fmt.Sprintf("%s %s", item.Priority, item.Kind)
		if source != "" {
			label += " [" + source + "]"
		}
		fmt.Fprintf(&b, "  - %s: %s\n", label, item.Text)
	}
	if view.DroppedItems > 0 {
		fmt.Fprintf(&b, "  - ... +%d more context item(s)\n", view.DroppedItems)
	}
	return strings.TrimSpace(b.String())
}

func activeWriteContextScope(ctx *types.AgentContext) (string, string) {
	if ctx == nil || ctx.Mutable == nil {
		return "", ""
	}
	run := ctx.Mutable.WriteWorkflowRun()
	if run == nil {
		return "", ""
	}
	batchID := strings.TrimSpace(run.ActiveBatchID)
	if batchID == "" {
		return "", ""
	}
	for _, batch := range run.Batches {
		if strings.TrimSpace(batch.ID) != batchID {
			continue
		}
		return batchID, strings.TrimSpace(batch.ActiveSliceID)
	}
	return batchID, ""
}

func writeContextPackConsumerGuidance(view types.WriteContextView, proofOnly bool) string {
	switch view.Consumer {
	case types.WriteConsumerPlanner:
		hasCoverageItem := false
		for _, item := range view.Items {
			if item.Priority != types.WriteContextP0 && item.Priority != types.WriteContextP1 {
				continue
			}
			switch item.Kind {
			case "constraint", "risk_note", "scope_anchor", "localization_anchor", "source_localization_review", "source_localization_missing_path", "target_file", "evidence_ref", "invariant", "success_criterion":
				hasCoverageItem = true
			}
			if hasCoverageItem {
				break
			}
		}
		if !hasCoverageItem {
			return ""
		}
		if proofOnly {
			return "Planner coverage guidance (soft): keep P0 constraints and P1 scope/target/evidence items visible. Use the allowed plan shapes in Verification proof materialization for fresh execution; carry other uncovered surfaces as explicit uncertainty. Typed validation and approval still apply."
		}
		return "Planner coverage guidance (soft): keep P0 constraints and P1 scope/target/evidence items visible while choosing the bounded ChangePlan. The plan may modify only the smallest correct subset, but any unmodified production surface named by those typed rows should still be covered by verification_probes/test_surface or carried forward as an explicit uncertainty. Do not turn this guidance into a hard gate; validation, approval, and verifier verdicts remain typed-artifact decisions."
	default:
		return ""
	}
}
