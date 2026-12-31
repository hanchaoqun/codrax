package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Use the isolated parser, not imports, a probe or an extra caller. Accept
// only a closed expression over the function's own parameters and literals.
// Any unmodelled binding, lookup, dispatch or invalid module leaves a debt.
// This certifies lexical independence, not the behavior of overloaded operators.
const pythonFunctionRelation = `
import ast, json, sys

def doc(n):
    return isinstance(n, ast.Expr) and isinstance(n.value, ast.Constant) and isinstance(n.value.value, str)

def check():
    src = sys.stdin.buffer.read()
    tree = ast.parse(src)
    compile(tree, "<source>", "exec")
    defs = {}
    for n in tree.body:
        if doc(n):
            continue
        if not isinstance(n, ast.FunctionDef) or n.name in defs or n.decorator_list or getattr(n, "type_params", None):
            return
        a = n.args
        args = a.posonlyargs + a.args + a.kwonlyargs
        if a.vararg or a.kwarg or a.defaults or any(a.kw_defaults):
            return
        for ann in [n.returns] + [x.annotation for x in args]:
            if ann is not None and not (isinstance(ann, ast.Name) and ann.id in ("int","float","str","bool","bytes")):
                return
        defs[n.name] = (n, {x.arg for x in args})
    if set(defs).intersection(("int","float","str","bool","bytes")):
        return
    lines = []
    for symbol in sys.argv[1:]:
        if symbol not in defs:
            return
        fn, params = defs[symbol]
        body = fn.body[1:] if doc(fn.body[0]) else fn.body
        if len(body) != 1 or not isinstance(body[0], ast.Return) or body[0].value is None:
            return
        for node in ast.walk(body[0].value):
            if isinstance(node, ast.Name):
                if node.id not in params:
                    return
            elif not isinstance(node, (ast.Constant, ast.BinOp, ast.UnaryOp, ast.BoolOp,
                    ast.Compare, ast.IfExp, ast.Tuple, ast.List, ast.Dict, ast.Set,
                    ast.operator, ast.unaryop, ast.boolop, ast.cmpop, ast.Load)):
                return
        lines.append(fn.lineno)
    print(json.dumps(lines))
check()
`

func pythonIndependentFunctions(parent context.Context, binary string, data []byte, p types.WriteFunctionPair) ([2]int, bool) {
	var lines []int
	cmd := exec.CommandContext(parent, binary, "-I", "-B", "-S", "-c", pythonFunctionRelation, p.First, p.Second)
	cmd.Stdin = bytes.NewReader(data)
	var buf bytes.Buffer
	cmd.Stdout = &buf
	result := SupervisedRun(parent, cmd, SupervisedRunOptions{})
	if result.Err != nil || parent.Err() != nil || json.Unmarshal(buf.Bytes(), &lines) != nil || len(lines) != 2 || lines[0] <= 0 || lines[1] <= 0 || lines[0] == lines[1] {
		return [2]int{}, false
	}
	return [2]int{lines[0], lines[1]}, true
}

// Use a host parser, not the project's test interpreter. Even with -I, a
// launcher supplied by the checkout could print arbitrary function locations.
func relationParser(ctx *types.BusContext) string {
	bin, err := exec.LookPath("python3")
	if err != nil || !filepath.IsAbs(bin) {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(bin)
	if err != nil {
		return ""
	}
	for _, root := range []string{ctx.RepoRoot, ctx.MainRepoRoot} {
		if root == "" {
			continue
		}
		abs, err := filepath.Abs(root)
		if err != nil {
			return ""
		}
		real, err := filepath.EvalSymlinks(abs)
		if err != nil || pathWithinRoot(abs, bin) || pathWithinRoot(real, resolved) {
			return ""
		}
	}
	return resolved
}

func observeFunctionRelations(ctx *types.BusContext, plan *types.ChangePlan, report *types.ChangeReport) {
	if plan == nil || report == nil || report.PlanID != plan.ID || report.Channel != types.ChangeReportChannelPostApplyVerify || ctx.Context().Err() != nil {
		return
	}
	contracts := types.ChangePlanVerificationBehaviorContracts(plan)
	if !slices.ContainsFunc(contracts, types.WriteBehaviorContract.ValidIndependentFunctions) {
		return
	}
	root := repositoryReadPhysicalIdentity(ctx.RepoRoot)
	if root == "" || repositoryReadPhysicalIdentity(plan.WorktreePath) != root {
		return
	}
	b, ok := bindVerificationDelivery(ctx)
	if !ok || b.planID != plan.ID || !b.snapshot.Valid() {
		return
	}
	commit, err := b.currentCommit(ctx, true)
	if err != nil {
		return
	}
	deadline, cancel := context.WithTimeout(ctx.Context(), 5*time.Second)
	defer cancel()
	binary := relationParser(ctx)
	if binary == "" {
		return
	}
	for _, c := range contracts {
		if !c.ValidIndependentFunctions() || !types.IsHardRequiredWriteBehaviorContract(c) ||
			!slices.ContainsFunc(b.snapshot.PatchEffect.Files, func(f types.PatchEffectFile) bool { return f.Path == c.Subject }) {
			continue
		}
		if deadline.Err() != nil {
			return
		}
		data, err := pythonTargetCommitSource(deadline, b.root, commit, c.Subject)
		if err != nil {
			continue
		}
		current, err := readPythonTargetSource(b.root, c.Subject)
		if err != nil || !bytes.Equal(current, data) {
			continue
		}
		lines, ok := pythonIndependentFunctions(deadline, binary, data, *c.IndependentFunctions)
		if !ok {
			continue
		}
		digest, ok := b.currentTestSHA(ctx, c.Subject)
		if !ok || digest != pythonTargetSHA(data) || repositoryReadPhysicalIdentity(ctx.RepoRoot) != root || repositoryReadPhysicalIdentity(plan.WorktreePath) != root {
			continue
		}
		types.RecordIndependentFunctions(plan, report, b.snapshot, c, digest, lines)
	}
}
