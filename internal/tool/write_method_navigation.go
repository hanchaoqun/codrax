package tool

import (
	"context"
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	repotypes "github.com/hanchaoqun/codrax/internal/tool/repomap/types"
	"github.com/hanchaoqun/codrax/internal/types"
	sitter "github.com/smacker/go-tree-sitter"
)

// Navigation only. A declaration isn't an executed method or evidence of
// what its body proves. Don't mint assertion selectors from source names.
type writeMethodLocation struct {
	Class     string           `json:"class"`
	Method    string           `json:"method"`
	Lines     [2]int           `json:"lines"`
	Candidate *writeMethodPair `json:"candidate,omitempty"`
}

// A proposed spelling, not a TestResult, assertion selector, or observed outcome.
type writeMethodPair struct {
	Suite string `json:"assertion_suite"`
	ID    string `json:"assertion_id"`
}

// CurrentWriteMethodNavigation enriches just this turn's write schemas.
// Consider a bounded set of exact, fully read versions, not every file in the
// test inventory. Parse the validated bytes without executing Python.
func CurrentWriteMethodNavigation(ctx *types.BusContext) string {
	if ctx == nil || ctx.Mutable == nil || !ctx.Mode.IsWrite() || ctx.RepoRoot == "" {
		return ""
	}
	results := ctx.Mutable.DispatchToolResults()
	files := make(map[string][]writeMethodLocation)
	seen := make(map[string]bool)
	for i := len(results) - 1; i >= 0 && len(seen) < 4; i-- {
		r := results[i]
		if r.ToolName != "read_file" || !r.Success || r.RuntimeArtifactRead != nil || r.ReadCoverage == nil {
			continue
		}
		file, ok := protectedBaselineExactPath(r.ReadCoverage.Path)
		if !ok || filepath.Ext(file) != ".py" || seen[file] {
			continue
		}
		seen[file] = true
		if !protectedBaselineObservedInCurrentRepository(ctx, file) {
			continue
		}
		path := filepath.Join(ctx.RepoRoot, filepath.FromSlash(file))
		root := repositoryReadPhysicalIdentity(ctx.RepoRoot)
		if root == "" || repositoryReadPhysicalIdentity(path) != filepath.Join(root, filepath.FromSlash(file)) {
			continue
		}
		src, read, err := readRepositoryFileVersion(ctx, ctx.RepoRoot, file, path, 256<<10)
		if err != nil || read.digest == "" || !ctx.Mutable.CompleteDispatchRepositoryFileReadVersion(root, file, read.digest) {
			continue
		}
		if methods := unittestDeclarationLocations(src); len(methods) > 0 {
			files[file] = methods
		}
	}
	if len(files) == 0 {
		return ""
	}
	const budget = 1536
	raw, err := json.Marshal(files)
	if err != nil || len(raw) > budget {
		return ""
	}
	if ctx.PipelineStage == types.StagePlan && ctx.Mutable.ChangePlan() == nil &&
		ctx.Mutable.ChangeReport() == nil && ctx.Mutable.NativeTestRegistrationAuthorization() == nil {
		surface := BuildTestSurface(ctx.RepoRoot, activeSubRepoWalkRoot(ctx))
		raw = enrichFirstPlanMethodPairs(files, raw, surface, budget)
	}
	return string(raw)
}

// Use the normal impact selector, not registration's unittest-only override.
// Keep the complete location roster first and add only intact pairs that fit.
func enrichFirstPlanMethodPairs(files map[string][]writeMethodLocation, raw []byte, surface types.TestSurface, budget int) []byte {
	for _, file := range slices.Sorted(maps.Keys(files)) {
		c := impactCandidateForRelatedPath(surface, file)
		if c == nil || strings.Contains(c.WorkingDir, "::") {
			continue
		}
		selector, ok := projectTestObservationCandidateSuite(*c, file)
		if !ok || !types.ExistingTestExactFileSelector(c.Runner, c.Framework, c.WorkingDir, selector, file) {
			continue
		}
		parts := strings.Split(strings.TrimSuffix(selector, ".py"), "/")
		if slices.ContainsFunc(parts, func(part string) bool { return !isPythonIdentifier(part) }) {
			continue
		}
		module := strings.Join(parts, ".")
		prefix := ""
		if c.WorkingDir != "." {
			prefix = runnerResultScopeLabel(c.Runner, c.Framework, c.WorkingDir) + "::"
		}
		for i, method := range files[file] {
			pair := writeMethodPair{Suite: prefix + module + "." + method.Class, ID: prefix + method.Method}
			if _, rej := normalizeProjectTestAssertionIdentity(pair.Suite, "assertion_suite"); rej != "" {
				continue
			}
			if _, rej := normalizeProjectTestAssertionIdentity(pair.ID, "assertion_id"); rej != "" {
				continue
			}
			files[file][i].Candidate = &pair
			next, err := json.Marshal(files)
			if err != nil || len(next) > budget {
				files[file][i].Candidate = nil
				continue
			}
			raw = next
		}
	}
	return raw
}

// Only inspect a complete, error-free module. The node is valid for the
// duration of visit; projections must return values, not parser references.
func inspectWritePythonModule(src []byte, visit func(*sitter.Node)) {
	parser := sitter.NewParser()
	defer parser.Close()
	parser.SetLanguage(repotypes.GetSitterLanguage(repotypes.LangPython))
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	tree, err := parser.ParseCtx(ctx, nil, src)
	if err != nil || tree == nil {
		return
	}
	defer tree.Close()
	if root := tree.RootNode(); !root.HasError() {
		visit(root)
	}
}

func unittestDeclarationLocations(src []byte) []writeMethodLocation {
	var out []writeMethodLocation
	inspectWritePythonModule(src, func(root *sitter.Node) {
		out = unittestDeclarationLocationsInModule(src, root)
	})
	return out
}

func unittestDeclarationLocationsInModule(src []byte, root *sitter.Node) []writeMethodLocation {
	var out []writeMethodLocation
	classes := make(map[string]bool)
	for i := 0; i < int(root.NamedChildCount()); i++ {
		class := root.NamedChild(i)
		if class.Type() != "class_definition" {
			continue
		}
		name, body, bases := class.ChildByFieldName("name"), class.ChildByFieldName("body"), class.ChildByFieldName("superclasses")
		if name == nil || body == nil {
			continue
		}
		key := name.Content(src)
		if classes[key] {
			return nil
		}
		classes[key] = true
		if bases == nil || bases.NamedChildCount() != 1 {
			continue
		}
		switch bases.NamedChild(0).Content(src) {
		case "unittest.TestCase", "unittest.IsolatedAsyncioTestCase":
		default:
			continue
		}
		seen := make(map[string]bool)
		for j := 0; j < int(body.NamedChildCount()); j++ {
			fn := body.NamedChild(j)
			// A decorated declaration may shadow a plain method of
			// the same name. Keep the class out of the hint on ambiguity.
			decorated := fn.Type() == "decorated_definition"
			if decorated {
				fn = fn.ChildByFieldName("definition")
			}
			if fn == nil || fn.Type() != "function_definition" {
				continue
			}
			id := fn.ChildByFieldName("name")
			if id == nil || !strings.HasPrefix(id.Content(src), "test") {
				continue
			}
			method := id.Content(src)
			if seen[method] || len(out) >= 16 {
				return nil
			}
			seen[method] = true
			if decorated {
				continue
			}
			out = append(out, writeMethodLocation{Class: key, Method: method, Lines: [2]int{int(fn.StartPoint().Row) + 1, int(fn.EndPoint().Row) + 1}})
		}
	}
	return out
}
