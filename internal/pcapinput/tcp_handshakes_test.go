package pcapinput

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"
)

// SLL2, optionally tagged, with either IP family. No sockets or live capture.
type hsPacket struct {
	reverse, v6 bool
	iface       uint32
	vlan        uint16
	flags       byte
	seq, ack    uint32
	data        int
}

func (s hsPacket) frame() []byte {
	size, proto := 20, uint16(0x0800)
	if s.v6 {
		size, proto = 40, 0x86dd
	}
	link := 20
	if s.vlan != 0 {
		link += 4
	}
	b := make([]byte, link+size+20+s.data)
	binary.BigEndian.PutUint32(b[4:8], s.iface)
	if s.vlan == 0 {
		binary.BigEndian.PutUint16(b[:2], proto)
	} else {
		binary.BigEndian.PutUint16(b[:2], 0x8100)
		binary.BigEndian.PutUint16(b[20:22], s.vlan)
		binary.BigEndian.PutUint16(b[22:24], proto)
	}
	src, dst := byte(1), byte(2)
	if s.reverse {
		src, dst = dst, src
	}
	ip, tcp := b[link:], b[link+size:]
	if s.v6 {
		ip[0], ip[6], ip[23], ip[39] = 0x60, 6, src, dst
		binary.BigEndian.PutUint16(ip[4:6], uint16(len(tcp)))
	} else {
		ip[0], ip[9], ip[15], ip[19] = 0x45, 6, src, dst
		binary.BigEndian.PutUint16(ip[2:4], uint16(len(ip)))
	}
	binary.BigEndian.PutUint16(tcp[:2], uint16(src)+1024)
	binary.BigEndian.PutUint16(tcp[2:4], uint16(dst)+1024)
	binary.BigEndian.PutUint32(tcp[4:8], s.seq)
	binary.BigEndian.PutUint32(tcp[8:12], s.ack)
	tcp[12], tcp[13] = 5<<4, s.flags
	return b
}

func hsCapture(frames ...[]byte) []byte {
	return captureBytes(binary.LittleEndian, false, 276, 65535, frames...)
}

func TestTCPHandshakesStrictPairing(t *testing.T) {
	a := hsPacket{iface: 3, flags: 2, seq: ^uint32(0)}
	b := hsPacket{iface: 3, flags: 0x12, seq: ^uint32(0), reverse: true}
	c := hsPacket{iface: 3, flags: 0x10, data: PacketPrefixBytes + 16}
	for _, tc := range []struct {
		name  string
		edit  func(*hsPacket, *hsPacket, *hsPacket)
		count uint64
	}{
		{"wrap_and_data", func(_, _, _ *hsPacket) {}, 1},
		{"IPv6_tagged", func(a, b, c *hsPacket) {
			for _, p := range []*hsPacket{a, b, c} {
				p.v6 = true
				p.vlan = 21
			}
		}, 1},
		{"wrong_interface", func(_, b, _ *hsPacket) { b.iface++ }, 0},
		{"wrong_vlan", func(_, b, _ *hsPacket) { b.vlan = 21 }, 0},
		{"wrong_family", func(_, b, _ *hsPacket) { b.v6 = true }, 0},
		{"wrong_reverse", func(_, b, _ *hsPacket) { b.reverse = false }, 0},
		{"wrong_return", func(_, _, c *hsPacket) { c.reverse = true }, 0},
		{"wrong_middle_ack", func(_, b, _ *hsPacket) { b.ack++ }, 0},
		{"wrong_last_ack", func(_, _, c *hsPacket) { c.ack++ }, 0},
		{"wrong_last_seq", func(_, _, c *hsPacket) { c.seq++ }, 0},
		{"initial_data", func(a, _, _ *hsPacket) { a.data++ }, 0},
		{"middle_data", func(_, b, _ *hsPacket) { b.data++ }, 0},
		{"FIN_middle", func(_, b, _ *hsPacket) { b.flags |= 1 }, 0},
		{"RST_third", func(_, _, c *hsPacket) { c.flags |= 4 }, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x, y, z := a, b, c
			tc.edit(&x, &y, &z)
			r, err := StreamTCPHandshakes(context.Background(), putCapture(t, hsCapture(x.frame(), y.frame(), z.frame())), 1)
			if err != nil || r.TripleCount != tc.count {
				t.Fatalf("count %d, err %v", r.TripleCount, err)
			}
		})
	}
	x, y, z := a.frame(), b.frame(), c.frame()
	before := c
	before.data = 0
	other := before
	other.iface++
	conflict := b
	conflict.seq++
	end := before
	end.flags = 0x14
	for _, tc := range []struct {
		name   string
		frames [][]byte
		count  uint64
	}{
		{"other_flow_does_not_intervene", [][]byte{x, other.frame(), y, z}, 1},
		{"same_flow_intervenes", [][]byte{x, before.frame(), y, z}, 0},
		{"late_same_syn_ack", [][]byte{x, y, z, y, end.frame()}, 1},
		{"late_conflicting_syn_ack", [][]byte{x, y, z, conflict.frame()}, 0},
		{"late_syn_after_closed", [][]byte{x, y, z, x}, 0},
		{"last_ack_alone", [][]byte{z}, 0},
		{"repeated_syn_before", [][]byte{x, x, y, z}, 0},
		{"unanswered", [][]byte{x, y}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := StreamTCPHandshakes(context.Background(), putCapture(t, hsCapture(tc.frames...)), 1)
			if err != nil || r.TripleCount != tc.count {
				t.Fatalf("count %d, err %v", r.TripleCount, err)
			}
		})
	}
}

