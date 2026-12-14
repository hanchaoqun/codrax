package pcapinput

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestTCPFirstByteOrderAndScope(t *testing.T) {
	// Tagged IPv6, big endian, native nanoseconds. Both initial numbers
	// wrap; the initiator is the greater endpoint of the canonical tuple.
	a := hsPacket{iface: 8, vlan: 21, v6: true, reverse: true, flags: 2, seq: ^uint32(0)}
	b := hsPacket{iface: 8, vlan: 21, v6: true, flags: 18, seq: ^uint32(0)}
	c := hsPacket{iface: 8, vlan: 21, v6: true, reverse: true, flags: 16, data: PacketPrefixBytes + 1}
	ack := b
	ack.flags = 16
	ack.seq = b.seq + 1
	ack.ack = uint32(c.data)
	data := ack
	data.data = 4
	later := data
	later.seq = 9
	other := data
	other.iface++
	otherTag := data
	otherTag.vlan++
	// Data-bearing third ACK anchors the measurement; duplicate SYN+ACK,
	// control ACK and other capture domains do not restart it.
	body := captureBytes(binary.BigEndian, true, 276, 65535, a.frame(), b.frame(), c.frame(), b.frame(), other.frame(), otherTag.frame(), ack.frame(), later.frame(), later.frame(), data.frame(), data.frame())
	r, err := StreamTCPFirstByte(t.Context(), putCapture(t, body), 1)
	if err != nil || r.EligibleOpenings != 1 || r.TimeUnit != "nanoseconds" || r.WithFirstReverse != 1 || r.WithReverseStart != 1 || r.StartSeenLater != 1 {
		t.Fatal("lost capture boundaries", err)
	}
	five, seven := uint64(5), uint64(7)
	want := TCPFirstByte{SYNRecord: 1, SYNACKRecord: 2, ThirdACKRecord: 3, InitiatorData: &TCPDataPoint{Record: 3}, FirstReverse: &TCPDataPoint{Record: 8, StreamOffset: 9, FromInitiator: &five}, ReverseStreamStart: &TCPDataPoint{Record: 10, FromInitiator: &seven}}
	if !reflect.DeepEqual(r.Members, []TCPFirstByte{want}) {
		t.Fatal("first observed, peer start or initiator anchor changed")
	}
	// Deliberately reuse the SYN position rather than the first data
	// position. This late empty ACK must withdraw even valid prior rows.
	wrong := ack
	wrong.seq = b.seq
	if invalid, err := StreamTCPFirstByte(t.Context(), putCapture(t, hsCapture(a.frame(), b.frame(), c.frame(), data.frame(), wrong.frame())), 1); err != nil || invalid.TripleCount != 1 || invalid.ExcludedTriples != 1 || invalid.WithFirstReverse != 0 {
		t.Fatal("late contradictory sequence retained an opening", err)
	}
	// Equal clocks do not erase the physical order or turn a measured
	// zero interval into an unavailable interval.
	tied := hsCapture(a.frame(), b.frame(), c.frame(), data.frame())
	third := 24 + 2*16 + len(a.frame()) + len(b.frame())
	fourth := third + 16 + len(c.frame())
	copy(tied[fourth:fourth+8], tied[third:third+8])
	r, err = StreamTCPFirstByte(t.Context(), putCapture(t, tied), 1)
	if err != nil || r.WithFirstReverse != 1 || r.StartSeenLater != 0 || r.Members[0].FirstReverse.FromInitiator == nil || *r.Members[0].FirstReverse.FromInitiator != 0 {
		t.Fatal("clock tie became missing", err)
	}
}

