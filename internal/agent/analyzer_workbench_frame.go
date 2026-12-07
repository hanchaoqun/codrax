package agent

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The analyzer and investigator use the same scoped objectives. Only accepted
// measurements on a verified side can retire measurement work for that side.
func workbenchFrameInvestigationPlan(frame *types.WorkbenchFrameResult) string {
	var b strings.Builder
	pair := tool.WorkbenchFramePairFocus(frame)
	if pair != "" {
		b.WriteString(pair)
	}
	b.WriteString("Use the accepted frame measurements below with their original scope and definition; skip recalculating them. A measurement can be complete while its cause remains open.\n")
	leads := make(map[string]bool)
	for _, item := range []struct {
		role     string
		side     *types.WorkbenchFrameSide
		verified bool
	}{
		{"target", &frame.Target, frame.Selection.Target.Verified},
		{"comparison target", frame.PairedTarget, frame.Selection.Target.Verified},
		{"baseline", frame.Baseline, frame.Selection.Baseline != nil && frame.Selection.Baseline.Verified},
	} {
		side := item.side
		if side == nil {
			continue
		}
		if !item.verified {
			fmt.Fprintf(&b, "%s: frame identity unresolved; resolve this side before using its quantities.\n", item.role)
			continue
		}
		lo, hi := side.Frame.Seconds()
		fmt.Fprintf(&b, "%s frame %d TID %d, closed invocation [%.9f, %.9f) s", item.role, side.Frame.ID, side.Frame.TID, lo, hi)
		if side.Window == nil || side.Window.Coverage != "complete" {
			b.WriteString("; analysis-window coverage unresolved.\n")
			continue
		}
		fmt.Fprintf(&b, ", analysis window [%.9f, %.9f) s.\n", float64(side.Window.StartNS)/1e9, float64(side.Window.EndNS)/1e9)
		appendWorkbenchIOAttribution(&b, side)
		candidates := side.Candidates
		if side == &frame.Target && len(frame.Candidates) > 0 {
			candidates = frame.Candidates
		}
		appendFrameContributionEvidence(&b, candidates)
		for _, candidate := range candidates {
			if candidate.MechanismProven {
				leads[candidate.Mechanism] = true
			}
		}
	}
	for _, m := range frame.Observations() {
		fmt.Fprintf(&b, "%s: %s=%s %s (%s; ref %s)\n", m.Subject, m.Predicate, m.Value, m.Unit, m.Object, m.SourceRef.RawRef)
		if m.Value == "0" {
			continue
		}
		switch {
		case strings.HasPrefix(m.Predicate, "function."):
			leads["function_load"] = true
		case m.Predicate == "main.io":
			leads["io_blocking"] = true
		case strings.HasPrefix(m.Predicate, "cpu_supply."):
			leads["cpu_supply"] = true
		}
	}
	if len(frame.Missing) > 0 {
		fmt.Fprintf(&b, "Outstanding measurement/selection gaps: %s. Acquire only those needed for the request.\n", strings.Join(slices.Sorted(maps.Keys(frame.Missing)), ", "))
	}
	if frame.Baseline != nil {
		fmt.Fprintf(&b, "Comparison: %s (%s). Keep per-side evidence and compare like definitions. A reference-only pair permits descriptive differences; a missing baseline is not a measured zero.\n", frame.Comparison, frame.Selection.Grade)
		appendWorkbenchIOComparison(&b, frame)
	}
	b.WriteString("For causal questions, prioritize material candidates for which a more specific cause could change the answer. Reuse any supplied attribution; query only the unanswered links.\n")
	if pair != "" {
		b.WriteString("Use the aligned callback pair first. Rank observed same-stage excess before opening an ownership investigation. Only chase a remaining endpoint when it changes attribution of that excess or the target's dominant independent cost. Retain secondary positive observations and specific boundaries when stopping.")
		return b.String()
	}
	if leads["function_load"] {
		b.WriteString("- Business work: use the measured symbols, exclusive running and timing on each side. If either breakdown is missing, expand the group for that side. When both are resolved, investigate only the missing link to callback readiness or the deadline.\n")
	}
	if leads["io_blocking"] {
		b.WriteString("- I/O ownership: connect the affected thread's wait/caller to a matching request, completion and observed device/inode/file when available. Inspect the storage events for the window across issuing and completing threads.\n")
	}
	if leads["cpu_supply"] {
		b.WriteString("- CPU supply: explain the measured thread's actual running by core/cluster, allowed CPUs, frequency caps and ramp evidence. Keep observed placement distinct from why migration was possible and estimated participant work distinct from frame time.\n")
	}
	b.WriteString("For any proposed frame cause, test the link to callback readiness, submission or deadline. Return supported findings with side, thread, interval, evidence references and any specific missing endpoint.")
	return b.String()
}
