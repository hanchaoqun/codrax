package agent

import (
	"testing"
)

// HMC §378 RE-B1 rung (unit), R-378-7 §3: the trace-file unit is computed
// per plan alternative, and the event preview is published only when the
// published plan fits with the unit it needs. At a window whose optional
// limit holds the published ledger but not the published ledger with its
// unit, the preview is not published (and the other arm of the decision,
// the cheaper complete plan, does not apply on this state).
func TestFinalizerPreviewDecisionChargesTheTraceFileUnitThePublishedPlanNeeds(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	type reading struct {
		limit, full, unit, omitted, omittedUnit, required int
		published                                         bool
	}
	read := func(window int) reading {
		run := dispatchFinalizerIdentity(t, dynamicContextRuleState(t), sk, window, false)
		p := run.eval.promptBudget
		if run.sent != 1 || p == nil || p.NativeLedgerPlan == nil {
			t.Fatalf("fixture: window %d: no planned request (sent %d, %v)", window, run.sent, run.err)
		}
		n := p.NativeLedgerPlan
		fixed := p.StaticBytes + p.SchemaBytes + p.TailBytes + len("user") + p.protectedDynamicBytes
		return reading{limit: min(p.OptionalTargetBytes, p.RequestAllocationBytes-p.RepairFrameReserveBytes) - fixed,
			full: n.WithInventoryBytes, unit: n.WithInventoryStatementBytes, omitted: n.WithoutInventoryBytes,
			omittedUnit: n.WithoutInventoryStatementBytes, required: p.RequestAllocationBytes - fixed, published: n.InventoryPublished}
	}
	roomy := dispatchFinalizerIdentity(t, dynamicContextRuleState(t), sk, dynamicContextRoomyWindow, false)
	lo, hi := dynamicContextPressuredWindow(roomy), dynamicContextRoomyWindow
	if r := read(lo); r.limit >= r.full {
		t.Fatalf("fixture: the pressured window already holds the published ledger: %+v", r)
	}
	// The optional limit grows with the window: find the window at which it
	// reaches the published ledger plus half its unit.
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if r := read(mid); r.limit >= r.full+r.unit/2 {
			hi = mid
		} else {
			lo = mid
		}
	}
	r := read(hi)
	if r.unit == 0 || r.limit < r.full || r.limit >= r.full+r.unit {
		t.Fatalf("fixture: no window between the published ledger and the ledger with its unit: %+v", r)
	}
	if r.full+r.unit < r.omitted+r.omittedUnit {
		t.Fatalf("fixture: the published plan is the cheaper complete plan here, so the optional limit does not decide: %+v", r)
	}
	if r.published {
		t.Fatalf("the preview was published although the published plan with its trace-file unit (%d+%d B) exceeds the optional limit (%d B)", r.full, r.unit, r.limit)
	}
	// And one window further on, where the unit fits too, it is published.
	if next := read(hi + (r.full+r.unit-r.limit)/2 + 50); next.limit >= next.full+next.unit && !next.published {
		t.Fatalf("the preview was not published although the published plan with its unit fits: %+v", next)
	}
}
