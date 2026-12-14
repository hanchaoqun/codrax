package pcapinput

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
)

func latePackets() (syn, reply, anchor, fin, start, confirm hsPacket) {
	// IPv6 and tagged, greater canonical endpoint initiates, both spaces
	// wrap within the sequence under test. Data-bearing third ACK.
	syn = hsPacket{v6: true, iface: 8, vlan: 12, reverse: true, flags: 2, seq: ^uint32(1)}
	reply = hsPacket{v6: true, iface: 8, vlan: 12, flags: 18, seq: ^uint32(3), ack: syn.seq + 1}
	anchor = syn
	anchor.seq, anchor.ack, anchor.flags, anchor.data = syn.seq+1, reply.seq+1, 16, 8
	fin = reply
	fin.seq, fin.ack, fin.flags = reply.seq+1+9, anchor.seq+8, 17
	start = fin
	start.seq, start.flags, start.data = reply.seq+1, 16, 6
	confirm = anchor
	confirm.seq, confirm.ack, confirm.data = anchor.seq+8, fin.seq+1, 0
	return
}

func lateCapture(packets ...hsPacket) []byte {
	var frames [][]byte
	for _, p := range packets {
		frames = append(frames, p.frame())
	}
	return captureBytes(binary.BigEndian, true, 276, 65535, frames...)
}

func TestTCPLateStartsOrderAndIsolation(t *testing.T) {
	syn, reply, anchor, fin, start, confirm := latePackets()
	confirm.flags = 17
	other := start
	other.vlan++
	mid := confirm
	mid.flags, mid.ack = 16, anchor.ack
	partial := start
	partial.seq += 6
	partial.data = 3
	reset := fin
	reset.flags = 4
	path := putCapture(t, lateCapture(syn, reply, anchor, reply, partial, fin, other, fin, start, start, mid, confirm, reset))
	late, err := StreamTCPLateStarts(t.Context(), path, 1)
	if err != nil || late.ValidateCurrentSource() != nil || late.TimeUnit != "nanoseconds" || late.LateStartCount != 1 || late.Shown != 1 || late.Omitted != 0 {
		t.Fatal("missing delayed start", err)
	}
	want := TCPLateStart{
		SYNRecord: 1, SYNACKRecord: 2, ThirdACKRecord: 3,
		InitiatorRecord: 3, InitiatorBytes: 8,
		ReverseFINRecord: 6, ReverseFINOffset: 9, InitiatorToFIN: 3,
		ReverseStartRecord: 9, ReverseBytes: 6, InitiatorToStart: 6,
		ConfirmationRecord: 12, ConfirmationOffset: 10, InitiatorToConfirmation: 9,
	}
	if !slices.Equal(late.Members, []TCPLateStart{want}) {
		t.Fatal("lost record order, wrap or interval", late.Members)
	}
	old, err := StreamTCPFirstByte(t.Context(), path, 1)
	if err != nil || old.OrderedSHA256 != late.OrderedOpeningsSHA256 || old.WithReverseStart != 0 || old.Members[0].CloseRecord != 6 || old.Members[0].FirstReverse.Record != 5 {
		t.Fatal("late start altered standard roster", err)
	}
}

func TestTCPLateStartsRejectContradictions(t *testing.T) {
	syn, reply, anchor, fin, start, confirm := latePackets()
	empty := anchor
	empty.data = 0
	badFIN := fin
	badFIN.data = 1
	wrongSide := confirm
	wrongSide.flags = 17
	wrongSide.ack = anchor.ack
	overrun := start
	overrun.data = 10
	gap := start
	gap.seq++
	badAck := confirm
	badAck.ack++
	short := confirm
	short.ack--
	noACK := confirm
	noACK.flags = 0
	other := confirm
	other.iface++
	peer := confirm
	peer.reverse = !peer.reverse
	peer.seq = start.seq
	outside := start
	outside.seq += 1 << 31
	wrongSeq := confirm
	wrongSeq.seq = anchor.seq - 1
	different := fin
	different.seq++
	reset := fin
	reset.flags = 4
	for name, seq := range map[string][]hsPacket{
		"no_anchor":                 {empty, fin, start, confirm},
		"late_anchor":               {empty, fin, anchor, start, confirm},
		"prior_start":               {anchor, start, fin, start, confirm},
		"prior_unanchored":          {empty, start, anchor, fin, start, confirm},
		"prior_overrun":             {anchor, overrun, fin, start, confirm},
		"wrong_close":               {anchor, wrongSide, fin, start, confirm},
		"fin_payload":               {anchor, badFIN, start, confirm},
		"no_prefix":                 {anchor, fin, gap, confirm},
		"past_fin":                  {anchor, fin, overrun, confirm},
		"changed_fin":               {anchor, fin, start, different, confirm},
		"late_overrun":              {anchor, fin, start, overrun, confirm},
		"half_space":                {anchor, fin, outside, start, confirm},
		"wrong_sequence":            {anchor, fin, start, wrongSeq, confirm},
		"before_fin_ack":            {anchor, fin, start, short},
		"past_fin_ack":              {anchor, fin, start, badAck, confirm},
		"early_ack_only":            {anchor, fin, confirm, start},
		"no_ack":                    {anchor, fin, start},
		"ack_bit_missing":           {anchor, fin, start, noACK},
		"wrong_direction":           {anchor, fin, start, peer},
		"wrong_interface":           {anchor, fin, start, other},
		"reset_first":               {anchor, reset, fin, start, confirm},
		"reset_before_start":        {anchor, fin, reset, start, confirm},
		"reset_before_confirmation": {anchor, fin, start, reset, confirm},
		"reopened":                  {anchor, fin, start, confirm, syn},
	} {
		t.Run(name, func(t *testing.T) {
			path := putCapture(t, lateCapture(append([]hsPacket{syn, reply}, seq...)...))
			r, err := StreamTCPLateStarts(t.Context(), path, 1)
			if err != nil || r.LateStartCount != 0 || r.Members == nil || len(r.Members) != 0 {
				t.Fatal("ambiguous witness retained", err)
			}
			old, err := StreamTCPFirstByte(t.Context(), path, 1)
			if err != nil || old.TripleCount != r.TripleCount || old.OrderedSHA256 != r.OrderedOpeningsSHA256 {
				t.Fatal("baseline changed", err)
			}
		})
	}
}

