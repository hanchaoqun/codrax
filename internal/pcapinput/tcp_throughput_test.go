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

// Set times explicitly so exact window boundaries, ties, and gaps are
// exercised at native resolution rather than after conversion to seconds.
func throughputCapture(nano bool, ticks []uint64, packets ...hsPacket) []byte {
	var order binary.ByteOrder = binary.LittleEndian
	scale := uint64(1_000_000)
	if nano {
		order, scale = binary.BigEndian, 1_000_000_000
	}
	frames := make([][]byte, len(packets))
	for i := range packets {
		frames[i] = packets[i].frame()
	}
	body := captureBytes(order, nano, 276, 65535, frames...)
	offset := 24
	for i, tick := range ticks {
		order.PutUint32(body[offset:], uint32(tick/scale))
		order.PutUint32(body[offset+4:], uint32(tick%scale))
		offset += 16 + len(frames[i])
	}
	return body
}

func TestTCPThroughputDirectionAndCrossWindowUnion(t *testing.T) {
	a := hsPacket{iface: 8, vlan: 21, v6: true, reverse: true, flags: tcpSYN, seq: ^uint32(4)}
	b := hsPacket{iface: 8, vlan: 21, v6: true, flags: tcpSYN | tcpACK, seq: a.seq, ack: a.seq + 1}
	c := a
	c.flags, c.seq, c.ack, c.data = tcpACK, a.seq+1, b.seq+1, 4
	right, bridge := c, c
	right.seq += 8
	bridge.seq, bridge.data = c.seq+2, 8
	peer := c
	peer.reverse, peer.flags = false, tcpFIN|tcpACK
	// Data islands [0,4) and [8,12) wrap the sequence space. The next
	// window bridges them twice. Opposite direction and data after FIN
	// must not be subtracted from either island.
	ticks := []uint64{0, 1, 3, 5_000_000_002, 5_000_000_003, 5_000_000_003, 5_500_000_003, 6_000_000_003}
	path := putCapture(t, throughputCapture(true, ticks, a, b, c, right, bridge, bridge, peer, c))
	r, err := StreamTCPThroughput(t.Context(), path, 64)
	if err != nil || r.ValidateCurrentSource() != nil || r.TimeUnit != "nanoseconds" || r.WindowWidth != 5_000_000_000 ||
		r.WindowCount != 2 || r.ObservedSpan != 6_000_000_000 || r.DataBytes != 32 || r.RepeatedBytes != 12 || r.DistinctBytes != 20 {
		t.Fatal("wrong population, sequence union or time basis", err)
	}
	first, last := r.Members[0], r.Members[1]
	if first.Initiator.DataPackets != 2 || first.Initiator.DataBytes != 8 || *first.Initiator.DistinctKbps != .0128 ||
		last.StartOffset != r.WindowWidth || last.ObservedDuration != 1_000_000_000 || last.Initiator.DataPackets != 2 ||
		last.Initiator.DataBytes != 16 || last.Initiator.DistinctBytes != 4 || *last.Initiator.PayloadKbps != .128 ||
		*last.Initiator.DistinctKbps != .032 || last.Peer.DistinctBytes != 4 || last.Unattributed.DistinctBytes != 4 {
		t.Fatalf("wrong boundary or direction: %+v", r.Members)
	}
	short, err := StreamTCPThroughput(t.Context(), path, 1)
	if err != nil || short.Shown != 1 || short.Omitted != 1 || short.OrderedSHA256 != r.OrderedSHA256 ||
		!reflect.DeepEqual(short.Members, r.Members[:1]) || short.RepeatedBytes != r.RepeatedBytes {
		t.Fatal("preview changed population")
	}
}

