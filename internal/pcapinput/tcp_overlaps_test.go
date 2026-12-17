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

func TestTCPOverlapsUnionAcrossWrapAndResegmentation(t *testing.T) {
	// The first data and the empty handshake ACK have identical sequence
	// numbers. Relative to that ACK the two data islands are [0,4), [8,12).
	a := hsPacket{iface: 4, flags: 2, seq: ^uint32(4)}
	b := hsPacket{iface: 4, flags: 0x12, seq: 50, ack: a.seq + 1, reverse: true}
	c := hsPacket{iface: 4, flags: 0x10, seq: a.seq + 1, ack: b.seq + 1}
	left, right, bridge := c, c, c
	left.data, left.flags = 4, 0x18
	right.seq, right.data = c.seq+8, 4
	bridge.seq, bridge.data = c.seq+2, 8
	// Reverse data uses the server sequence space. Its first segment is
	// carried on a packet without PSH, and repeats only itself.
	reverse := hsPacket{iface: 4, flags: 0x10, seq: b.seq + 1, ack: a.seq + 1, reverse: true, data: 17}
	base := captureBytes(binary.BigEndian, true, 276, 65535, a.frame(), b.frame(), c.frame(), left.frame(), right.frame(), reverse.frame(), bridge.frame(), reverse.frame(), bridge.frame())
	path := putCapture(t, base)
	want := []TCPOverlap{{7, 4, 3, 8, 4, 1}, {8, 6, 2, 17, 17, 1}, {9, 4, 5, 8, 8, 1}}
	r, err := StreamTCPOverlaps(t.Context(), path, 64)
	if err != nil || r.ValidateCurrentSource() != nil || r.TimeUnit != "nanoseconds" || r.DataPackets != 6 || r.DataBytes != 58 || r.OverlapPackets != 3 || r.RepeatedBytes != 29 || r.CandidatePackets != 3 || r.CandidateBytes != 29 || !slices.Equal(r.Members, want) {
		t.Fatalf("wrong union: %+v (%v)", r.Members, err)
	}
	short, err := StreamTCPOverlaps(t.Context(), path, 1)
	if err != nil || short.Shown != 1 || short.Omitted != 2 || !slices.Equal(short.Members, want[:1]) || short.OrderedSHA256 != r.OrderedSHA256 || short.RepeatedBytes != r.RepeatedBytes || short.CandidatePackets != 3 {
		t.Fatal("preview changed full result", err)
	}
	wire, err := json.Marshal(r)
	var decoded TCPOverlapsResult
	if err != nil || json.Unmarshal(wire, &decoded) != nil || decoded.ValidateCurrentSource() == nil {
		t.Fatal("wire result accepted as authority")
	}
	short.Members[0].PriorRecord++
	if short.ValidateCurrentSource() == nil {
		t.Fatal("member mutation accepted")
	}
	if err := os.Rename(putCapture(t, base), path); err != nil {
		t.Fatal(err)
	}
	if r.ValidateCurrentSource() == nil {
		t.Fatal("replacement accepted")
	}
}

