package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

type proofCallerKey struct{}

const callerBudgetConsumed = "caller_observation_already_consumed"

// Independent suite results stay visible, but cannot turn a blocked call
// into a passed assertion. Never replace a real suite failure or interruption.
func retainCallerBudgetGap(r *types.ChangeReport) {
	if !r.Passed {
		return
	}
	for _, cmd := range r.ExecutedCommands {
		if cmd.Runner == "verification_probe" && cmd.Outcome == types.ExecutedCommandOutcomeProbeConfigError && cmd.ReasonCode == callerBudgetConsumed {
			r.Passed = false
			r.FailureKind = types.FailureKindVerificationIncomplete
			r.FailureReasonCode = callerBudgetConsumed
			r.FailureSummary = "A repeated direct call was not run. Independent test results do not verify the missing assertion."
			return
		}
	}
}

type proofCallerBudget struct {
	runID, batchID string
	source         *types.ChangePlan
	history        types.VerificationCallerHistory
}

// WithProofCallerBudget carries a deny-only view for one controller turn.
// It cannot authorize a review, grant assertion credit or survive a replan.
func WithProofCallerBudget(ctx context.Context, runID, batchID string, source *types.ChangePlan, history types.VerificationCallerHistory) context.Context {
	return context.WithValue(ctx, proofCallerKey{}, proofCallerBudget{runID, batchID, source, history})
}

// SpentProofCallers projects only the consumed selectors for authoring and
// dispatch. No command output or proof-bearing receipt enters the prompt.
func SpentProofCallers(ctx *types.BusContext) []types.CallerObservation {
	if ctx == nil || ctx.Mutable == nil {
		return nil
	}
	b, ok := ctx.Context().Value(proofCallerKey{}).(proofCallerBudget)
	if !ok || b.source == nil {
		return nil
	}
	run := ctx.Mutable.WriteWorkflowRun()
	if run == nil || run.RunID != b.runID || run.ActiveBatchID != b.batchID || b.source.WorktreePath != ctx.RepoRoot {
		return nil
	}
	// A planner dry run can consume the call between authoring and admission.
	b.history.Planner = run.PlannerCallerCounts
	return types.SpentCallerObservations(b.source, b.history)
}

func rejectSpentCaller(ctx *types.BusContext, toolName string, probes []types.VerificationProbe) *types.ToolResult {
	for i, p := range probes {
		if detail := spentCallerConflict(ctx, p); detail != "" {
			pack := planRepairPackFromReason(toolName, callerBudgetConsumed, detail, []string{fmt.Sprintf("$.verification_probes[%d]", i)}, nil)
			pack.RetryInstruction = "Keep other probes. Remove the repeated call, not the required assertion. If a claim needs another call, leave that claim outstanding; do not change source or tests."
			res := rejectPlanToolResult(toolName, toolName+" rejected: "+detail, pack)
			return &res
		}
	}
	return nil
}

// Resolve only an explicit, unshadowed import and a direct call in an
// unconditional statement. A path ref, comment, string or definition is not
// a call. Parsing imports no product code and cannot prove that a call ran.
func spentCallerConflict(ctx *types.BusContext, p types.VerificationProbe) string {
	b, ok := ctx.Context().Value(proofCallerKey{}).(proofCallerBudget)
	if !ok || ctx.Mutable == nil {
		return ""
	}
	if lang, _ := normalizeVerificationProbeLanguage(p.Language); lang != "python" {
		return ""
	}
	spent := SpentProofCallers(ctx)
	if len(spent) == 0 {
		return ""
	}
	wd, _, err := resolveVerificationProbeWorkingDir(ctx.RepoRoot, p.WorkingDir, "python")
	if err != nil {
		return ""
	}
	var candidates []string
	for _, c := range spent {
		rel, err := filepath.Rel(wd, filepath.Join(ctx.RepoRoot, filepath.FromSlash(c.Path)))
		if err != nil || strings.HasPrefix(filepath.ToSlash(rel), "../") || strings.Contains(strings.TrimSuffix(rel, ".py"), ".") {
			continue
		}
		mod := strings.TrimSuffix(filepath.ToSlash(rel), ".py")
		mod = strings.TrimSuffix(mod, "/__init__")
		candidates = append(candidates, strings.ReplaceAll(mod, "/", ".")+"."+c.Symbol)
	}
	if len(candidates) == 0 {
		return ""
	}
	input, _ := json.Marshal([]any{p.Code, candidates})
	deadline, cancel := context.WithTimeout(ctx.Context(), verificationProbeSyntaxTimeout)
	defer cancel()
	cmd := exec.CommandContext(deadline, pythonSyntaxCheckInterpreter(ctx), "-I", "-B", "-S", "-c", directProbeCalls)
	cmd.Stdin = bytes.NewReader(input)
	var out bytes.Buffer
	cmd.Stdout = &out
	if r := SupervisedRun(deadline, cmd, SupervisedRunOptions{}); r.Err != nil {
		return ""
	}
	var target string
	if json.Unmarshal(out.Bytes(), &target) != nil || target == "" {
		return ""
	}
	d, valid := types.ResolveVerificationDelivery(b.source)
	if !valid {
		return ""
	}
	if _, err := verificationDeliveryPhysicalCommit(ctx, ctx.RepoRoot, d, true); err != nil {
		return "The verified worktree has changed; recheck the current delivery before requesting another call."
	}
	return fmt.Sprintf("Probe %q would repeat %s on this delivery. A call has already been measured; a missing assertion is not a missing measurement. Keep only independent checks.", p.ID, target)
}

const directProbeCalls = `
import ast, json, sys
source, targets = json.load(sys.stdin)
names = {}

def resolve(node):
    if isinstance(node, ast.Name):
        return names.get(node.id)
    if isinstance(node, ast.Attribute):
        base = resolve(node.value)
        if base:
            return base + '.' + node.attr

def inspect(node):
    if isinstance(node, ast.Call):
        name = resolve(node.func)
        if name in targets:
            print(json.dumps(name))
            sys.exit(0)
        for arg in node.args:
            inspect(arg)
        for kw in node.keywords:
            inspect(kw.value)
    elif isinstance(node, ast.Compare):
        inspect(node.left)
        inspect(node.comparators[0])
    elif isinstance(node, ast.BinOp):
        inspect(node.left)
        inspect(node.right)
    elif isinstance(node, ast.UnaryOp):
        inspect(node.operand)

for stmt in ast.parse(source).body:
    if isinstance(stmt, ast.ImportFrom) and not stmt.level:
        for a in stmt.names:
            if a.name == '*':
                names.clear()
            else:
                names[a.asname or a.name] = stmt.module + '.' + a.name
    elif isinstance(stmt, ast.Import):
        for a in stmt.names:
            first = a.name.split('.')[0]
            names[a.asname or first] = a.name if a.asname else first
    elif isinstance(stmt, (ast.Expr, ast.Assign, ast.Assert)) and not any(
            isinstance(n, ast.NamedExpr) for n in ast.walk(stmt)):
        inspect(stmt.test if isinstance(stmt, ast.Assert) else stmt.value)
        if isinstance(stmt, ast.Assign):
            for lhs in stmt.targets:
                if isinstance(lhs, ast.Name):
                    names.pop(lhs.id, None)
                else:
                    names.clear()
    else:
        names.clear()
`