func TestTCPThroughputTimingAndWithdrawal(t *testing.T) {
	a := hsPacket{iface: 1, flags: tcpSYN}
	b := hsPacket{iface: 1, flags: tcpSYN | tcpACK, ack: 1, reverse: true}
	c := hsPacket{iface: 1, flags: tcpACK, seq: 1, ack: 1, data: 5}
	other := c
	other.iface++
	read := func(ticks []uint64, packets ...hsPacket) TCPThroughputResult {
		t.Helper()
		r, err := StreamTCPThroughput(t.Context(), putCapture(t, throughputCapture(false, ticks, packets...)), 64)
		if err != nil || r.ValidateCurrentSource() != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := read([]uint64{1, 2}, a, b); r.WindowCount != 0 || r.Members == nil || len(r.Members) != 0 {
		t.Fatal("invented a window without data")
	}
	if r := read([]uint64{0, 1, 2, 2}, a, b, c, c); r.WindowCount != 1 || r.ObservedSpan != 0 ||
		r.Members[0].Initiator.DistinctBytes != 5 || r.Members[0].Initiator.PayloadKbps != nil || r.Members[0].Peer.DistinctKbps != nil {
		t.Fatal("clock tie divided by zero or lost data")
	}
	// An earlier timestamp on another interface determines the origin.
	// Its sequence numbers are independent; an unrelated control packet
	// may not extend the denominator. Later SYN withdraws the opening.
	r := read([]uint64{0, 1, 10_000_002, 2, 12_000_002}, a, b, c, other, a)
	if r.WindowCount != 3 || r.ObservedSpan != 10_000_000 || r.RepeatedBytes != 0 ||
		r.Members[0].Unattributed.DataBytes != 5 || r.Members[1].ObservedDuration != 5_000_000 ||
		*r.Members[1].Unattributed.PayloadKbps != 0 || r.Members[2].ObservedDuration != 0 ||
		r.Members[2].Initiator.DataPackets != 0 || r.Members[2].Unattributed.DataBytes != 5 ||
		r.Members[2].Unattributed.PayloadKbps != nil || r.Members[2].Unattributed.DistinctKbps != nil {
		t.Fatal("merged sources, invented a tail, dropped a gap or retained withdrawn role")
	}
}

func TestTCPThroughputIdentityAndFailure(t *testing.T) {
	d := hsPacket{iface: 2, flags: tcpACK, data: 20}
	base := throughputCapture(false, []uint64{0, 1}, d, d)
	path := putCapture(t, base)
	r, err := StreamTCPThroughput(t.Context(), path, 1)
	if err != nil || r.ValidateCurrentSource() != nil || r.RepeatedBytes != 20 {
		t.Fatal("unsafe receipt", err)
	}
	wire, err := json.Marshal(r)
	var decoded TCPThroughputResult
	if err != nil || json.Unmarshal(wire, &decoded) != nil || decoded.ValidateCurrentSource() == nil {
		t.Fatal("unbound receipt validated")
	}
	r.Members[0].Unattributed.DataBytes++
	if r.ValidateCurrentSource() == nil {
		t.Fatal("mutated receipt validated")
	}
	r.Members[0].Unattributed.DataBytes--
	if err := os.Rename(putCapture(t, base), path); err != nil {
		t.Fatal(err)
	}
	if r.ValidateCurrentSource() == nil {
		t.Fatal("replaced source validated")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := StreamTCPThroughput(ctx, path, 1); !errors.Is(err, context.Canceled) {
		t.Fatal("lost cancellation")
	}
	far := d
	far.seq += 1 << 31
	for _, bad := range []struct {
		body []byte
		want error
	}{
		{throughputCapture(false, []uint64{0, 5_000_000 * maxTCPThroughputWindows}, d, d), errThroughputBudget},
		{throughputCapture(false, []uint64{2, 1}, d, d), errHandshakeUnknown},
		{throughputCapture(false, []uint64{0, 1}, d, far), errOverlapSequence},
		{append(base, 0), nil},
	} {
		r, err := StreamTCPThroughput(t.Context(), putCapture(t, bad.body), 1)
		if err == nil || bad.want != nil && !errors.Is(err, bad.want) || r.Status != "" || r.Members != nil || r.SourceSHA256 != "" {
			t.Fatal("unexpected error or prefix publication", err)
		}
	}
}

func TestTCPThroughputRealCaptureIndependentOracle(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned original")
	}
	// Independent SLL2 decoding counts 5,838 bytes repeated across
	// windows, including unattributed traffic. The full digest covers
	// all three groups in each window and both rates at native precision.
	for _, limit := range []int{1, 4, 64} {
		r, err := StreamTCPThroughput(t.Context(), path, limit)
		if err != nil || r.ValidateCurrentSource() != nil ||
			r.SourceSHA256 != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" ||
			r.OrderedSHA256 != "bb6c2a8fc1cac7031249b116900fd5c90046b753374303f85ff1874141941ebe" ||
			r.PacketCount != 6101 || r.TCPPackets != 4336 || r.DataPackets != 1697 || r.DataBytes != 2010430 ||
			r.RepeatedBytes != 23730 || r.DistinctBytes != 1986700 || r.TimeUnit != "microseconds" || r.WindowWidth != 5000000 ||
			r.ObservedSpan != 29377304 || r.WindowCount != 6 || r.Shown != uint64(min(limit, 6)) || r.Omitted != 6-r.Shown || len(r.Members) != int(r.Shown) {
			t.Fatalf("capture mismatch: windows=%d digest=%s err=%v", r.WindowCount, r.OrderedSHA256, err)
		}
		if limit == 64 {
			var totals [3][3]uint64
			for _, w := range r.Members {
				for i, group := range []TCPDataRate{w.Initiator, w.Peer, w.Unattributed} {
					totals[i][0] += group.DataPackets
					totals[i][1] += group.DataBytes
					totals[i][2] += group.RepeatedBytes
				}
			}
			if r.Members[5].ObservedDuration != 4377304 || totals != [3][3]uint64{{185, 188641, 0}, {140, 135561, 5205}, {1372, 1686228, 18525}} {
				t.Fatal("wrong direction totals or final duration")
			}
		}
	}
}
