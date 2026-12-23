package tracediag

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/tracequery"
)

const tcpHandshakesField420 = "PacketTCPHandshakes|*pcapinput.TCPHandshakesResult|packet_tcp_handshakes,omitempty"

// The reviewed optional addition is first. Leave all other fields in place
// for every predecessor's own field-order and schema checks.
func resultSchemaBeforeTCPHandshakes(t *testing.T, schema string) string {
	t.Helper()
	schema = resultSchemaBeforeTCPOverlaps(t, schema)
	rest, found := strings.CutPrefix(schema, tcpHandshakesField420+";")
	if !found || !strings.HasPrefix(rest, packetDNSSchemaAddition+";") || strings.Contains(rest, "PacketTCPHandshakes|") {
		t.Fatal("expected exactly one optional TCP handshakes field before packet DNS")
	}
	return rest
}

func TestHMC420PacketTCPAtomicReport(t *testing.T) {
	const view = tracequery.ViewPacketTCPHandshakes
	for _, v := range []int{1, 2} {
		for _, wrong := range []string{"window: '1..2'", "pid: 12", "packet_target_ip: 192.0.2.1"} {
			script := fmt.Sprintf("version: %d\nsteps:\n  - {label: three, view: %s, %s}\n", v, view, wrong)
			if _, err := ParseScript([]byte(script)); err == nil {
				t.Errorf("v%d accepted %s", v, wrong)
			}
		}
		var report bytes.Buffer
		failed, err := Run(t.Context(), Options{
			ScriptPath: hmc310PacketBudgetScript(t, v, 100, view),
			TracePath:  hmc395DNSCapture(t, false), TraceInputPreparer: traceinput.NewCoordinator(traceinput.Options{}),
		}, &report)
		if err != nil || failed != 0 || !strings.Contains(report.String(), "triple_count=0") || !strings.Contains(report.String(), "packet_count=5") {
			t.Fatalf("v%d zero TCP evidence lost: %v\n%s", v, err, report.String())
		}
	}
	r := &tracequery.Result{View: view, PacketTCPHandshakes: &pcapinput.TCPHandshakesResult{
		Status: "complete", TimeUnit: "nanoseconds", TripleCount: 2, ShownTriples: 1, OmittedTriples: 1,
		Members: []pcapinput.TCPHandshake{{SYNRecord: 1, SYNACKRecord: 2, ThirdACKRecord: 3, SYNToSYNACK: 0, SYNACKToThirdACK: 7, SYNToThirdACK: 7}},
	}}
	render := func(n int) stepBody {
		return renderStepBody(&Step{View: view, effMaxLines: n}, stepOutcome{result: r})
	}
	full := render(100)
	body := strings.Join(full.lines, "\n")
	const row = "packet_tcp_handshakes.members[0]: syn_record=1 syn_ack_record=2 third_ack_record=3 syn_to_syn_ack=0 syn_ack_to_third_ack=7 syn_to_third_ack=7"
	if !strings.Contains(body, row) || !strings.Contains(body, "time_unit=nanoseconds") || !strings.Contains(body, "triple_count=2 shown_triples=1 omitted_triples=1") {
		t.Fatalf("native units, zero interval or preview lost: %s", body)
	}
	for n := 1; n <= len(full.lines); n++ {
		b := render(n)
		got := strings.Join(b.lines, "\n")
		shown := strings.Count(got, row)
		if strings.Count(got, "packet_tcp_handshakes.members[") != shown || b.packet == nil ||
			!strings.Contains(b.packet.summary(n), fmt.Sprintf("native_preview_members=1 displayed_members=%d ", shown)) {
			t.Fatalf("line cap %d split or miscounted member: %s", n, got)
		}
	}
}

func TestHMC420PacketTCPRealCaptureReport(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned original")
	}
	for _, v := range []int{1, 2} {
		var report bytes.Buffer
		failed, err := Run(t.Context(), Options{
			ScriptPath: hmc310PacketBudgetScript(t, v, 100, tracequery.ViewPacketTCPHandshakes),
			TracePath:  path, TraceInputPreparer: traceinput.NewCoordinator(traceinput.Options{}),
		}, &report)
		body := report.String()
		if err != nil || failed != 0 || strings.Count(body, "packet_tcp_handshakes.members[") != 23 ||
			!strings.Contains(body, "native_preview_members=23 displayed_members=23") ||
			!strings.Contains(body, "time_unit=microseconds") ||
			!strings.Contains(body, "syn_record=40 syn_ack_record=41 third_ack_record=208 syn_to_syn_ack=4051 syn_ack_to_third_ack=1005528 syn_to_third_ack=1009579") {
			t.Fatalf("v%d incomplete TCP report: %v\n%s", v, err, body)
		}
	}
}

func TestHMC420PacketTCPResultSchema(t *testing.T) {
	typ := reflect.TypeOf(tracequery.Result{})
	_, schema := detailSchemaFingerprint(typ)
	sum := sha256.Sum256([]byte(resultSchemaBeforeTCPHandshakes(t, schema)))
	if got := hex.EncodeToString(sum[:]); got != "6b322dd896d6f9fd112fc3a4fb51bba72f369b84803c872f0bce35324ac190a4" {
		t.Fatalf("TCP handshakes changed another Result field: %s", got)
	}
	if policySkipsDetailField(&nonEventDetailPolicy, typ, "PacketTCPHandshakes") || resultMetaFields["PacketTCPHandshakes"] {
		t.Fatal("packet TCP not classified as detail")
	}
	for _, present := range []bool{false, true} {
		var result tracequery.Result
		if present {
			result.PacketTCPHandshakes = &pcapinput.TCPHandshakesResult{}
		}
		raw, err := json.Marshal(result)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &fields) != nil || (fields["packet_tcp_handshakes"] != nil) != present {
			t.Fatal("TCP optionality changed")
		}
	}
	want := map[reflect.Type]string{
		reflect.TypeOf(pcapinput.TCPHandshakesResult{}): "View|string|view;Status|string|status;Scope|string|scope;TimeUnit|string|time_unit;SourceSHA256|string|source_sha256;SourceBytes|int64|source_bytes;PacketCount|uint64|packet_count;TripleCount|uint64|triple_count;ShownTriples|uint64|shown_triples;OmittedTriples|uint64|omitted_triples;OrderedTripletsSHA256|string|ordered_triplets_sha256;Members|[]pcapinput.TCPHandshake|members",
		reflect.TypeOf(pcapinput.TCPHandshake{}):        "SYNRecord|uint64|syn_record;SYNACKRecord|uint64|syn_ack_record;ThirdACKRecord|uint64|third_ack_record;SYNToSYNACK|uint64|syn_to_syn_ack;SYNACKToThirdACK|uint64|syn_ack_to_third_ack;SYNToThirdACK|uint64|syn_to_third_ack",
	}
	if len(want) != len(packetTCPExactDetailTypes) {
		t.Fatal("unreviewed packet TCP detail type")
	}
	for typ, signature := range want {
		if _, got := detailSchemaFingerprint(typ); !packetTCPExactDetailTypes[typ] || got != signature {
			t.Errorf("TCP %s binding or detail schema drifted: %s", typ.Name(), got)
		}
	}
}
