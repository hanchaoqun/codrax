package tracediag

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracewire"
)

func beforePacketFlowTarget(t *testing.T, schema string) string {
	t.Helper()
	const addition = ";Target|*tracewire.PacketFlowTarget|target,omitempty"
	previous, ok := strings.CutSuffix(schema, addition)
	if !ok || strings.Contains(previous, addition) {
		t.Fatal("expected exactly the reviewed optional packet target at the end")
	}
	return previous
}

func TestHMC396PacketFlowTargetDetail(t *testing.T) {
	var p tracewire.PacketFlowsResult
	raw, err := json.Marshal(p)
	if err != nil || strings.Contains(string(raw), `"target":`) {
		t.Fatal("omitted selector changed unfiltered payload")
	}
	p.Target = &tracewire.PacketFlowTarget{IP: "192.0.2.253", ScannedPackets: 2, NonmatchingPackets: 2}
	_, schema := detailSchemaFingerprint(reflect.TypeOf(*p.Target))
	if schema != "IP|string|ip;ScannedPackets|uint64|scanned_packets;NonmatchingPackets|uint64|nonmatching_packets;UnresolvedPackets|uint64|unresolved_packets" {
		t.Fatal(schema)
	}
	var lines []string
	walkDetailWithPolicy(reflect.ValueOf(p), "packet_flows", func(s string) { lines = append(lines, s) }, 0, &nonEventDetailPolicy)
	if !strings.Contains(strings.Join(lines, "\n"), "packet_flows.target: ip=192.0.2.253 scanned_packets=2 nonmatching_packets=2 unresolved_packets=0") {
		t.Fatal(lines)
	}
}
