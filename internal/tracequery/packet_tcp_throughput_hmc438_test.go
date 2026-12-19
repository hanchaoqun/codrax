package tracequery

import (
	"encoding/json"
	"net/netip"
	"reflect"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
)

func TestHMC438ThroughputIsCaptureOnly(t *testing.T) {
	const view = "packet_tcp_throughput"
	catalog, err := TraceCapabilities(view, true)
	c := ViewCapacityFor(view)
	if err != nil || len(catalog.Views) != 1 || len(catalog.Metrics) != 1 || catalog.Metrics[0].ID != view ||
		catalog.Views[0].Execution.CoordinateDomain != "packet_source_native_clock" || c.Execution != ExecutionStreamingPacket ||
		c.DefaultLimit != pcapinput.DefaultLimit || c.MaxLimit != pcapinput.MaxLimit {
		t.Fatal("missing packet domain", err)
	}
	path := firstByteCapture436(t)
	ip := netip.MustParseAddr("192.0.2.1")
	if _, err := StreamPacketQueryForTarget(t.Context(), path, view, 1, &ip); err == nil {
		t.Fatal("dropped target filter")
	}
	for _, s := range hmc307TraceStreams() {
		got, err := s.run(t.Context(), path, Query{View: view, TimeStart: 1, TimeEnd: 2})
		if err == nil || !reflect.DeepEqual(got, Result{}) {
			t.Fatalf("accepted Trace coordinates: %s", s.name)
		}
	}
	got, err := StreamPacketQuery(t.Context(), path, view, 1)
	if err != nil || got.ValidateCurrentSource() != nil {
		t.Fatal(err)
	}
	p := got.Payload.PacketTCPThroughput
	native, err := pcapinput.StreamTCPThroughput(t.Context(), path, 1)
	if err != nil || p == nil || len(p.Members) != 1 || !reflect.DeepEqual(native, *p) {
		t.Fatal("changed source or window facts", err)
	}
	b, err := json.Marshal(got.Payload)
	var restored Result
	if err != nil || json.Unmarshal(b, &restored) != nil || restored.PacketTCPThroughput == nil || restored.PacketTCPThroughput.ValidateCurrentSource() == nil {
		t.Fatal("replayed payload was accepted as a current source")
	}
	p.Members[0].Peer.DataBytes++
	if got.ValidateCurrentSource() == nil {
		t.Fatal("tampered member retained authority")
	}
}