func TestTCPHandshakesCaptureBoundaries(t *testing.T) {
	a := hsPacket{iface: 5, flags: 2, seq: 14}
	b := hsPacket{iface: 5, flags: 0x12, seq: 92, ack: 15, reverse: true}
	c := hsPacket{iface: 5, flags: 0x10, seq: 15, ack: 93}
	x, y, z := a.frame(), b.frame(), c.frame()
	base := hsCapture(x, y, z)
	order := binary.LittleEndian
	tsMiddle := 24 + 16 + len(x)
	mod := func(mut func([]byte)) []byte { d := bytes.Clone(base); mut(d); return d }
	short := a.frame()[:44] // Still has both TCP ports, not a complete header.
	f := a.frame()
	f[20+6] = 0x20 // Non-reassembled TCP fragment: no attributable transport key.
	wrongLen := a.frame()
	wrongLen[20+3]++
	for _, tc := range []struct {
		name  string
		body  []byte
		fails bool
	}{
		{"backward_timestamp", mod(func(d []byte) { order.PutUint32(d[tsMiddle+4:], 1) }), false},
		{"wire_truncated_syn", mod(func(d []byte) { order.PutUint32(d[24+12:], uint32(len(x)+1)) }), false},
		{"ip_declared_longer_than_cap", hsCapture(wrongLen, y, z), false},
		{"recognizable_truncated_intervening", hsCapture(x, short, y, z), false},
		{"recognizable_truncated_late", hsCapture(x, y, z, short), false},
		{"cannot_attribute_fragment", hsCapture(x, y, z, f), true},
		{"missing_interface_domain", captureBytes(order, false, 101, 65535, x[20:], y[20:], z[20:]), true},
		{"partial_after_triple", append(bytes.Clone(base), 0), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := StreamTCPHandshakes(context.Background(), putCapture(t, tc.body), 1)
			if (err != nil) != tc.fails || r.TripleCount != 0 || err != nil && r.Status == "complete" {
				t.Fatalf("status %s count %d err %v", r.Status, r.TripleCount, err)
			}
		})
	}
	path := putCapture(t, base)
	r, err := StreamTCPHandshakes(context.Background(), path, 1)
	if err != nil || r.ValidateCurrentSource() != nil || r.TripleCount != 1 || r.PacketCount != 3 || r.SourceSHA256 != fmt.Sprintf("%x", sha256.Sum256(base)) {
		t.Fatal("missing source-bound triple", err)
	}
	wire, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	// Safe public shape: even a caller forwarding the whole JSON cannot
	// accidentally include endpoint operands, a source path, or wire bytes.
	assertFields := func(body []byte, fields ...string) {
		t.Helper()
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(body, &obj); err != nil || len(obj) != len(fields) {
			t.Fatal("unexpected receipt shape", err)
		}
		for _, field := range fields {
			if _, ok := obj[field]; !ok {
				t.Fatalf("missing %s", field)
			}
		}
	}
	assertFields(wire, "view", "status", "scope", "time_unit", "source_sha256", "source_bytes", "packet_count", "triple_count", "shown_triples", "omitted_triples", "ordered_triplets_sha256", "members")
	member, _ := json.Marshal(r.Members[0])
	assertFields(member, "syn_record", "syn_ack_record", "third_ack_record", "syn_to_syn_ack", "syn_ack_to_third_ack", "syn_to_third_ack")
	var decoded TCPHandshakesResult
	if json.Unmarshal(wire, &decoded) != nil || decoded.ValidateCurrentSource() == nil {
		t.Fatal("wire became authority")
	}
	changed := r
	changed.TripleCount++
	if changed.ValidateCurrentSource() == nil {
		t.Fatal("changed content became authority")
	}
	if err := os.Rename(putCapture(t, base), path); err != nil {
		t.Fatal(err)
	}
	if r.ValidateCurrentSource() == nil {
		t.Fatal("source replacement undetected")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = StreamTCPHandshakes(ctx, path, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	t.Run("group_budget_includes_late_records", func(t *testing.T) {
		all := [][]byte{x, y, z}
		for i := 0; i < MaxFlowGroups; i++ {
			next := a
			next.iface = uint32(128 + i)
			all = append(all, next.frame())
		}
		r, err := StreamTCPHandshakes(t.Context(), putCapture(t, hsCapture(all...)), 1)
		if !errors.Is(err, errHandshakeBudget) || r.Status != "" || r.SourceSHA256 != "" {
			t.Fatal("published a bounded subset", err)
		}
	})
	t.Run("native_nanoseconds_and_IP_declared_extent", func(t *testing.T) {
		for _, p := range []*hsPacket{&a, &b, &c} {
			p.v6 = true
		}
		// Add an actual eight-byte IPv6 destination-options header before
		// TCP and link padding after the declared IP end. Neither is TCP data.
		extend := func(p hsPacket) []byte {
			f := p.frame()
			prev := binary.BigEndian.Uint16(f[24:26])
			binary.BigEndian.PutUint16(f[24:26], prev+8)
			f[26] = 60
			result := append(bytes.Clone(f[:60]), 6, 0, 0, 0, 0, 0, 0, 0)
			return append(append(result, f[60:]...), 0xdd, 0xcc)
		}
		src := captureBytes(binary.BigEndian, true, 276, 65535, extend(a), extend(b), extend(c))
		r, err := StreamTCPHandshakes(t.Context(), putCapture(t, src), 1)
		if err != nil || r.TimeUnit != "nanoseconds" || r.TripleCount != 1 || r.Members[0] != (TCPHandshake{1, 2, 3, 1, 1, 2}) {
			t.Fatal("incorrect IP extent or timestamp unit", err)
		}
	})
}

func TestTCPHandshakesRealCaptureIndependentOracle(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned original")
	}
	for _, limit := range []int{1, 4, 64} {
		r, err := StreamTCPHandshakes(context.Background(), path, limit)
		if err != nil {
			t.Fatal(err)
		}
		if r.Status != "complete" || r.TimeUnit != "microseconds" || r.PacketCount != 6101 || r.TripleCount != 23 || r.ShownTriples != uint64(min(23, limit)) || r.OmittedTriples != 23-r.ShownTriples || len(r.Members) != int(r.ShownTriples) || r.SourceSHA256 != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" || r.OrderedTripletsSHA256 != "f71a80622cec6d4e924d09abe17077b3f5545209d7b68d16692c33ad98d140b6" {
			t.Fatalf("unexpected receipt: records=%d count=%d shown=%d digest=%s", r.PacketCount, r.TripleCount, r.ShownTriples, r.OrderedTripletsSHA256)
		}
		if r.Members[0] != (TCPHandshake{40, 41, 208, 4051, 1005528, 1009579}) || r.ValidateCurrentSource() != nil {
			t.Fatal("first physical triple/source mismatch")
		}
	}
}
