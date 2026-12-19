package tracequery

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
)

const firstByteView436 = "packet_tcp_first_byte"

func TestHMC436PacketFirstByteDomain(t *testing.T) {
	catalog, err := TraceCapabilities(firstByteView436, true)
	c := ViewCapacityFor(firstByteView436)
	if err != nil || len(catalog.Views) != 1 || len(catalog.Metrics) != 1 || catalog.Metrics[0].ID != firstByteView436 ||
		!reflect.DeepEqual(catalog.Views[0].InputFormats, []string{"pcap"}) || !IsPacketView(firstByteView436) ||
		c.Execution != ExecutionStreamingPacket || c.DefaultLimit != pcapinput.DefaultLimit || c.MaxLimit != pcapinput.MaxLimit ||
		catalog.Views[0].Execution.CoordinateDomain != "packet_source_native_clock" {
		t.Fatal("missing streaming first byte domain", err)
	}
	guide := strings.Join(catalog.Views[0].Limitations, " ")
	for _, term := range []string{"first_reverse_after_initiator", "reverse_stream_start", "unanchored_reverse", "from_initiator", "application latency", "shown_openings"} {
		if !strings.Contains(guide, term) {
			t.Errorf("missing %q in %q", term, guide)
		}
	}
	q := Query{View: firstByteView436, TimeStart: 1, TimeEnd: 2}
	if !strings.Contains(strings.Join(Run(nil, q).Caveats, " "), "no indexed_run execution adapter") {
		t.Fatal("first byte view entered Trace index")
	}
	for _, stream := range hmc307TraceStreams() {
		got, err := stream.run(t.Context(), "", q)
		if err == nil || !strings.Contains(err.Error(), "requires a Trace-domain input view") || !reflect.DeepEqual(got, Result{}) {
			t.Errorf("%s accepted packet coordinates: %v", stream.name, err)
		}
	}
}

func TestHMC436PacketFirstBytePublicQuery(t *testing.T) {
	got, err := StreamPacketQuery(t.Context(), tcpCapture420(t, 3, 3, 3), firstByteView436, 1)
	if err != nil || got.ValidateCurrentSource() != nil || got.Payload.View != firstByteView436 {
		t.Fatal("missing first byte stream receipt", err)
	}
	r := got.Payload.PacketTCPFirstByte
	if r == nil || r.EligibleOpenings != 1 || len(r.Members) != 1 || r.Members[0].InitiatorData != nil || r.Members[0].FirstReverse != nil {
		t.Fatal("pure ACK became data or the opening disappeared")
	}
}

// Two independent interfaces: offset zero appears after a clock tie in
// the first opening and before the initiator anchor in the second.
func firstByteCapture436(t *testing.T) string {
	t.Helper()
	path := tcpCapture420(t, 3, 3, 3)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	body := bytes.Clone(raw[:24])
	for _, iface := range []byte{3, 4} {
		add := func(part int, seq byte, tick uint32) {
			start := 24 + part*76 + 16
			frame := bytes.Clone(raw[start : start+60])
			frame[7] = iface
			if seq != 0 {
				frame[23], frame[47], frame[53] = 41, seq, 16
				frame = append(frame, 1)
			}
			for _, word := range []uint32{400, tick, uint32(len(frame)), uint32(len(frame))} {
				body = binary.LittleEndian.AppendUint32(body, word)
			}
			body = append(body, frame...)
		}
		base := uint32(iface) * 10
		add(0, 0, base)
		add(1, 0, base+1)
		add(2, 0, base+2)
		if iface == 3 {
			add(2, 6, base+3)
			add(1, 14, base+3)
		} else {
			add(1, 10, base+3)
			add(2, 6, base+4)
		}
		add(1, 10, base+5)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHMC436PacketFirstByteReceipt(t *testing.T) {
	path := firstByteCapture436(t)
	for _, limit := range []int{1, 0, 64} {
		native, err := pcapinput.StreamTCPFirstByte(t.Context(), path, limit)
		if err != nil || native.EligibleOpenings != 2 || native.WithFirstReverse != 2 || native.WithReverseStart != 1 || native.StartSeenLater != 1 {
			t.Fatalf("native first data fixture: %+v %v", native, err)
		}
		got, err := StreamPacketQuery(t.Context(), path, firstByteView436, limit)
		if err != nil || got.ValidateCurrentSource() != nil || got.SourceVersionToken() == "" || got.SourceVersionToken() != native.SourceVersionToken() {
			t.Fatal("first data source binding", err)
		}
		raw, err := json.Marshal(got.Payload)
		var fields map[string]json.RawMessage
		want, _ := json.Marshal(native)
		if err != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 3 || got.Payload.SourcePath != path || !bytes.Equal(fields[firstByteView436], want) {
			t.Fatalf("wire changed: %s", raw)
		}
		r := got.Payload.PacketTCPFirstByte
		shown := 2
		if limit == 1 {
			shown = 1
		}
		if len(r.Members) != shown || r.Shown != uint64(shown) || r.Omitted != uint64(2-shown) {
			t.Fatal("limit changed totals or omitted count")
		}
		zero, two := uint64(0), uint64(2)
		if !reflect.DeepEqual(r.Members[0].FirstReverse, &pcapinput.TCPDataPoint{Record: 5, StreamOffset: 4, FromInitiator: &zero}) ||
			!reflect.DeepEqual(r.Members[0].ReverseStreamStart, &pcapinput.TCPDataPoint{Record: 6, FromInitiator: &two}) {
			t.Fatal("clock tie or later offset zero lost")
		}
		if shown == 2 {
			row := r.Members[1]
			early := &pcapinput.TCPDataPoint{Record: 10}
			if !reflect.DeepEqual(row.UnanchoredReverse, early) || !reflect.DeepEqual(row.ReverseStreamStart, early) ||
				row.FirstReverse == nil || row.FirstReverse.Record != 12 {
				t.Fatal("earlier reverse data promoted to an anchored observation")
			}
		}
		var restored PacketQueryResult
		if json.Unmarshal(raw, &restored.Payload) != nil || restored.ValidateCurrentSource() == nil || restored.SourceVersionToken() != "" ||
			restored.Payload.PacketTCPFirstByte.ValidateCurrentSource() == nil {
			t.Fatal("wire payload gained authority")
		}
		r.Members[0].FirstReverse.FromInitiator = nil
		if got.ValidateCurrentSource() == nil {
			t.Fatal("removing measured zero retained authority")
		}
	}
}

func TestHMC436PacketFirstByteRejectsUnsupportedScope(t *testing.T) {
	path := firstByteCapture436(t)
	ip := netip.MustParseAddr("192.0.2.1")
	for _, tc := range []struct {
		path   string
		limit  int
		target *netip.Addr
	}{{path, 1, &ip}, {path, -1, nil}, {path, 65, nil}, {hmc308Capture(t, nil), 1, nil}, {tcpCapture420(t, 0, 0, 0), 1, nil}} {
		q, err := StreamPacketQueryForTarget(t.Context(), tc.path, firstByteView436, tc.limit, tc.target)
		if err == nil || !reflect.DeepEqual(q, PacketQueryResult{}) {
			t.Fatal("unsupported scope acquired a result")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if q, err := StreamPacketQuery(ctx, path, firstByteView436, 1); !errors.Is(err, context.Canceled) || q.SourceVersionToken() != "" {
		t.Fatal("cancellation not propagated", err)
	}
}
