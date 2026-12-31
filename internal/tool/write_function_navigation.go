package tool

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
	sitter "github.com/smacker/go-tree-sitter"
)

// DeliveredWriteDefinitions is planner navigation, not a read receipt or
// witness. Choose files only from the authorized applied change, never from
// a contract's supporting line, a fuzzy search or the pre-edit repository map.
func DeliveredWriteDefinitions(ctx *types.BusContext) map[string]string {
	if ctx == nil || ctx.Mutable == nil || ctx.PipelineStage != types.StagePlan || !ctx.Mode.IsWrite() {
		return nil
	}
	g := ctx.Mutable.NativeTestRegistrationAuthorization()
	if g == nil || g.RepositoryRoot != ctx.RepoRoot || ctx.Mutable.ChangePlan() != nil || !g.Delivery.Valid() {
		return nil
	}
	requested := make(map[string][]string)
	for _, c := range g.Contracts {
		if file, name, ok := c.PythonFunctionSubject(); ok && slices.Contains(g.TargetPaths, file) {
			requested[file] = append(requested[file], name)
		}
	}
	if len(requested) == 0 || !PendingRegistrationDeliveryMatches(ctx, g.Delivery.SourcePlanID, g.Delivery) {
		return nil
	}
	deadline, cancel := context.WithTimeout(ctx.Context(), time.Second)
	defer cancel()
	out := make(map[string]string)
	remaining := 4
	for _, f := range g.Delivery.PatchEffect.Files {
		if remaining == 0 || deadline.Err() != nil {
			break
		}
		names := requested[f.Path]
		if len(names) == 0 || f.Binary {
			continue
		}
		remaining--
		data, err := pythonTargetCommitSource(deadline, g.RepositoryRoot, g.Delivery.AppliedCommitSHA, f.Path)
		if err != nil || len(data) > 256<<10 {
			continue
		}
		current, err := readPythonTargetSource(g.RepositoryRoot, f.Path)
		if err != nil || !bytes.Equal(current, data) {
			continue
		}
		for name, lines := range writeFunctionDefinitions(data, names) {
			out[f.Path+"::"+name] = fmt.Sprintf("%s:%d-%d", f.Path, lines[0], lines[1])
		}
	}
	if current := ctx.Mutable.NativeTestRegistrationAuthorization(); current == nil || current.ID != g.ID || ctx.Mutable.ChangePlan() != nil {
		return nil
	}
	return out
}

// A unique top-level definition is a source coordinate only. A competing
// declaration (including a decorated one) removes even that hint.
func writeFunctionDefinitions(src []byte, names []string) map[string][2]int {
	out := make(map[string][2]int)
	inspectWritePythonModule(src, func(root *sitter.Node) {
		seen := make(map[string]bool)
		for i := 0; i < int(root.NamedChildCount()); i++ {
			node := root.NamedChild(i)
			decorated := node.Type() == "decorated_definition"
			if decorated {
				node = node.ChildByFieldName("definition")
			}
			if node == nil || node.Type() != "function_definition" && node.Type() != "class_definition" {
				continue
			}
			id := node.ChildByFieldName("name")
			if id == nil || !slices.Contains(names, id.Content(src)) {
				continue
			}
			name := id.Content(src)
			if seen[name] || decorated || node.Type() != "function_definition" {
				delete(out, name)
			} else {
				out[name] = [2]int{int(node.StartPoint().Row) + 1, int(node.EndPoint().Row) + 1}
			}
			seen[name] = true
		}
	})
	return out
}
