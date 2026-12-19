package tracediag

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func resultSchemaBeforeTCPThroughput(t *testing.T, schema string) string {
	t.Helper()
	const field = "PacketTCPThroughput|*pcapinput.TCPThroughputResult|packet_tcp_throughput,omitempty"
	rest, ok := strings.CutPrefix(schema, field+";")
	if !ok || !strings.HasPrefix(rest, "PacketTCPFirstByte|") || strings.Contains(rest, "PacketTCPThroughput|") {
		t.Fatal("expected one optional throughput field before first byte")
	}
	return rest
}

func TestHMC438ThroughputSchema(t *testing.T) {
	typ := reflect.TypeOf(tracequery.Result{})
	_, schema := detailSchemaFingerprint(typ)
	resultSchemaBeforeTCPThroughput(t, schema)
	if policySkipsDetailField(&nonEventDetailPolicy, typ, "PacketTCPThroughput") || resultMetaFields["PacketTCPThroughput"] {
		t.Fatal("missing packet detail surface")
	}
	want := map[reflect.Type]string{
		reflect.TypeOf(pcapinput.TCPThroughputResult{}): "View|string|view;Status|string|status;Scope|string|scope;TimeUnit|string|time_unit;SourceSHA256|string|source_sha256;SourceBytes|int64|source_bytes;PacketCount|uint64|packet_count;TCPPackets|uint64|tcp_packets;DataPackets|uint64|data_packets;DataBytes|uint64|data_bytes;RepeatedBytes|uint64|repeated_sequence_bytes;DistinctBytes|uint64|distinct_sequence_bytes;WindowWidth|uint64|window_width;ObservedSpan|uint64|observed_span;WindowCount|uint64|window_count;Shown|uint64|shown_windows;Omitted|uint64|omitted_windows;OrderedSHA256|string|ordered_windows_sha256;Members|[]pcapinput.TCPThroughputWindow|members",
		reflect.TypeOf(pcapinput.TCPThroughputWindow{}): "StartOffset|uint64|start_offset;ObservedDuration|uint64|observed_duration;Initiator|pcapinput.TCPDataRate|initiator;Peer|pcapinput.TCPDataRate|peer;Unattributed|pcapinput.TCPDataRate|unattributed",
		reflect.TypeOf(pcapinput.TCPDataRate{}):         "DataPackets|uint64|data_packets;DataBytes|uint64|data_bytes;RepeatedBytes|uint64|repeated_sequence_bytes;DistinctBytes|uint64|distinct_sequence_bytes;PayloadKbps|*float64|payload_kbps;DistinctKbps|*float64|distinct_kbps",
	}
	if len(want) != len(packetThroughputExactDetailTypes) {
		t.Fatal("unreviewed DTO")
	}
	for typ, sig := range want {
		if _, got := detailSchemaFingerprint(typ); !packetThroughputExactDetailTypes[typ] || sig != got {
			t.Errorf("schema drift: %s", got)
		}
	}
}

func TestHMC438ThroughputAtomicWindows(t *testing.T) {
	const view = tracequery.ViewPacketTCPThroughput
	zero := 0.0
	d := pcapinput.TCPDataRate{PayloadKbps: &zero, DistinctKbps: &zero}
	res := &tracequery.Result{View: view, PacketTCPThroughput: &pcapinput.TCPThroughputResult{Status: "complete", Shown: 2, Members: []pcapinput.TCPThroughputWindow{
		{ObservedDuration: 5000000, Initiator: d, Peer: d, Unattributed: d}, {StartOffset: 5000000},
	}}}
	render := func(n int) stepBody {
		return renderStepBody(&Step{View: view, effMaxLines: n}, stepOutcome{result: res})
	}
	full := render(200)
	body := strings.Join(full.lines, "\n")
	if strings.Count(body, "payload_kbps=0 distinct_kbps=0") != 3 || strings.Count(body, "payload_kbps=null distinct_kbps=null") != 3 {
		t.Fatal(body)
	}
	for n := 1; n <= len(full.lines); n++ {
		b := render(n)
		shown := strings.Join(b.lines, "\n")
		windows := strings.Count(shown, "start_offset=")
		if strings.Count(shown, ".members[") != windows*4 || !strings.Contains(b.packet.summary(n), fmt.Sprintf("displayed_members=%d ", windows)) {
			t.Fatal(shown)
		}
	}
	for _, v := range []int{1, 2} {
		var report bytes.Buffer
		failed, err := Run(t.Context(), Options{ScriptPath: hmc310PacketBudgetScript(t, v, 100, view), TracePath: hmc395DNSCapture(t, false), TraceInputPreparer: traceinput.NewCoordinator(traceinput.Options{})}, &report)
		if err != nil || failed != 0 || !strings.Contains(report.String(), "window_count=0 shown_windows=0 omitted_windows=0") {
			t.Fatal(err, report.String())
		}
	}
}
