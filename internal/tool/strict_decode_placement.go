package tool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Opt in only where the caller can check the current dispatch's offer. The
// schema locates fields; neither a partial error roster nor a same-name leaf
// in the bounded handoff descriptor is sufficient to establish uniqueness.
type strictDecodePlacement struct {
	schema json.RawMessage
	// Before compatibility normalization, which may fold repeated keys.
	submitted json.RawMessage
	// Empty container denotes a root field.
	offered func(container, key string) bool
	// Opt-in schema locations only. No array index is selected for the caller.
	arrayItemHints map[string]string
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
		if !seen && parent == "$" {
			owners[key] = "$"
		} else if !seen && strings.HasSuffix(parent, "[]") && p.arrayItemHints[path] != "" {
			owners[key] = parent
		} else if seen || strings.Count(parent, ".") != 1 || strings.Contains(parent, "[") {
			owners[key] = "" // multiple owners, a deeper key, or an array item
		} else {
			owners[key] = strings.TrimPrefix(parent, "$.")
		}
	}

	var paths, moves, conflicts, locations []string
	var other []strictDecodeUnknown
	// Unlike map decoding, this retains repeated keys and competing values.
	properties, valid := traceRootCauseRawProperties(raw)
	var original []traceRootCauseRawProperty
	normalized := p.submitted != nil && !bytes.Equal(p.submitted, raw)
	if normalized {
		original, _ = traceRootCauseRawProperties(p.submitted)
	}
	for _, entry := range entries {
		if len(paths) < strictDecodeRosterCap {
			path := entry.path
			if !strings.HasPrefix(path, "$[") {
				path = "$." + path
			}
			paths = append(paths, path)
		}
		// Only a direct object child with a unique root owner qualifies.
		// In particular, do not flatten array members or patch pointers.
		if container, leaf, ok := strings.Cut(entry.path, "."); ok && !entry.topLevel &&
			owners[leaf] == "$" && fields["$."+container] && p.offered("", leaf) && p.offered("", container) {
			source, target := "$."+entry.path, "$."+leaf
			if !valid || !strictDecodeSoleNestedSource(properties, container, leaf) ||
				(normalized && !strictDecodeSoleNestedSource(original, container, leaf)) {
				conflicts = append(conflicts, source+" conflicts with "+target)
			} else {
				moves = append(moves, source+" -> "+target)
			}
			continue
		}
		key := entry.path
		parent := owners[key]
		if entry.topLevel && strings.HasSuffix(parent, "[]") {
			root, _, _ := strings.Cut(strings.TrimPrefix(parent, "$."), ".")
			if p.offered("", strings.TrimSuffix(root, "[]")) {
				locations = append(locations, p.arrayItemHints[parent+"."+key])
			} else {
				other = append(other, entry)
			}
			continue
		}
		if !entry.topLevel || parent == "" || parent == "$" || !p.offered(parent, key) {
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
	if len(moves)+len(conflicts)+len(locations) == 0 {
		return false
	}
	var steps []string
	if len(moves) > 0 {
		steps = append(steps, "Move these fields together in one retry, keeping their values and existing siblings: "+strings.Join(moves, ", "))
	}
	if len(conflicts) > 0 {
		steps = append(steps, "Resolve conflicting fields explicitly; do not overwrite: "+strings.Join(conflicts, ", "))
	}
	if len(locations) > 0 {
		steps = append(steps, "These fields belong inside array items, not at the root: "+strings.Join(locations, ". ")+". Re-emit the complete object in one retry, preserving other entries and resolving conflicts explicitly; do not overwrite existing values")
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

// There must be one exact source and no root value, even null. Two
// different objects carrying the same leaf are not a choice we can make.
func strictDecodeSoleNestedSource(root []traceRootCauseRawProperty, parent, key string) bool {
	var seenParent, seenSource bool
	for _, field := range root {
		if strings.EqualFold(field.key, key) {
			return false
		}
		if strings.EqualFold(field.key, parent) {
			if seenParent || field.key != parent {
				return false
			}
			seenParent = true
		}
		children, _ := traceRootCauseRawProperties(field.value)
		for _, child := range children {
			if strings.EqualFold(child.key, key) {
				if seenSource || field.key != parent || child.key != key {
					return false
				}
				seenSource = true
			}
		}
	}
	return seenSource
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
