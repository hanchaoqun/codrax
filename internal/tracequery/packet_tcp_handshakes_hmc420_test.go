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

func TestHMC420PacketTCPExecutionDomain(t *testing.T) {
	const view = ViewPacketTCPHandshakes
	catalog, err := TraceCapabilities(view, true)
	c := ViewCapacityFor(view)
	if err != nil || len(catalog.Views) != 1 || len(catalog.Metrics) != 1 || catalog.Metrics[0].ID != view ||
		!reflect.DeepEqual(catalog.Views[0].InputFormats, []string{"pcap"}) || !reflect.DeepEqual(catalog.Views[0].Limitations, []string{PacketTCPHandshakesTeaching}) ||
		!IsPacketView(view) || c.DefaultLimit != pcapinput.DefaultLimit || c.MaxLimit != pcapinput.MaxLimit ||
		c.Execution != ExecutionStreamingPacket || catalog.Views[0].Execution.CoordinateDomain != "packet_source_native_clock" {
		t.Fatal("missing or inconsistent TCP packet catalog", err)
	}
	q := Query{View: view, TimeStart: 1, TimeEnd: 2}
	indexed := Run(nil, q)
	if indexed.PacketTCPHandshakes != nil || !strings.Contains(strings.Join(indexed.Caveats, "\n"), "no indexed_run execution adapter") {
		t.Fatal("packet view entered the Trace index")
	}
	for _, stream := range hmc307TraceStreams() {
		got, err := stream.run(t.Context(), "", q)
		if err == nil || !strings.Contains(err.Error(), "requires a Trace-domain input view") || !reflect.DeepEqual(got, Result{}) {
			t.Errorf("%s accepted a TCP packet view: %v", stream.name, err)
		}
	}
}

