package orchestrator

import (
	"slices"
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
	aliases := map[string]map[string]string{}
	origins := map[terminalCoverageTarget][]string{}
	var targets []terminalCoverageTarget
	var behavior, symbols, files []string
	for _, row := range ledger.Obligations {
		if !verificationProofLedgerObligationNeedsFollowup(row.Status) {
			continue
		}
		owner := row.PlanID
		if owner == "" {
			owner = row.ReportPlanID
		}
		if row.Kind == "changed_symbol" || row.Kind == "changed_file" {
			target, ok := missingCoverageTarget(row, owner, plans[owner])
			if !ok {
				continue
			}
			if target.symbol == "" {
				if _, checked := aliases[owner]; !checked {
					aliases[owner] = terminalDeliveryPaths(plans[owner], plans)
				}
				if source := aliases[owner][target.path]; source != "" {
					target.owner = source
				}
			}
			if origins[target] == nil {
				targets = append(targets, target)
			}
			if !slices.Contains(origins[target], owner) {
				origins[target] = append(origins[target], owner)
			}
			continue
		}
		if row.Kind != "behavior_contract" || row.ContractRef == "" {
			continue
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
			behavior = append(behavior, label)
		}
	}
	for _, target := range targets {
		label := target.label(zh)
		if target.symbol != "" {
			symbols = append(symbols, label)
			continue
		}
		if ids := origins[target]; len(ids) > 1 {
			source := "follow-up checks"
			if zh {
				source = "多项追加验证"
			}
			if slices.Contains(ids, target.owner) {
				source = "original and follow-up checks"
				if zh {
					source = "原验证与追加验证"
				}
			}
			label = source + " · " + label
		}
		files = append(files, label)
	}
	return boundedTerminalDebt(zh, behavior, symbols, files)
}

// Presentation only: two selected plans may describe the same outstanding
// path. Require the unique retained delivery to match the original applied
// plan, including every patch field, not just its commit, pathname or ID.
// Group before budgeting; never transfer evidence or mutate ledger rows.
func terminalDeliveryPaths(p *types.ChangePlan, plans map[string]*types.ChangePlan) map[string]string {
	if p == nil || p.Status != types.PlanStatusApplied || len(p.Changes) != 0 || p.WorktreePath == "" {
		return nil
	}
	d, ok := types.ResolveVerificationDelivery(p)
	if !ok || d.SourcePlanID == p.ID {
		return nil
	}
	source := plans[d.SourcePlanID]
	original, ok := verificationSourcePlanDelivery(source)
	if !ok || source.WorktreePath != p.WorktreePath || !original.Equal(d) {
		return nil
	}
	paths := map[string]string{}
	for _, f := range d.PatchEffect.Files {
		if slices.Contains(source.AppliedPaths, f.Path) && slices.Contains(p.TargetPaths, f.Path) {
			paths[f.Path] = source.ID
		}
	}
	return paths
}

// Keep the six-row budget across all lanes, reserving one row per outstanding
// kind. Never let several copies of a finding crowd out another kind of debt.
func boundedTerminalDebt(zh bool, groups ...[]string) string {
	total, reserve := 0, 0
	for _, group := range groups {
		total += len(group)
		if len(group) != 0 {
			reserve++
		}
	}
	if total == 0 {
		return ""
	}
	var lines []string
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		reserve--
		for _, label := range group {
			if len(lines) >= 6-reserve {
				break
			}
			if rs := []rune(label); len(rs) > 200 {
				label = string(rs[:200]) + "…"
			}
			lines = append(lines, "    "+strconv.Quote(label))
		}
	}
	heading := "Still unverified (requirements, not results; plan summaries are not evidence)"
	if zh {
		heading = "尚未证实的要求（不是实测结论，计划摘要不作证据）"
	}
	if total > len(lines) {
		lines = append(lines, "    … +"+strconv.Itoa(total-len(lines)))
	}
	return "\n" + heading + "\n\n" + strings.Join(lines, "\n") + "\n"
}

// Preserve the exact identity until after deduplication. A graph finding and
// a patch review may point to the same declaration, but a targeted execution
// receipt and file-level verification answer different questions.
type terminalCoverageTarget struct {
	owner, path, line, symbol string
	execution                 bool
}

func missingCoverageTarget(row types.VerificationProofLedgerItem, owner string, plan *types.ChangePlan) (terminalCoverageTarget, bool) {
	t := terminalCoverageTarget{owner: owner, path: row.Path, symbol: row.Symbol}
	if owner == "" || plan == nil || plan.ID != owner {
		return t, false
	}
	if row.Kind == "changed_symbol" {
		if path, ok := strings.CutPrefix(t.symbol, "path:"); ok {
			if path == "" || t.path != "" && t.path != path {
				return t, false
			}
			t.path, t.symbol = path, ""
		} else if t.symbol == "" {
			return t, false
		}
		t.execution = row.ReasonCode == "verification_probe_target_execution_unobserved"
	} else if t.path == "" || t.symbol != "" {
		return t, false
	}
	if t.path != "" {
		if !slices.Contains(plan.AppliedPaths, t.path) && !slices.Contains(types.ChangePlanVerificationTargetPaths(plan, nil), t.path) {
			return t, false
		}
		if line, ok := strings.CutPrefix(row.EvidenceRef, t.path+":"); ok && t.symbol != "" {
			if n, err := strconv.Atoi(line); err == nil && n > 0 && strconv.Itoa(n) == line {
				t.line = ":" + line
			}
		}
	}
	return t, true
}

func (t terminalCoverageTarget) label(zh bool) string {
	if t.symbol == "" {
		if zh {
			if t.execution {
				return "文件内变更代码的执行覆盖：" + t.path
			}
			return "变更文件的验证覆盖：" + t.path
		}
		if t.execution {
			return "Execution coverage of changed code in file: " + t.path
		}
		return "Verification coverage of changed file: " + t.path
	}
	// Decode only canonical repomap IDs; named probe refs are already labels.
	name := t.symbol
	if parts := strings.Split(name, "::"); len(parts) == 5 && parts[0] != "" && parts[3] != "" {
		if n, err := strconv.Atoi(parts[4]); err == nil && n >= 0 && strconv.Itoa(n) == parts[4] {
			name = parts[3]
			if parts[2] != "" {
				name = parts[2] + "." + name
			}
			if t.path == "" && parts[1] != "" {
				name = parts[1] + "." + name
			}
			if t.line == "" {
				name += "/" + parts[4]
			}
		}
	}
	if t.path != "" {
		name = t.path + t.line + " · " + name
	}
	if zh {
		if t.execution {
			return "变更符号的执行覆盖：" + name
		}
		return "变更符号的验证覆盖：" + name
	}
	if t.execution {
		return "Execution coverage of changed symbol: " + name
	}
	return "Verification coverage of changed symbol: " + name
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
