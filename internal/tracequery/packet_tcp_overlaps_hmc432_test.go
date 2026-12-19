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

const overlapView432 = "packet_tcp_overlaps"

// Append partially overlapping data to the public three-packet fixture.
// The last two records repeat on a different interface without an opening.
func overlapCapture432(t *testing.T) string {
	t.Helper()
	path := tcpCapture420(t, 3, 3, 3)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ack := b[len(b)-60:]
	for i, seq := range []byte{6, 8, 6, 6} {
		frame := append(bytes.Clone(ack), 1, 2, 3, 4)
		frame[23], frame[47] = 44, seq
		if i >= 2 {
			frame[7] = 4
		}
		for _, word := range []uint32{400, uint32(i + 3), 64, 64} {
			b = binary.LittleEndian.AppendUint32(b, word)
		}
		b = append(b, frame...)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHMC432PacketOverlapsDomain(t *testing.T) {
	catalog, err := TraceCapabilities(overlapView432, true)
	c := ViewCapacityFor(overlapView432)
	if err != nil || len(catalog.Views) != 1 || len(catalog.Metrics) != 1 || catalog.Metrics[0].ID != overlapView432 ||
		!reflect.DeepEqual(catalog.Views[0].InputFormats, []string{"pcap"}) || !IsPacketView(overlapView432) ||
		c.Execution != ExecutionStreamingPacket || c.DefaultLimit != pcapinput.DefaultLimit || c.MaxLimit != pcapinput.MaxLimit ||
		catalog.Views[0].Execution.CoordinateDomain != "packet_source_native_clock" {
		t.Fatal("missing native streaming overlaps domain", err)
	}
	guide := strings.Join(catalog.Views[0].Limitations, " ")
	for _, term := range []string{"candidate_syn_record", "time_unit", "not proof of retransmission or packet loss", "shown_overlaps"} {
		if !strings.Contains(guide, term) {
			t.Errorf("missing %q in %q", term, guide)
		}
	}
	q := Query{View: overlapView432, TimeStart: 1, TimeEnd: 2}
	if !strings.Contains(strings.Join(Run(nil, q).Caveats, " "), "no indexed_run execution adapter") {
		t.Fatal("overlap view entered Trace index")
	}
	for _, stream := range hmc307TraceStreams() {
		got, err := stream.run(t.Context(), "", q)
		if err == nil || !strings.Contains(err.Error(), "requires a Trace-domain input view") || !reflect.DeepEqual(got, Result{}) {
			t.Errorf("%s accepted packet coordinates: %v", stream.name, err)
		}
	}
}

func TestHMC432PacketOverlapsPublicReceipt(t *testing.T) {
	path := overlapCapture432(t)
	for _, limit := range []int{1, 0, 64} {
		native, err := pcapinput.StreamTCPOverlaps(t.Context(), path, limit)
		shown := 2
		if limit == 1 {
			shown = 1
		}
		if err != nil || native.OverlapPackets != 2 || native.RepeatedBytes != 6 || native.CandidatePackets != 1 || native.CandidateBytes != 2 ||
			len(native.Members) != shown || native.Shown != uint64(shown) || native.Omitted != uint64(2-shown) ||
			native.Members[0] != (pcapinput.TCPOverlap{Record: 5, PriorRecord: 4, Elapsed: 1, PayloadBytes: 4, RepeatedBytes: 2, SYNRecord: 1}) {
			t.Fatalf("fixture lost candidate distinction: %+v %v", native, err)
		}
		got, err := StreamPacketQuery(t.Context(), path, overlapView432, limit)
		if err != nil || got.ValidateCurrentSource() != nil || got.SourceVersionToken() == "" || got.SourceVersionToken() != native.SourceVersionToken() {
			t.Fatal("missing native source authority", err)
		}
		raw, err := json.Marshal(got.Payload)
		var fields map[string]json.RawMessage
		want, _ := json.Marshal(native)
		if err != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 3 || got.Payload.View != overlapView432 ||
			got.Payload.SourcePath != path || !bytes.Equal(fields[overlapView432], want) {
			t.Fatalf("native envelope changed: %s", raw)
		}
		var restored PacketQueryResult
		if json.Unmarshal(raw, &restored.Payload) != nil || restored.ValidateCurrentSource() == nil || restored.SourceVersionToken() != "" ||
			restored.Payload.PacketTCPOverlaps == nil || restored.Payload.PacketTCPOverlaps.ValidateCurrentSource() == nil {
			t.Fatal("wire payload gained native authority")
		}
		got.Payload.PacketTCPOverlaps.Members[0].SYNRecord = 0
		if got.ValidateCurrentSource() == nil {
			t.Fatal("modified candidate retained authority")
		}
		got.Payload.PacketTCPOverlaps.Members[0].SYNRecord = 1
		got.Payload.View = ViewPacketTCPHandshakes
		if got.ValidateCurrentSource() == nil {
			t.Fatal("changed view retained authority")
		}
	}
}

func TestHMC432PacketOverlapsRejectsUnsupportedScope(t *testing.T) {
	path := overlapCapture432(t)
	ip := netip.MustParseAddr("192.0.2.1")
	for _, tc := range []struct {
		path   string
		limit  int
		target *netip.Addr
	}{{path, 1, &ip}, {path, -1, nil}, {path, 65, nil}, {hmc308Capture(t, nil), 1, nil}, {tcpCapture420(t, 0, 0, 0), 1, nil}} {
		q, err := StreamPacketQueryForTarget(t.Context(), tc.path, overlapView432, tc.limit, tc.target)
		if err == nil || !reflect.DeepEqual(q, PacketQueryResult{}) {
			t.Fatal("unsupported scope acquired a result")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if q, err := StreamPacketQuery(ctx, path, overlapView432, 1); !errors.Is(err, context.Canceled) || q.SourceVersionToken() != "" {
		t.Fatal("cancellation not propagated", err)
	}
}