func tcpCapture420(t *testing.T, interfaces ...byte) string {
	t.Helper()
	var records []byte
	for i, iface := range interfaces {
		frame := make([]byte, 60)
		frame[0], frame[7] = 8, iface
		ip, tcp := frame[20:], frame[40:]
		ip[0], ip[3], ip[9] = 0x45, 40, 6
		src, dst := byte(1), byte(2)
		if i == 1 {
			src, dst = dst, src
		}
		ip[15], ip[19], tcp[1], tcp[3] = src, dst, src, dst
		tcp[12], tcp[13] = 0x50, []byte{2, 0x12, 0x10}[i]
		tcp[7], tcp[11] = []byte{5, 9, 6}[i], []byte{0, 6, 10}[i]
		for _, word := range []uint32{400, uint32(i), 60, 60} {
			records = binary.LittleEndian.AppendUint32(records, word)
		}
		records = append(records, frame...)
	}
	file := hmc308Capture(t, records)
	body, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	binary.LittleEndian.PutUint32(body[20:], 276)
	if err := os.WriteFile(file, body, 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestHMC420PacketTCPRequiresCompleteSameFlowAndSource(t *testing.T) {
	const view = ViewPacketTCPHandshakes
	for _, path := range []string{tcpCapture420(t, 3, 3), tcpCapture420(t, 3, 4, 3)} {
		q, err := StreamPacketQuery(t.Context(), path, view, 1)
		if err != nil || q.ValidateCurrentSource() != nil || q.Payload.PacketTCPHandshakes == nil ||
			q.Payload.PacketTCPHandshakes.TripleCount != 0 || len(q.Payload.PacketTCPHandshakes.Members) != 0 {
			t.Fatal("two-packet or mixed-interface observation became a handshake", err)
		}
	}
	path := tcpCapture420(t, 3, 3, 3)
	q, err := StreamPacketQuery(t.Context(), path, view, 0)
	if err != nil || q.ValidateCurrentSource() != nil || q.SourceVersionToken() == "" ||
		q.Payload.PacketTCPHandshakes == nil || q.Payload.PacketTCPHandshakes.TripleCount != 1 ||
		len(q.Payload.PacketTCPHandshakes.Members) != 1 || q.Payload.PacketTCPHandshakes.Members[0].SYNToThirdACK != 2 {
		t.Fatal("lost same-flow TCP triple", err)
	}
	raw, err := json.Marshal(q)
	var restored PacketQueryResult
	if err != nil || json.Unmarshal(raw, &restored) != nil || restored.ValidateCurrentSource() == nil ||
		restored.SourceVersionToken() != "" || restored.Payload.PacketTCPHandshakes.ValidateCurrentSource() == nil {
		t.Fatal("wire payload gained authority")
	}
	q.Payload.PacketTCPHandshakes.Members[0].SYNToThirdACK++
	if q.ValidateCurrentSource() == nil {
		t.Fatal("modified interval retained authority")
	}
	q.Payload.PacketTCPHandshakes.Members[0].SYNToThirdACK--
	if err := os.Rename(tcpCapture420(t, 3, 3, 3), path); err != nil {
		t.Fatal(err)
	}
	if q.ValidateCurrentSource() == nil {
		t.Fatal("substituted capture accepted")
	}
}

func TestHMC420PacketTCPRejectsUnsupportedScope(t *testing.T) {
	path := tcpCapture420(t, 3, 3, 3)
	ip := netip.MustParseAddr("192.0.2.10")
	for _, tc := range []struct {
		path   string
		limit  int
		target *netip.Addr
	}{
		{path, 1, &ip}, {path, -1, nil}, {path, 65, nil},
		{hmc308Capture(t, nil), 1, nil}, {tcpCapture420(t, 0, 0, 0), 1, nil},
	} {
		q, err := StreamPacketQueryForTarget(t.Context(), tc.path, ViewPacketTCPHandshakes, tc.limit, tc.target)
		if err == nil || !reflect.DeepEqual(q, PacketQueryResult{}) {
			t.Error("unsupported scope acquired a result")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if q, err := StreamPacketQuery(ctx, path, ViewPacketTCPHandshakes, 1); !errors.Is(err, context.Canceled) || q.SourceVersionToken() != "" {
		t.Fatal("canceled request retained authority")
	}
}

func TestHMC420PacketTCPRealCaptureIndependentOracle(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned original")
	}
	// Independently decoded (SYN, SYN-ACK, ACK, first delta, full delta)
	// roster, including members omitted from the one-row preview.
	const view = "packet_tcp_handshakes"
	for _, limit := range []int{1, 64} {
		query, err := StreamPacketQuery(t.Context(), path, view, limit)
		if err != nil || query.ValidateCurrentSource() != nil || query.SourceVersionToken() == "" {
			t.Fatal("missing native packet query", err)
		}
		raw, err := json.Marshal(query.Payload)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 3 ||
			query.Payload.View != view || query.Payload.SourcePath != path || fields[view] == nil {
			t.Fatal("wrong packet query envelope")
		}
		native, err := pcapinput.StreamTCPHandshakes(t.Context(), path, limit)
		if err != nil || native.SourceVersionToken() != query.SourceVersionToken() {
			t.Fatal("wrong packet generation", err)
		}
		body, err := json.Marshal(native)
		shown := min(limit, 23)
		if err != nil || !bytes.Equal(body, fields[view]) || native.PacketCount != 6101 || native.TimeUnit != "microseconds" ||
			native.TripleCount != 23 || native.ShownTriples != uint64(shown) || native.OmittedTriples != uint64(23-shown) ||
			native.SourceSHA256 != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" ||
			native.OrderedTripletsSHA256 != "f71a80622cec6d4e924d09abe17077b3f5545209d7b68d16692c33ad98d140b6" ||
			len(native.Members) != shown || native.Members[0] != (pcapinput.TCPHandshake{
			SYNRecord: 40, SYNACKRecord: 41, ThirdACKRecord: 208, SYNToSYNACK: 4051, SYNACKToThirdACK: 1005528, SYNToThirdACK: 1009579,
		}) {
			t.Fatalf("limit=%d: scan roster, preview, source, or capture units changed", limit)
		}
	}
}