func TestTCPFirstByteEarlierOrMissingData(t *testing.T) {
	a := hsPacket{iface: 2, flags: 2, seq: 40}
	b := hsPacket{iface: 2, flags: 18, seq: 80, ack: 41, reverse: true}
	c := hsPacket{iface: 2, flags: 16, seq: 41, ack: 81}
	f, r := c, hsPacket{iface: 2, flags: 16, seq: 81, ack: 41, reverse: true, data: 5}
	f.data = 6
	f.seq += 4 // First captured initiator data need not start at byte zero.
	check := func(seq ...hsPacket) TCPFirstByteResult {
		t.Helper()
		frames := [][]byte{a.frame(), b.frame(), c.frame()}
		for _, p := range seq {
			frames = append(frames, p.frame())
		}
		out, err := StreamTCPFirstByte(t.Context(), putCapture(t, hsCapture(frames...)), 64)
		if err != nil || out.EligibleOpenings != 1 {
			t.Fatal("no unique opening", err)
		}
		return out
	}
	prior := check(r, f, r)
	row := prior.Members[0]
	if prior.WithFirstReverse != 1 || prior.WithReverseStart != 0 || row.InitiatorData.StreamOffset != 4 || row.UnanchoredReverse.Record != 4 || row.ReverseStreamStart.Record != 4 || row.ReverseStreamStart.FromInitiator != nil || row.FirstReverse.Record != 6 {
		t.Fatal("promoted a retransmitted prefix to the start")
	}
	peer := check(r)
	if peer.WithInitiatorData != 0 || peer.WithFirstReverse != 0 || peer.Members[0].ReverseStreamStart.FromInitiator != nil {
		t.Fatal("invented an initiator")
	}
	only := check(c, f, c)
	if only.WithInitiatorData != 1 || only.WithFirstReverse != 0 || only.Members[0].FirstReverse != nil || only.Members[0].ReverseStreamStart != nil {
		t.Fatal("empty ACK counted as data")
	}
	r.seq++
	if gap := check(f, r); gap.WithFirstReverse != 1 || gap.WithReverseStart != 0 || gap.Members[0].ReverseStreamStart != nil {
		t.Fatal("invented missing stream prefix")
	}
	for _, flag := range []byte{17, 20} {
		end := c
		end.flags = flag
		if closed := check(f, end, r); closed.WithFirstReverse != 0 || closed.Members[0].CloseRecord != 5 {
			t.Fatal("bridged close")
		}
	}
	r.flags = 17
	if fin := check(f, r); fin.Members[0].CloseRecord != 5 || fin.WithFirstReverse != 1 {
		t.Fatal("lost FIN payload")
	}
}

func TestTCPFirstByteWithdrawalAndIdentity(t *testing.T) {
	a := hsPacket{iface: 2, flags: 2, seq: 40}
	b := hsPacket{iface: 2, flags: 18, seq: 80, ack: 41, reverse: true}
	c := hsPacket{iface: 2, flags: 16, seq: 41, ack: 81, data: 6}
	d := hsPacket{iface: 2, flags: 16, seq: 81, ack: 47, reverse: true, data: 3}
	base := hsCapture(a.frame(), b.frame(), c.frame(), d.frame())
	path := putCapture(t, base)
	r, err := StreamTCPFirstByte(t.Context(), path, 64)
	if err != nil || r.ValidateCurrentSource() != nil || r.WithReverseStart != 1 {
		t.Fatal("unbound result", err)
	}
	wire, err := json.Marshal(r)
	var decoded TCPFirstByteResult
	if err != nil || json.Unmarshal(wire, &decoded) != nil || decoded.ValidateCurrentSource() == nil {
		t.Fatal("wire became publication authority")
	}
	r.Members[0].FirstReverse.Record++
	if r.ValidateCurrentSource() == nil {
		t.Fatal("accepted mutation")
	}
	r.Members[0].FirstReverse.Record--
	if err := os.Rename(putCapture(t, base), path); err != nil {
		t.Fatal(err)
	}
	if r.ValidateCurrentSource() == nil {
		t.Fatal("accepted source replacement")
	}
	bad := d
	bad.data = 0
	bad.seq += 1 << 31
	for _, tc := range []struct {
		capture []byte
		triples uint64
	}{
		{hsCapture(a.frame(), b.frame(), c.frame(), d.frame(), a.frame()), 0},
		{hsCapture(d.frame(), a.frame(), b.frame(), c.frame(), d.frame()), 1},
		{hsCapture(a.frame(), b.frame(), c.frame(), d.frame(), bad.frame()), 1},
	} {
		out, err := StreamTCPFirstByte(t.Context(), putCapture(t, tc.capture), 1)
		if err != nil || out.TripleCount != tc.triples || out.ExcludedTriples != tc.triples || out.EligibleOpenings != 0 || out.WithFirstReverse != 0 || len(out.Members) != 0 {
			t.Fatal("ambiguous opening retained", err)
		}
	}
}

