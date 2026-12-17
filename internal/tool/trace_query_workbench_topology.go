package tool

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// CoreTopology overrides the engine's measured cluster membership. A model
// option alone cannot supply this hardware fact. Bind the effective value
// before catalog, supplement and replay selectors take their copies.
func bindWorkbenchCoreTopology(ctx *types.BusContext, rm *types.RequestModel, frame *types.WorkbenchFrameResult, p *traceQueryParams, raw json.RawMessage) json.RawMessage {
	path := p.Path
	if path == "" {
		path = ctx.AttachedHitraceSource
	}
	var effective string
	for _, side := range []*types.WorkbenchFrameSide{&frame.Target, frame.PairedTarget, frame.Baseline} {
		if side == nil || len(side.Facts["core_topology"]) == 0 {
			continue
		}
		selected := bindWorkbenchDrivePathAlias(path, side.Path, ctx.RepoRoot)
		if types.RuntimeArtifactComparisonPathEqual(selected, side.Path, ctx.RepoRoot) {
			if err := json.Unmarshal(side.Facts["core_topology"], &effective); err == nil && effective != "" {
				break
			}
		}
	}
	proposed := strings.TrimSpace(p.CoreTopology)
	if effective == "" && proposed != "" {
		// Match the supplied map as a whole literal. A prefix such as big=6
		// cannot grant authority for a user declaration of big=6-7.
		literal := regexp.MustCompile(`(?:^|[^[:alnum:]_,;:+-])` + regexp.QuoteMeta(proposed) + `(?:$|[^[:alnum:]_,;:+-])`)
		if literal.MatchString(rm.RawRequest) {
			effective = proposed
		}
	}
	if p.CoreTopology == effective {
		return raw
	}
	p.CoreTopology = effective
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields) // validated by TraceQuery.Execute
	if effective == "" {
		delete(fields, "core_topology")
	} else {
		fields["core_topology"], _ = json.Marshal(effective)
	}
	bound, _ := json.Marshal(fields)
	return bound
}
