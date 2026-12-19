package tracediag

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/tracequery"
)

// Remove exactly the reviewed prefix before running the unchanged HMC432
// checks on the entire predecessor schema.
func resultSchemaBeforeTCPFirstByte(t *testing.T, schema string) string {
	schema = resultSchemaBeforeTCPThroughput(t, schema)
	t.Helper()
	const field = "PacketTCPFirstByte|*pcapinput.TCPFirstByteResult|packet_tcp_first_byte,omitempty"
	rest, ok := strings.CutPrefix(schema, field+";")
	if !ok || !strings.HasPrefix(rest, "PacketTCPOverlaps|") || strings.Contains(rest, "PacketTCPFirstByte|") {
		t.Fatal("expected one optional packet TCP first byte field before TCP overlaps")
	}
	return rest
}

func TestHMC436PacketFirstByteSchema(t *testing.T) {
	typ := reflect.TypeOf(tracequery.Result{})
	_, schema := detailSchemaFingerprint(typ)
	resultSchemaBeforeTCPFirstByte(t, schema)
	if policySkipsDetailField(&nonEventDetailPolicy, typ, "PacketTCPFirstByte") || resultMetaFields["PacketTCPFirstByte"] {
		t.Fatal("first byte DTO must be a separate detail surface")
	}
	for _, present := range []bool{false, true} {
		var result tracequery.Result
		if present {
			result.PacketTCPFirstByte = &pcapinput.TCPFirstByteResult{}
		}
		raw, err := json.Marshal(result)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &fields) != nil || (fields["packet_tcp_first_byte"] != nil) != present {
			t.Fatal("packet first byte optionality changed")
		}
	}
	want := map[reflect.Type]string{
		reflect.TypeOf(pcapinput.TCPFirstByteResult{}): "View|string|view;Status|string|status;Scope|string|scope;TimeUnit|string|time_unit;SourceSHA256|string|source_sha256;SourceBytes|int64|source_bytes;PacketCount|uint64|packet_count;TCPPackets|uint64|tcp_packets;DataPackets|uint64|data_packets;TripleCount|uint64|triple_count;ExcludedTriples|uint64|excluded_triples;EligibleOpenings|uint64|eligible_openings;WithInitiatorData|uint64|with_initiator_data;WithFirstReverse|uint64|with_reverse_after_initiator;WithReverseStart|uint64|with_reverse_stream_start_after_initiator;StartSeenLater|uint64|stream_start_in_later_record;Shown|uint64|shown_openings;Omitted|uint64|omitted_openings;OrderedSHA256|string|ordered_openings_sha256;Members|[]pcapinput.TCPFirstByte|members",
		reflect.TypeOf(pcapinput.TCPFirstByte{}):       "SYNRecord|uint64|syn_record;SYNACKRecord|uint64|syn_ack_record;ThirdACKRecord|uint64|third_ack_record;CloseRecord|uint64|close_record,omitempty;InitiatorData|*pcapinput.TCPDataPoint|initiator_data,omitempty;UnanchoredReverse|*pcapinput.TCPDataPoint|unanchored_reverse,omitempty;FirstReverse|*pcapinput.TCPDataPoint|first_reverse_after_initiator,omitempty;ReverseStreamStart|*pcapinput.TCPDataPoint|reverse_stream_start,omitempty",
		reflect.TypeOf(pcapinput.TCPDataPoint{}):       "Record|uint64|record;StreamOffset|uint32|stream_offset_bytes;FromInitiator|*uint64|from_initiator,omitempty",
	}
	if len(want) != len(packetFirstByteExactDetailTypes) {
		t.Fatal("unreviewed first byte DTO")
	}
	for typ, signature := range want {
		if _, got := detailSchemaFingerprint(typ); !packetFirstByteExactDetailTypes[typ] || got != signature {
			t.Errorf("first byte schema drift: %s", got)
		}
	}
}

func TestHMC436PacketFirstByteAtomicPreview(t *testing.T) {
	const view = tracequery.ViewPacketTCPFirstByte
	zero := uint64(0)
	early := &pcapinput.TCPDataPoint{Record: 4}
	res := &tracequery.Result{View: view, PacketTCPFirstByte: &pcapinput.TCPFirstByteResult{
		Status: "complete", TimeUnit: "nanoseconds", EligibleOpenings: 2, Shown: 1, Omitted: 1,
		Members: []pcapinput.TCPFirstByte{{
			SYNRecord: 1, SYNACKRecord: 2, ThirdACKRecord: 3, UnanchoredReverse: early, ReverseStreamStart: early,
			InitiatorData: &pcapinput.TCPDataPoint{Record: 5},
			FirstReverse:  &pcapinput.TCPDataPoint{Record: 6, StreamOffset: 4, FromInitiator: &zero},
		}},
	}}
	render := func(n int) stepBody {
		return renderStepBody(&Step{View: view, effMaxLines: n}, stepOutcome{result: res})
	}
	full := render(100)
	body := strings.Join(full.lines, "\n")
	for _, want := range []string{
		"shown_openings=1 omitted_openings=1", "members[0]: syn_record=1 syn_ack_record=2 third_ack_record=3",
		"initiator_data: record=5 stream_offset_bytes=0", "unanchored_reverse: record=4 stream_offset_bytes=0",
		"first_reverse_after_initiator: record=6 stream_offset_bytes=4 from_initiator=0",
		"reverse_stream_start: record=4 stream_offset_bytes=0",
	} {
		if !strings.Contains(body, want) || strings.Count(body, "from_initiator=") != 1 {
			t.Fatalf("missing %q or fabricated interval: %s", want, body)
		}
	}
	for n := 1; n <= len(full.lines); n++ {
		b := render(n)
		got := strings.Join(b.lines, "\n")
		shown := strings.Count(got, "members[0]:")
		if strings.Count(got, "members[0]") != shown*5 || b.packet == nil ||
			!strings.Contains(b.packet.summary(n), fmt.Sprintf("native_preview_members=1 displayed_members=%d ", shown)) {
			t.Fatalf("line cap %d split or miscounted opening: %s", n, got)
		}
	}
}

func TestHMC436PacketFirstByteReport(t *testing.T) {
	const view = "packet_tcp_first_byte"
	for _, version := range []int{1, 2} {
		for _, wrong := range []string{"window: '1..2'", "pid: 12", "packet_target_ip: 192.0.2.1"} {
			script := fmt.Sprintf("version: %d\nsteps:\n  - {label: first_data, view: %s, %s}\n", version, view, wrong)
			if _, err := ParseScript([]byte(script)); err == nil {
				t.Errorf("v%d accepted %s", version, wrong)
			}
		}
		var report bytes.Buffer
		failed, err := Run(t.Context(), Options{
			ScriptPath: hmc310PacketBudgetScript(t, version, 100, view),
			TracePath:  hmc395DNSCapture(t, false), TraceInputPreparer: traceinput.NewCoordinator(traceinput.Options{}),
		}, &report)
		if err != nil || failed != 0 {
			t.Errorf("v%d: %v %s", version, err, report.String())
			continue
		}
		for _, want := range []string{"packet_count=5", "eligible_openings=0", "with_reverse_after_initiator=0", "time_unit=nanoseconds", "未见不等于零", "不是应用响应时间", "native_preview_members=0 displayed_members=0"} {
			if !strings.Contains(report.String(), want) {
				t.Errorf("v%d: missing %q: %s", version, want, report.String())
			}
		}
	}
}