func TestTCPFirstByteIncompleteInput(t *testing.T) {
	a := hsPacket{iface: 1, flags: 2}
	b := hsPacket{iface: 1, flags: 18, ack: 1, reverse: true}
	c := hsPacket{iface: 1, flags: 16, seq: 1, ack: 1, data: 16}
	d := c
	d.reverse = true
	frames := [][]byte{a.frame(), b.frame(), c.frame(), d.frame()}
	base := hsCapture(frames...)
	// Directly exercise the shared data guard without a 262k-packet fixture.
	p := Packet{Ordinal: 1, CapturedBytes: uint32(len(frames[2]))}
	domain, transport := decodePacket(&p, 276, frames[2])
	full := tcpDataCapture{openings: make(handshakeCollector), conversations: make(map[*handshakeFlow]*tcpConversation), dataPackets: maxTCPDataSegments}
	if err := full.consume(p, domain, transport, 1000000); !errors.Is(err, errTCPDataBudget) {
		t.Fatal("late data escaped the shared segment budget")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := StreamTCPFirstByte(ctx, putCapture(t, base), 1); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost")
	}
	for _, bad := range [][]byte{
		append(base, 0), hsCapture(append(frames, d.frame()[:45])...),
		captureBytes(binary.LittleEndian, false, 101, 65535, a.frame()[20:]),
	} {
		r, err := StreamTCPFirstByte(t.Context(), putCapture(t, bad), 1)
		if err == nil || r.Status != "" || r.SourceSHA256 != "" || len(r.Members) != 0 {
			t.Fatal("partial result escaped")
		}
	}
	for i := 0; i < MaxFlowGroups; i++ {
		next := a
		next.iface = uint32(i + 2)
		frames = append(frames, next.frame())
	}
	if r, err := StreamTCPFirstByte(t.Context(), putCapture(t, hsCapture(frames...)), 1); !errors.Is(err, errHandshakeBudget) || r.Status != "" {
		t.Fatal("preview bypassed full flow budget")
	}
}

func TestTCPFirstByteRealCaptureIndependentOracle(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned original")
	}
	// Digest from independent physical SLL2 decoding, including both
	// initiator-only openings and all witnesses omitted by small previews.
	for _, limit := range []int{1, 4, 64} {
		r, err := StreamTCPFirstByte(t.Context(), path, limit)
		if err != nil || r.ValidateCurrentSource() != nil || r.SourceSHA256 != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" || r.OrderedSHA256 != "4394bd621d1ab274a096638d622afd374df5b3d52c0ffb8bdef8c5f2d87b2d37" ||
			r.PacketCount != 6101 || r.TCPPackets != 4336 || r.DataPackets != 1697 || r.TripleCount != 23 || r.ExcludedTriples != 0 || r.EligibleOpenings != 23 || r.WithInitiatorData != 23 || r.WithFirstReverse != 21 || r.WithReverseStart != 21 || r.StartSeenLater != 1 ||
			r.TimeUnit != "microseconds" || r.Shown != uint64(min(limit, 23)) || r.Omitted != 23-r.Shown || len(r.Members) != int(r.Shown) {
			t.Fatalf("capture/roster mismatch: openings=%d, digest=%s err=%v", r.EligibleOpenings, r.OrderedSHA256, err)
		}
		if limit == 64 {
			row := r.Members[6]
			if row.SYNRecord != 1259 || row.InitiatorData.Record != 1566 || row.FirstReverse.Record != 1570 || row.FirstReverse.StreamOffset != 2780 || row.ReverseStreamStart.Record != 1571 || row.ReverseStreamStart.StreamOffset != 0 || *row.FirstReverse.FromInitiator != 12174 || *row.ReverseStreamStart.FromInitiator != 12174 {
				t.Fatal("clock tie merged distinct physical observations")
			}
			for _, i := range []int{13, 16} {
				if row := r.Members[i]; row.InitiatorData == nil || row.FirstReverse != nil || row.ReverseStreamStart != nil {
					t.Fatal("missing peer data turned into zero")
				}
			}
		}
	}
}
