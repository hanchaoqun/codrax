package tool

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC415CoverageRunningDetailPreservesBaseEvidence(t *testing.T) {
	work := elimChainNode("work", "render-21", types.TraceImageDecode, "running", 1, 20, 10)
	work.OnChainBasis = types.TraceCausalOnChainBasisSelfDeterministicSpan
	work.MergedEvidenceIDs = []string{"same-work"}
	base := elimChainNode("base", "render-21", "runnable_wait", "runnable", 2, 8, 30)
	peer := elimChainNode("peer", "worker-42", "runnable_wait", "runnable", 3, 4, 50)
	projection := types.TraceCausalProjection{
		WakeupPath: []string{peer.Subject, work.Subject}, WindowStartTs: 1, WindowEndTs: 1.5,
		OnChainCauses: []types.TraceCausalProjectionNode{work, base, peer},
	}
	index := newRuntimeTraceCausalProjectionEvidenceIndex()
	model := buildRuntimeTraceProjTreeModel(projection, index, true)
	if len(model.SelfRows) != 2 || model.SelfRows[0].Node.EvidenceID != "work" ||
		model.SelfRows[0].EvidenceTag != "E3(+1)" || model.SelfRows[1].EvidenceTag != "E1" {
		t.Fatalf("running details must retain display order and their own locator: %+v", model.SelfRows)
	}
	if len(index.order) != 3 || index.order[0].Ref != "lines=30-35" || index.order[1].Ref != "lines=50-55" ||
		index.order[2].Ref != "lines=10-15" || !index.has(work) {
		t.Fatalf("base or detail locator shifted: %+v", index.order)
	}
}

func TestHMC415CoverageSeparatesTargetRunningBreakdown(t *testing.T) {
	self := func(token string, ms float64) runtimeTraceProjTreeRow {
		return runtimeTraceProjTreeRow{Kind: runtimeTraceProjTreeRowSelf, HasData: true,
			Node: types.TraceCausalProjectionNode{
				Role: types.TraceCausalRoleRootCauseContext, Subject: "render-21", Object: token, TypeToken: token,
				ChainRelevance: "on_chain", OnChainBasis: types.TraceCausalOnChainBasisSelfDeterministicSpan,
				ImpactMS: ms, EffectiveImpactMS: ms,
			}}
	}
	measured := self(types.TraceImageDecode, 19)
	estimate := self(types.TraceResourceFrequencyCap, 12)
	overlap := self(types.TraceIRQRunningOverlap, 5)
	// A marker name with a numeric suffix is not a resolved blocking peer.
	overlap.Node.Object = "irq-37"
	model := runtimeTraceProjTreeModel{Target: "render-21", SelfRows: []runtimeTraceProjTreeRow{measured, estimate, overlap}}
	if got := runtimeTraceProjAdmittedTargetSelfNumeratorMS(model); got != 0 {
		t.Fatalf("running breakdown entered wait coverage: %.3f", got)
	}
	if n, x, folded := runtimeTraceProjUnadmittedOnChainDisclosure(model); n != 0 || x != 0 || folded {
		t.Fatalf("breakdown became extra uncounted causes: %d %.3f %v", n, x, folded)
	}
	if rows := runtimeTraceProjDetailRows(model); len(rows) != 3 || rows[0].Node.ImpactMS != 19 || rows[1].Node.ImpactMS != 12 || rows[2].Node.ImpactMS != 5 {
		t.Fatalf("lost original detail: %+v", rows)
	}
	zh := runtimeTraceProjUnadmittedOnChainDisclosureNote(model, true)
	if !strings.Contains(zh, "实测 2 项") || !strings.Contains(zh, "频率缺口估算 1 项") || strings.Contains(zh, "另有") {
		t.Fatalf("missing standalone breakdown disclosure: %s", zh)
	}
	wait := self(types.TraceStorageSync, 2)
	wait.Node.OnChainBasis = types.TraceCausalOnChainBasisSelfWallClockInterval
	unbound := self(types.TraceImageDecode, 4)
	unbound.Node.OnChainBasis = ""
	adjacent := self(types.TraceJSONParse, 27)
	adjacent.Node.ChainRelevance = "adjacent"
	model.SelfRows = append(model.SelfRows, wait, unbound, adjacent)
	if n, x, folded := runtimeTraceProjUnadmittedOnChainDisclosure(model); n != 2 || x != 4 || folded {
		t.Fatalf("wait or missing credential incorrectly reclassified: %d %.3f %v", n, x, folded)
	}
	en := runtimeTraceProjUnadmittedOnChainDisclosureNote(model, false)
	if !strings.Contains(en, "2 on-chain row(s)") || !strings.Contains(en, "2 measured") || !strings.Contains(en, "1 frequency deficit estimate") {
		t.Fatalf("mixed disclosure lost or promoted an off-chain measurement: %s", en)
	}
}