func TestTCPOverlapsSeparationAndCandidateWithdrawal(t *testing.T) {
	a := hsPacket{iface: 1, flags: 2, seq: 44}
	b := hsPacket{iface: 1, flags: 0x12, seq: 44, ack: 45, reverse: true}
	data := hsPacket{iface: 1, flags: 0x10, seq: 45, ack: 45, data: PacketPrefixBytes + 1}
	syn, reply, body := a.frame(), b.frame(), data.frame()
	read := func(frames ...[]byte) TCPOverlapsResult {
		t.Helper()
		r, err := StreamTCPOverlaps(t.Context(), putCapture(t, hsCapture(frames...)), 1)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := read(syn, reply, body, body); r.CandidatePackets != 1 || r.CandidateBytes != uint64(data.data) || r.Members[0].PriorRecord != 3 {
		t.Fatal("data-bearing third ACK not counted")
	}
	for _, mut := range []func(*hsPacket){
		func(p *hsPacket) { p.iface++ },
		func(p *hsPacket) { p.vlan = 2 },
		func(p *hsPacket) { p.v6 = true },
		func(p *hsPacket) { p.reverse = true },
		func(p *hsPacket) { p.seq += uint32(p.data) }, // adjacent, no overlap
	} {
		next := data
		mut(&next)
		if r := read(body, next.frame()); r.OverlapPackets != 0 {
			t.Fatal("crossed domain or shared an endpoint")
		}
	}
	port := data.frame()
	port[41]++
	if r := read(body, port); r.OverlapPackets != 0 {
		t.Fatal("crossed port")
	}
	empty := data
	empty.data = 0
	for _, bits := range []byte{2, 0x11, 0x14} {
		control := empty
		control.flags = bits
		r := read(syn, reply, body, control.frame(), body, body)
		if r.OverlapPackets != 1 || r.CandidatePackets != 0 || r.Members[0].PriorRecord != 5 || r.Members[0].SYNRecord != 0 {
			t.Fatal("crossed a generation boundary or attributed a closed stream")
		}
	}
	reverse := empty
	reverse.reverse = true
	reverse.ack--
	for _, frames := range [][][]byte{
		{body, body},
		{empty.frame(), syn, reply, body, body},
		{syn, reply, body, body, syn},
		{syn, reply, body, body, reverse.frame()},
	} {
		r := read(frames...)
		if r.OverlapPackets != 1 || r.CandidatePackets != 0 || r.CandidateBytes != 0 || r.Members[0].SYNRecord != 0 {
			t.Fatal("ambiguous opening authorized a candidate")
		}
	}
}

func TestTCPOverlapsFailClosed(t *testing.T) {
	data := hsPacket{iface: 2, flags: 0x10, seq: 100, data: 64}
	body := data.frame()
	far := data
	far.seq += 1 << 31
	badClock := hsCapture(body, body, body)
	binary.LittleEndian.PutUint32(badClock[24+2*(16+len(body))+4:], 0)
	fragment := data.frame()
	fragment[26] = 0x20
	for _, capture := range [][]byte{
		badClock, hsCapture(body, body, fragment), hsCapture(body, body, far.frame()),
		hsCapture(body, body, body[:50]), append(hsCapture(body, body), 0),
		captureBytes(binary.LittleEndian, false, 101, 65535, body[20:]),
	} {
		r, err := StreamTCPOverlaps(t.Context(), putCapture(t, capture), 1)
		if err == nil || r.Status != "" || r.SourceSHA256 != "" || r.OverlapPackets != 0 {
			t.Fatal("partial evidence published")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := StreamTCPOverlaps(ctx, putCapture(t, hsCapture(body)), 1); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost")
	}
	// Budget is shared across streams; a late overflow may not yield a
	// successful prefix. Exercise the guard without a giant capture.
	s := tcpDirection{flow: &handshakeFlow{}, segments: []tcpSegment{{1, 1, 1, 2}, {2, 2, 2, 2}}}
	budget := 3
	if err := s.collect(t.Context(), &tcpConversation{}, &budget, &TCPOverlapsResult{}); !errors.Is(err, errOverlapBudget) {
		t.Fatal("overlap work budget ignored")
	}
}

func TestTCPOverlapsRealCaptureIndependentOracle(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned original")
	}
	// Independent physical-record decoder with a per-byte first-owner
	// dictionary. Roster hash covers all records, not just the preview.
	for _, limit := range []int{1, 4, 64} {
		r, err := StreamTCPOverlaps(t.Context(), path, limit)
		if err != nil {
			t.Fatal(err)
		}
		if r.ValidateCurrentSource() != nil || r.SourceSHA256 != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" || r.OrderedSHA256 != "aa11b842a4735f5fcbb05570442696d352d1690e2f0882b0dc9433fdd9c557d6" ||
			r.PacketCount != 6101 || r.TCPPackets != 4336 || r.DataPackets != 1697 || r.DataBytes != 2010430 || r.OverlapPackets != 35 || r.RepeatedBytes != 23730 || r.CandidatePackets != 7 || r.CandidateBytes != 5205 ||
			r.Shown != uint64(min(limit, 35)) || len(r.Members) != int(r.Shown) || r.Omitted != 35-r.Shown || r.TimeUnit != "microseconds" || r.Members[0] != (TCPOverlap{286, 95, 1002239, 62, 62, 0}) {
			t.Fatalf("mismatch: overlaps %d, candidates %d, digest %s", r.OverlapPackets, r.CandidatePackets, r.OrderedSHA256)
		}
		if limit == 64 && !slices.Contains(r.Members, TCPOverlap{2658, 1864, 3394423, 62, 62, 1231}) {
			t.Fatal("verified opening missing from candidate")
		}
	}
}
