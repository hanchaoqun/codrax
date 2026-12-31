package pcapinput

import (
	"encoding/json"
	"testing"
)

func TestHMC462TCPIntervalRangeTiesAndMissing(t *testing.T) {
	zero, nonzero := uint64(0), ^uint64(0)
	early := &TCPDataPoint{Record: 11}
	var a, b, c handshakeFlow
	for _, f := range []*handshakeFlow{&a, &b, &c} {
		f.stage = observedTriple
	}
	a.member.SYNRecord, b.member.SYNRecord, c.member.SYNRecord = 1, 2, 3
	scan := tcpDataCapture{conversations: map[*handshakeFlow]*tcpConversation{
		&a: {first: 1}, &b: {first: 2}, &c: {first: 3},
	}}
	data := firstDataCollector{
		&b: {row: TCPFirstByte{InitiatorData: &TCPDataPoint{Record: 12}, FirstReverse: &TCPDataPoint{Record: 13, StreamOffset: 4, FromInitiator: &zero}, UnanchoredReverse: early, ReverseStreamStart: early}},
		&c: {row: TCPFirstByte{InitiatorData: &TCPDataPoint{Record: 14}, FirstReverse: &TCPDataPoint{Record: 15, StreamOffset: 8, FromInitiator: &zero}, ReverseStreamStart: &TCPDataPoint{Record: 16, FromInitiator: &nonzero}}},
	}
	r, err := data.result(t.Context(), "", 1, scan)
	if err != nil {
		t.Fatal(err)
	}
	reverse, start := r.IntervalRanges()
	if len(r.Members) != 1 || r.Members[0].FirstReverse != nil || reverse.Count != 2 || start.Count != 1 ||
		reverse.Min != (IntervalWitness{0, 2, 1}) || reverse.Max != reverse.Min ||
		start.Min != (IntervalWitness{nonzero, 3, 2}) || start.Max != start.Min {
		t.Fatalf("missing point, unseen extrema or clock tie mishandled: %+v %+v", reverse, start)
	}
	wire, err := json.Marshal(r)
	var restored TCPFirstByteResult
	if err != nil || json.Unmarshal(wire, &restored) != nil {
		t.Fatal("invalid public first-byte payload")
	}
	if x, y := restored.IntervalRanges(); x.Count != 0 || y.Count != 0 {
		t.Fatal("wire replay acquired private scan evidence")
	}
}
