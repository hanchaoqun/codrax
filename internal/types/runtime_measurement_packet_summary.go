package types

import (
	"encoding/json"
	"strings"
)

func packetSummaryPredicate(predicate string) bool {
	switch predicate {
	case "packet_inventory_observation", "packet_flows_observation", "packet_dns_observation", "packet_tcp_handshakes_observation", "packet_tcp_overlaps_observation", "packet_tcp_first_byte_observation", "packet_tcp_throughput_observation":
		return true
	}
	return false
}

// PublishRuntimePacketSummaryIdentity is called only by the packet producer
// after complete execution and validation of its native payload and source.
// The payload includes the exact target (or its absence), all preview rows,
// omissions and native precision. Reuse the raw projection seal, including
// every note, through the same final source decoration as other measurements.
func PublishRuntimePacketSummaryIdentity(r ObservationRecord, generation string, native json.RawMessage) ObservationRecord {
	if !packetSummaryPredicate(r.Predicate) || !runtimeRawMeasurementValid(r) || generation == "" || !json.Valid(native) || string(native) == "null" {
		return r
	}
	raw := r.runtimeRawMeasurementPublication
	r.runtimeMeasurementFactIdentity = &runtimeMeasurementFactWitness{
		native: generation + "\x00" + runtimeSamplingDigest(native), projection: raw.projection, record: raw.digest,
	}
	return r
}

// Only the automatic summary can share display. Keep every observation,
// sibling selector, raw receipt and query authority independent. Packet
// queries use a prepared physical source, never a scheduler time window.
func qualifyRuntimePacketSummary(p *RuntimeMeasurementPublication, r ObservationRecord, original string, replay TraceQueryWindowReplayRef) {
	if !p.rawFacts || replay.preparedSource == nil {
		return
	}
	ref := replay.preparedSource.source
	if ref.generation == nil || ref.path != p.Source.Path || !ref.identity.Strong() {
		return
	}
	payload, ok := strings.CutPrefix(r.runtimeMeasurementFactIdentity.native, ref.identity.CacheToken()+"\x00")
	if !ok || payload == "" {
		return
	}
	canonical := *p
	canonical.ObservationID = ""
	canonical.Source.RawRef, canonical.Source.PayloadRef, canonical.Source.QueryScopeID = "", "", ""
	canonical.Tables = append([]RuntimeMeasurementTable(nil), p.Tables...)
	summary := -1
	for i, table := range p.Tables {
		if !table.HasNativeRawFacts() || table.MemberSet != nil || table.DisplayPopulation != nil || table.coverageScope != nil {
			return
		}
		canonical.Tables[i].ObservationID = ""
		if table.View == RuntimeMeasurementSummary && table.DefaultPresentation {
			summary = i
		}
	}
	if summary < 0 {
		return
	}
	key := runtimeSamplingDigest(struct {
		Original, Generation, Payload, Predicate string
		Publication                              RuntimeMeasurementPublication
	}{original, ref.identity.CacheToken(), payload, r.Predicate, canonical})
	if key != "" {
		p.Tables[summary].nativeFactIdentity = "packet-summary:" + key
	}
}
