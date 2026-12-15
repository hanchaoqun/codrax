package tool

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Opt in only where the caller can check the current dispatch's offer. The
// schema locates fields; neither a partial error roster nor a same-name leaf
// in the bounded handoff descriptor is sufficient to establish uniqueness.
type strictDecodePlacement struct {
	schema  json.RawMessage
	offered func(container, key string) bool
}

func (p strictDecodePlacement) teach(res *types.ToolResult, retErr *error, raw json.RawMessage, entries []strictDecodeUnknown) bool {
	if len(entries) == 0 || res.Repair == nil || p.offered == nil {
		return false
	}
	var schema map[string]any
	if json.Unmarshal(p.schema, &schema) != nil {
		return false
	}
	fields := make(map[string]bool)
	walkToolJSONSchemaSurface(schema, "$", fields, make(map[string][]string), 0)
	owners := make(map[string]string)
	for path := range fields {
		i := strings.LastIndexByte(path, '.')
		parent, key := path[:i], path[i+1:]
		_, seen := owners[key]
		if seen || strings.Count(parent, ".") != 1 || strings.Contains(parent, "[") {
			owners[key] = "" // multiple owners, a deeper key, or an array item
		} else {
			owners[key] = strings.TrimPrefix(parent, "$.")
		}
	}

	var paths, moves, conflicts []string
	var other []strictDecodeUnknown
	// Unlike map decoding, this retains repeated keys and competing values.
	properties, valid := traceRootCauseRawProperties(raw)
	for _, entry := range entries {
		if len(paths) < strictDecodeRosterCap {
			path := entry.path
			if !strings.HasPrefix(path, "$[") {
				path = "$." + path
			}
			paths = append(paths, path)
		}
		key := entry.path
		parent := owners[key]
		if !entry.topLevel || parent == "" || !p.offered(parent, key) {
			other = append(other, entry)
			continue
		}
		source, target := "$."+key, "$."+parent+"."+key
		if !valid || strictDecodeDestinationOccupied(properties, parent, key) {
			conflicts = append(conflicts, source+" conflicts with "+target)
		} else {
			moves = append(moves, source+" -> "+target)
		}
	}
	// Keep submitted and allowed coordinates separate, even on a nested
	// unknown or an unavailable destination. No relocation is performed.
	res.Repair.Fields = paths
	res.Repair = attachToolJSONSurfaceMetadata(res.ToolName, res.Repair)
	if len(moves)+len(conflicts) == 0 {
		return false
	}
	var steps []string
	if len(moves) > 0 {
		steps = append(steps, "Move these fields together in one retry, keeping their values and existing siblings: "+strings.Join(moves, ", "))
	}
	if len(conflicts) > 0 {
		steps = append(steps, "Resolve conflicting fields explicitly; do not overwrite: "+strings.Join(conflicts, ", "))
	}
	if len(other) > 0 {
		steps = append(steps, "Also fix these unknown fields: "+strings.Join(strictDecodeCensusMessages(other), ", "))
	}
	res.Repair.Hint = strings.Join(steps, ". ") + "."
	res.Summary += "; " + res.Repair.Hint
	if *retErr != nil {
		*retErr = fmt.Errorf("%w; %s", *retErr, res.Repair.Hint)
	}
	return true
}

// encoding/json accepts case-folded names too. A null, a wrong-shaped
// container or a competing alias is not permission to overwrite the value.
func strictDecodeDestinationOccupied(root []traceRootCauseRawProperty, parent, key string) bool {
	var seenParent, seenSource bool
	for _, field := range root {
		if strings.EqualFold(field.key, key) {
			if seenSource || field.key != key {
				return true
			}
			seenSource = true
		}
		if !strings.EqualFold(field.key, parent) {
			continue
		}
		obj, ok := traceRootCauseRawProperties(field.value)
		if !ok || seenParent || field.key != parent {
			return true
		}
		seenParent = true
		for _, child := range obj {
			if strings.EqualFold(child.key, key) {
				return true
			}
		}
	}
	return false
}
