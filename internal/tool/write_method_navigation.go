package tool

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	repotypes "github.com/hanchaoqun/codrax/internal/tool/repomap/types"
	"github.com/hanchaoqun/codrax/internal/types"
	sitter "github.com/smacker/go-tree-sitter"
)

// Navigation only. A declaration isn't an executed method or evidence of
// what its body proves. Don't mint assertion selectors from source names.
type writeMethodLocation struct {
	Class  string `json:"class"`
	Method string `json:"method"`
	Lines  [2]int `json:"lines"`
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
	raw, err := json.Marshal(files)
	if err != nil || len(raw) > 1536 {
		return ""
	}
	return string(raw)
}

func unittestDeclarationLocations(src []byte) []writeMethodLocation {
	parser := sitter.NewParser()
	defer parser.Close()
	parser.SetLanguage(repotypes.GetSitterLanguage(repotypes.LangPython))
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	tree, err := parser.ParseCtx(ctx, nil, src)
	if err != nil || tree == nil {
		return nil
	}
	defer tree.Close()
	root := tree.RootNode()
	if root.HasError() {
		return nil
	}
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