func TestTCPLateStartsSourceAndFailure(t *testing.T) {
	body := lateCapture(latePackets())
	path := putCapture(t, body)
	r, err := StreamTCPLateStarts(t.Context(), path, 1)
	if err != nil || r.ValidateCurrentSource() != nil || len(r.Members) != 1 {
		t.Fatal("unbound result", err)
	}
	var decoded TCPLateStartsResult
	wire, err := json.Marshal(r)
	if err != nil || json.Unmarshal(wire, &decoded) != nil || decoded.ValidateCurrentSource() == nil {
		t.Fatal("wire became publication authority")
	}
	r.Members[0].ConfirmationRecord++
	if r.ValidateCurrentSource() == nil {
		t.Fatal("accepted changed evidence")
	}
	r.Members[0].ConfirmationRecord--
	if err := os.Rename(putCapture(t, body), path); err != nil {
		t.Fatal(err)
	}
	if r.ValidateCurrentSource() == nil {
		t.Fatal("accepted source replacement")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := StreamTCPLateStarts(ctx, path, 1); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost")
	}
	if r, err := StreamTCPLateStarts(t.Context(), putCapture(t, append(body, 0)), 1); err == nil || r.Status != "" || r.SourceSHA256 != "" || len(r.Members) != 0 {
		t.Fatal("partial result escaped")
	}
}

func TestTCPLateStartsRealCaptureIndependentOracle(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned original")
	}
	// Derived independently by decoding SLL2 records, not by reading a
	// product export. Both records have clock ties and an intermediate ACK.
	want := []TCPLateStart{
		{SYNRecord: 2194, SYNACKRecord: 2199, ThirdACKRecord: 2415, InitiatorRecord: 2545, InitiatorBytes: 234,
			ReverseFINRecord: 2553, ReverseFINOffset: 147, InitiatorToFIN: 24570,
			ReverseStartRecord: 2554, ReverseBytes: 147, InitiatorToStart: 24570,
			ConfirmationRecord: 2779, ConfirmationOffset: 148, InitiatorToConfirmation: 1034656},
		{SYNRecord: 4218, SYNACKRecord: 4227, ThirdACKRecord: 4486, InitiatorRecord: 4681, InitiatorBytes: 234,
			ReverseFINRecord: 4686, ReverseFINOffset: 147, InitiatorToFIN: 23440,
			ReverseStartRecord: 4687, ReverseBytes: 147, InitiatorToStart: 23440,
			ConfirmationRecord: 4866, ConfirmationOffset: 148, InitiatorToConfirmation: 1033305},
	}
	for _, limit := range []int{1, 4, 64} {
		r, err := StreamTCPLateStarts(t.Context(), path, limit)
		if err != nil || r.ValidateCurrentSource() != nil || r.View != "tcp_late_stream_starts" || r.Status != "complete" || r.TimeUnit != "microseconds" ||
			r.SourceSHA256 != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" || r.SourceBytes != 3499182 ||
			r.PacketCount != 6101 || r.TCPPackets != 4336 || r.DataPackets != 1697 || r.TripleCount != 23 || r.EligibleOpenings != 23 || r.ExcludedTriples != 0 ||
			r.OrderedOpeningsSHA256 != "4394bd621d1ab274a096638d622afd374df5b3d52c0ffb8bdef8c5f2d87b2d37" ||
			r.OrderedSHA256 != "040298d2507f22a4f4e0eff2fac439e9155eac1ad61a2473a87bf8e61c7bb4af" ||
			r.LateStartCount != 2 || r.Shown != uint64(min(limit, 2)) || r.Omitted != 2-r.Shown || !slices.Equal(r.Members, want[:min(limit, 2)]) {
			t.Fatalf("capture/roster mismatch: late starts=%d digest=%s err=%v", r.LateStartCount, r.OrderedSHA256, err)
		}
	}
}
