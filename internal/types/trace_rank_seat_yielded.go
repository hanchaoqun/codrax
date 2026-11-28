package types

import "strings"

// TraceObservationRankSeatYielded reports whether a deterministic trace-query
// record is the record of a rank row that yielded its board seat at the cap
// and is published without an ordinal (TraceNoteKeyRankSeatYielded, minted
// only by the rank-record producer from the engine's own decision).
//
// Such a record is a disclosure: the rank engine places it behind every other
// row of its board and at the last record positions, so that publishing it
// moves no row that was published without it. A bounded consumer of the
// ledger keeps the same promise by placing these records behind every record
// it listed without them, or by leaving them out; it never decides from a
// name, a claim key or a value.
func TraceObservationRankSeatYielded(record ObservationRecord) bool {
	if record.Origin != AnswerEvidenceOriginRuntimeArtifact ||
		!RuntimeObservationProducerIsDeterministicQuery(record.Producer) {
		return false
	}
	want := TraceNoteKeyRankSeatYielded + "=true"
	for _, note := range record.RichNotes {
		if strings.TrimSpace(note) == want {
			return true
		}
	}
	return false
}

// partitionTraceRankSeatYielded splits records into the records listed
// without any yielded-seat disclosure and the disclosures, each in its
// incoming order. With no disclosure, listed is records itself.
func partitionTraceRankSeatYielded(records []ObservationRecord) (listed, disclosures []ObservationRecord) {
	first := -1
	for i := range records {
		if TraceObservationRankSeatYielded(records[i]) {
			first = i
			break
		}
	}
	if first < 0 {
		return records, nil
	}
	listed = append(make([]ObservationRecord, 0, len(records)), records[:first]...)
	for _, record := range records[first:] {
		if TraceObservationRankSeatYielded(record) {
			disclosures = append(disclosures, record)
		} else {
			listed = append(listed, record)
		}
	}
	return listed, disclosures
}
