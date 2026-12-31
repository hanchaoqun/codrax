package orchestrator

import (
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// The decision and this disclosure consume the same selected attempts.
// A plan summary is not a verdict. Collapse missing confidence, review and
// impact rows to their obligation, never by matching expected prose.
func (o *Orchestrator) terminalMissingContracts(run *types.WriteWorkflowRun, zh bool) string {
	if run == nil || run.Completion == nil || run.Completion.Verdict != types.WriteWorkflowCompletionUnverified {
		return ""
	}
	mu := o.busCtx.Mutable
	p, r := mu.ChangePlan(), mu.ChangeReport()
	current := mu.WriteWorkflowRun()
	if current == nil || current.RunID != run.RunID || p == nil || r == nil || r.PlanID != p.ID || r.Channel != types.ChangeReportChannelPostApplyVerify {
		return ""
	}
	batch := workflowReportOwningBatch(run, p.ID)
	if batch == nil {
		return ""
	}
	status := activeBatchLatestVerifyStatus(run, batch.ID)
	if changePlanIsReadOnlyProof(p) {
		if owner, _ := o.terminalSourceReport(run, *batch, p, r, status); owner == nil {
			return ""
		}
	} else if !o.selectedReviewReport(*batch, p.ID, status, r) {
		return ""
	}
	artifacts := o.writeFinalReportProofArtifacts(run, p, r)
	ledger := types.BuildVerificationProofLedgerWithCallers(p, r, artifacts, o.callerHistory(run, p))
	plans := map[string]*types.ChangePlan{p.ID: p}
	for _, a := range artifacts {
		if a.Plan != nil && a.Plan.ID != p.ID {
			plans[a.Plan.ID] = a.Plan
		}
	}
	return renderMissingContracts(ledger, plans, zh)
}

func renderMissingContracts(ledger types.VerificationProofLedger, plans map[string]*types.ChangePlan, zh bool) string {
	seen := map[string]bool{}
	var lines []string
	for _, row := range ledger.Obligations {
		if row.Kind != "behavior_contract" || row.ContractRef == "" || !verificationProofLedgerObligationNeedsFollowup(row.Status) {
			continue
		}
		owner := row.PlanID
		if owner == "" {
			owner = row.ReportPlanID
		}
		for _, c := range types.ChangePlanVerificationBehaviorContracts(plans[owner]) {
			if c.ID != row.ContractRef || !c.Required || types.IsPlanningOnlyWriteBehaviorContract(c) || c.Polarity == types.WriteBehaviorPolarityObserved {
				continue
			}
			label := missingContractLabel(c, zh)
			if pair := c.IndependentFunctions; pair != nil {
				relation := "independent definitions"
				if zh {
					relation = "两个函数的实现彼此独立"
				}
				label = c.Subject + " · " + pair.First + " / " + pair.Second + " · " + relation
			}
			if label == "" {
				continue
			}
			key := c.ID + "\x00" + label
			if seen[key] {
				continue
			}
			seen[key] = true
			if len(lines) < 6 {
				if rs := []rune(label); len(rs) > 200 {
					label = string(rs[:200]) + "…"
				}
				lines = append(lines, "    "+strconv.Quote(label))
			}
		}
	}
	if len(lines) == 0 {
		return ""
	}
	heading := "Still unverified (requirements, not results; plan summaries are not evidence)"
	if zh {
		heading = "尚未证实的要求（不是实测结论，计划摘要不作证据）"
	}
	if len(seen) > len(lines) {
		lines = append(lines, "    … +"+strconv.Itoa(len(seen)-len(lines)))
	}
	return "\n" + heading + "\n\n" + strings.Join(lines, "\n") + "\n"
}

func missingContractLabel(c types.WriteBehaviorContract, zh bool) string {
	subject := c.Subject
	if cmd := c.CommandObservation; cmd != nil {
		channel := cmd.Channel
		if zh {
			switch channel {
			case types.WriteCommandStdout:
				channel = "命令标准输出"
			case types.WriteCommandExitCode:
				channel = "命令退出码"
			}
		}
		subject = channel + " · " + subject
		if c.Operator == types.WriteBehaviorOpSatisfies && c.Expected == "" {
			if zh {
				return subject + "（仅需实测结果）"
			}
			return subject + " (report only)"
		}
	}
	op := string(c.Operator)
	if zh {
		if v, ok := map[string]string{"satisfies": "应满足", "equals": "等于", "not_equals": "不等于", "contains": "包含", "not_contains": "不包含", "exists": "存在", "not_exists": "不存在", "raises": "抛出", "not_raises": "不抛出", "returns": "返回"}[op]; ok {
			op = v
		}
	}
	if c.Polarity == types.WriteBehaviorPolarityForbidden {
		if zh {
			subject = "禁止：" + subject
		} else {
			subject = "Forbidden: " + subject
		}
	}
	label := strings.TrimSpace(subject + " " + op)
	if c.Expected == "" {
		return label
	}
	return label + " · " + c.Expected
}
