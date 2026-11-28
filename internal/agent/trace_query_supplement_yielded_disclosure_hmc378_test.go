package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A rank row that yielded its board seat at the cap is published on the board
// without an ordinal, at the last record positions (HMC378 R1, user ruling
// U-378-1). The block 「系统补充：Trace 关键观测核对」 that every delivered
// answer carries is a bounded listing of the same records (44 rows, a floor
// per observation class, then head-first fill in its own order). Within the
// root-cause class its own order puts a background record ahead of a
// context-only or an on-chain one, so a disclosure that entered that class
// would push rows the block listed before off its cap. The disclosure is told
// by the typed mark the engine publishes on the record, never by a name, a
// claim key or a value, and it is not a row of this block.

func hmc378SupplementRankRecord(position int, claimKey, subject, object, value string, notes ...string) types.ObservationRecord {
	return types.ObservationRecord{
		ID:              fmt.Sprintf("trace_query:publication-q3#root_cause_rank:%d", position),
		Origin:          types.AnswerEvidenceOriginRuntimeArtifact,
		Producer:        "trace_query",
		Role:            types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: types.ClaimGroundingHard,
		SourceRef:       types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, ArtifactID: "berlin.systrace"},
		Span:            types.ObservationSpan{LineStart: 5000 + position*10, LineEnd: 5004 + position*10},
		ClaimKey:        claimKey,
		Subject:         subject,
		Predicate:       claimKey,
		Object:          object,
		Value:           value,
		Unit:            "ms",
		RichNotes:       append([]string{"type=" + object}, notes...),
		SupportRefs:     []string{fmt.Sprintf("berlin.systrace:%d-%d", 5000+position*10, 5004+position*10)},
		Confidence:      0.75,
	}
}

// hmc378SupplementLedger: 40 drill-down rows of one class, then the rank
// query's records — four on-chain rows and one context-only row before the
// cap, so the block lists 44 of its 45 rows — and, when yielded > 0, the rank
// rows that yielded their seat, at the last record positions.
func hmc378SupplementLedger(yielded int, mark bool) []types.ObservationRecord {
	records := make([]types.ObservationRecord, 0, 45+yielded)
	for i := 0; i < 40; i++ {
		records = append(records, ptv7SpnDrilldownRecord(i))
	}
	records = append(records,
		hmc378SupplementRankRecord(1, "root_cause_tertiary", "HeapTaskDaemon-11", "d_state_or_io_wait", "1.800", "chain_relevance=on_chain"),
		hmc378SupplementRankRecord(2, "root_cause_tertiary", "HeapTaskDaemon-11", "io_wait", "0.907", "chain_relevance=on_chain"),
		hmc378SupplementRankRecord(3, "root_cause_tertiary", "app-10", "running", "0.727", "chain_relevance=on_chain"),
		hmc378SupplementRankRecord(4, "root_cause_tertiary", "app-10", "priority_inversion_runnable_wait", "0.015", "chain_relevance=on_chain"),
		hmc378SupplementRankRecord(5, "root_cause_context_only", "unknown-thread", "cpu_frequency_limit", "123.745", "chain_relevance=background"),
	)
	for i := 0; i < yielded; i++ {
		notes := []string{"chain_relevance=background", "span_name=GC: Wait For Completion Alloc", "semantic_class=gc_pause"}
		if mark {
			notes = append(notes, types.TraceNoteKeyRankSeatYielded+"=true")
		}
		records = append(records, hmc378SupplementRankRecord(6+i, "root_cause_background", fmt.Sprintf("worker-%d", 20+i), "gc_pause", "123.585", notes...))
	}
	return records
}

func hmc378SupplementDoc() *types.AnswerDocumentV2 {
	return &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{
		ID: "summary", Kind: types.BlockSummary, SurfaceRole: types.SurfacePrincipal, Text: "结论。",
	}}}
}

// The block at its 44-row cap lists exactly what it listed without the
// disclosures, row for row and with the same count line, in both languages.
func TestHMC378SupplementAtItsCapKeepsEveryRowListedWithoutTheYieldedDisclosures(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		without := renderTraceQueryObservationSupplement(ptv7SpnSupplementContext(hmc378SupplementLedger(0, true)), hmc378SupplementDoc(), lang)
		if !strings.Contains(without, "45") || !strings.Contains(without, "44") {
			t.Fatalf("%s fixture: the block must sit at its cap with one row left over:\n%s", lang, without)
		}
		for _, row := range []string{"1.800ms", "0.907ms", "0.015ms", "123.745ms"} {
			if !strings.Contains(without, row) {
				t.Fatalf("%s fixture: the block lists the row valued %s before any disclosure:\n%s", lang, row, without)
			}
		}
		with := renderTraceQueryObservationSupplement(ptv7SpnSupplementContext(hmc378SupplementLedger(5, true)), hmc378SupplementDoc(), lang)
		if with != without {
			t.Fatalf("%s: the yielded-seat disclosures changed the block:\n--- without\n%s\n--- with\n%s", lang, without, with)
		}
		if strings.Contains(with, "worker-2") {
			t.Fatalf("%s: a yielded-seat disclosure is not a row of the block:\n%s", lang, with)
		}
	}
}

// The decision is the engine's typed mark: the same background records
// without it are rows of the block like any other.
func TestHMC378SupplementReadsTheYieldedSeatMarkNotTheClaimKey(t *testing.T) {
	records := hmc378SupplementLedger(1, false)[40:]
	out := renderTraceQueryObservationSupplement(ptv7SpnSupplementContext(records), hmc378SupplementDoc(), "zh")
	if !strings.Contains(out, "worker-20") {
		t.Fatalf("a background record without the mark is a row of the block:\n%s", out)
	}
	marked := renderTraceQueryObservationSupplement(ptv7SpnSupplementContext(hmc378SupplementLedger(1, true)[40:]), hmc378SupplementDoc(), "zh")
	if strings.Contains(marked, "worker-20") {
		t.Fatalf("the record the engine marked as a yielded-seat disclosure is not:\n%s", marked)
	}
}
