package types

import (
	"fmt"
	"reflect"
	"testing"
)

// A rank row that yielded its board seat is published at the last record
// positions of its query (HMC378 R1, U-378-1). In the ledger the records of
// later queries follow it, so a bounded consumer that walks or sorts the
// whole ledger would reach the disclosure before them. The consumers below
// read the engine's typed mark and keep every record they listed without the
// disclosures.

func hmc378YieldRecord(id, predicate, relevance string, yielded bool) ObservationRecord {
	notes := []string{"chain_relevance=" + relevance}
	if yielded {
		notes = append(notes, TraceNoteKeyRankSeatYielded+"=true")
	}
	return ObservationRecord{
		ID: id, Origin: AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query",
		Role: AnswerAggregateRoleSupportingCoverage, GroundingPolicy: ClaimGroundingHard,
		SourceRef: ObservationSourceRef{Kind: ObservationSourceRuntimeArtifact, ArtifactID: "a.systrace", ToolCallID: "trace_query[0]"},
		ClaimKey:  predicate, Predicate: predicate, Subject: id, Object: "x", Value: "1.000", Unit: "ms",
		RichNotes: notes,
	}
}

// hmc378YieldLedger: the rank query's records (two background rows, then the
// disclosures at its last positions), followed by the records of a later
// query.
func hmc378YieldLedger(disclosures, later int) []ObservationRecord {
	var out []ObservationRecord
	out = append(out,
		hmc378YieldRecord("trace_query:publication-a#root_cause_rank:1", "root_cause_background", "background", false),
		hmc378YieldRecord("trace_query:publication-a#root_cause_rank:2", "root_cause_background", "background", false))
	for i := 0; i < disclosures; i++ {
		out = append(out, hmc378YieldRecord(fmt.Sprintf("trace_query:publication-a#root_cause_rank:%d", 3+i), "root_cause_background", "background", true))
	}
	for i := 0; i < later; i++ {
		out = append(out, hmc378YieldRecord(fmt.Sprintf("trace_query:publication-b#critical_blocking:%d", 1+i), "critical_blocking", "background", false))
	}
	return out
}

func hmc378IDs(records []ObservationRecord) []string {
	var out []string
	for _, record := range records {
		out = append(out, record.ID)
	}
	return out
}

func TestHMC378PromptPrioritizationKeepsEveryRecordListedWithoutTheYieldedDisclosures(t *testing.T) {
	for _, limit := range []int{3, 6, 9} {
		without := hmc378IDs(PrioritizeObservationRecords(hmc378YieldLedger(0, 4), nil, nil, limit))
		with := hmc378IDs(PrioritizeObservationRecords(hmc378YieldLedger(3, 4), nil, nil, limit))
		if len(with) < len(without) || !reflect.DeepEqual(with[:len(without)], without) {
			t.Fatalf("limit %d: a yielded-seat disclosure displaced a record:\nwithout %v\nwith    %v", limit, without, with)
		}
		for _, id := range with[len(without):] {
			if !TraceObservationRankSeatYielded(hmc378YieldLedger(3, 4)[hmc378Index(t, hmc378YieldLedger(3, 4), id)]) {
				t.Fatalf("limit %d: only disclosures may fill the room left over, got %s", limit, id)
			}
		}
		if room := limit - len(without); len(with)-len(without) != min(room, 3) {
			t.Fatalf("limit %d: the disclosures fill exactly the room left over: %v", limit, with)
		}
	}
}

func hmc378Index(t *testing.T, records []ObservationRecord, id string) int {
	t.Helper()
	for i, record := range records {
		if record.ID == id {
			return i
		}
	}
	t.Fatalf("no record %s", id)
	return -1
}

func TestHMC378CoverageTopViewKeepsEveryRecordListedWithoutTheYieldedDisclosures(t *testing.T) {
	without := TraceObservationCoverageFromObservationRecords(hmc378YieldLedger(0, 7))
	with := TraceObservationCoverageFromObservationRecords(hmc378YieldLedger(3, 7))
	if len(without.TopObservations) == 0 || len(with.TopObservations) != len(without.TopObservations) {
		t.Fatalf("fixture: the top view must be full on both ledgers: %d / %d", len(without.TopObservations), len(with.TopObservations))
	}
	for i := range without.TopObservations {
		if with.TopObservations[i].ID != without.TopObservations[i].ID {
			t.Fatalf("top view position %d: %s became %s", i, without.TopObservations[i].ID, with.TopObservations[i].ID)
		}
	}
	for _, dimension := range with.Dimensions {
		for _, example := range dimension.Examples {
			for i := 0; i < 3; i++ {
				if example.ID == fmt.Sprintf("trace_query:publication-a#root_cause_rank:%d", 3+i) && len(dimension.Examples) == 3 {
					// The rank dimension has two other records: a disclosure
					// may stand third, behind both, never ahead of either.
					if dimension.Examples[2].ID != example.ID {
						t.Fatalf("a disclosure stands ahead of a record of its dimension: %+v", dimension.Examples)
					}
				}
			}
		}
	}
	if with.TotalRecords != without.TotalRecords+3 {
		t.Fatalf("the disclosures still count among the records: %d / %d", with.TotalRecords, without.TotalRecords)
	}
}

// The mark is private transport: it never reaches a compact prompt record.
func TestHMC378YieldedSeatMarkNeverReachesACompactPrompt(t *testing.T) {
	record := hmc378YieldRecord("trace_query:publication-a#root_cause_rank:3", "root_cause_background", "background", true)
	for _, note := range nativePresentationNoteRecord(record).RichNotes {
		if note == TraceNoteKeyRankSeatYielded+"=true" {
			t.Fatalf("the yielded-seat mark reached the compact prompt notes: %v", record.RichNotes)
		}
	}
	projected := ProjectObservationPromptRecords([]ObservationRecord{record}, nil, nil, ObservationPromptProjectionOptions{Limit: 1, NoteLimit: 8, PrincipalNoteLimit: 8})
	for _, p := range projected {
		for _, note := range p.Notes {
			if note == TraceNoteKeyRankSeatYielded+"=true" {
				t.Fatalf("the yielded-seat mark reached a projected prompt record: %v", p.Notes)
			}
		}
	}
}
