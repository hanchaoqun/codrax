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

// Remove exactly the reviewed prefix before running the unchanged HMC420
// checks on the entire predecessor schema.
func resultSchemaBeforeTCPOverlaps(t *testing.T, schema string) string {
	t.Helper()
	schema = resultSchemaBeforeTCPFirstByte(t, schema)
	const field = "PacketTCPOverlaps|*pcapinput.TCPOverlapsResult|packet_tcp_overlaps,omitempty"
	rest, ok := strings.CutPrefix(schema, field+";")
	if !ok || !strings.HasPrefix(rest, tcpHandshakesField420+";") || strings.Contains(rest, "PacketTCPOverlaps|") {
		t.Fatal("expected one optional packet TCP overlaps field before TCP handshakes")
	}
	return rest
}

func TestHMC432PacketOverlapsSchema(t *testing.T) {
	typ := reflect.TypeOf(tracequery.Result{})
	_, schema := detailSchemaFingerprint(typ)
	resultSchemaBeforeTCPOverlaps(t, schema)
	if policySkipsDetailField(&nonEventDetailPolicy, typ, "PacketTCPOverlaps") || resultMetaFields["PacketTCPOverlaps"] {
		t.Fatal("overlap DTO must be a separate detail surface")
	}
	for _, present := range []bool{false, true} {
		var result tracequery.Result
		if present {
			result.PacketTCPOverlaps = &pcapinput.TCPOverlapsResult{}
		}
		raw, err := json.Marshal(result)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &fields) != nil || (fields["packet_tcp_overlaps"] != nil) != present {
			t.Fatal("packet overlap optionality changed")
		}
	}
	want := map[reflect.Type]string{
		reflect.TypeOf(pcapinput.TCPOverlapsResult{}): "View|string|view;Status|string|status;Scope|string|scope;TimeUnit|string|time_unit;SourceSHA256|string|source_sha256;SourceBytes|int64|source_bytes;PacketCount|uint64|packet_count;TCPPackets|uint64|tcp_packets;DataPackets|uint64|data_packets;DataBytes|uint64|data_bytes;OverlapPackets|uint64|overlap_packets;RepeatedBytes|uint64|repeated_sequence_bytes;CandidatePackets|uint64|retransmission_candidate_packets;CandidateBytes|uint64|candidate_repeated_sequence_bytes;Shown|uint64|shown_overlaps;Omitted|uint64|omitted_overlaps;OrderedSHA256|string|ordered_overlaps_sha256;Members|[]pcapinput.TCPOverlap|members",
		reflect.TypeOf(pcapinput.TCPOverlap{}):        "Record|uint64|record;PriorRecord|uint64|prior_record;Elapsed|uint64|elapsed;PayloadBytes|uint64|payload_bytes;RepeatedBytes|uint64|repeated_sequence_bytes;SYNRecord|uint64|candidate_syn_record,omitempty",
	}
	if len(want) != len(packetOverlapsExactDetailTypes) {
		t.Fatal("unreviewed overlap DTO")
	}
	for typ, signature := range want {
		if _, got := detailSchemaFingerprint(typ); !packetOverlapsExactDetailTypes[typ] || got != signature {
			t.Errorf("overlap schema drift: %s", got)
		}
	}
}

func TestHMC432PacketOverlapsAtomicPreview(t *testing.T) {
	const view = tracequery.ViewPacketTCPOverlaps
	res := &tracequery.Result{View: view, PacketTCPOverlaps: &pcapinput.TCPOverlapsResult{
		Status: "complete", TimeUnit: "microseconds", OverlapPackets: 3, Shown: 2, Omitted: 1,
		Members: []pcapinput.TCPOverlap{
			{Record: 5, PriorRecord: 4, Elapsed: 0, PayloadBytes: 4, RepeatedBytes: 2, SYNRecord: 1},
			{Record: 7, PriorRecord: 6, Elapsed: 1, PayloadBytes: 4, RepeatedBytes: 4},
		},
	}}
	render := func(n int) stepBody {
		return renderStepBody(&Step{View: view, effMaxLines: n}, stepOutcome{result: res})
	}
	full := render(100)
	const first = "packet_tcp_overlaps.members[0]: record=5 prior_record=4 elapsed=0 payload_bytes=4 repeated_sequence_bytes=2 candidate_syn_record=1"
	const second = "packet_tcp_overlaps.members[1]: record=7 prior_record=6 elapsed=1 payload_bytes=4 repeated_sequence_bytes=4"
	body := strings.Join(full.lines, "\n")
	if !strings.Contains(body, first) || !strings.Contains(body, second) || strings.Count(body, "candidate_syn_record=") != 1 ||
		!strings.Contains(body, "shown_overlaps=2 omitted_overlaps=1") {
		t.Fatalf("native rows or optional candidate changed: %s", body)
	}
	for n := 1; n <= len(full.lines); n++ {
		b := render(n)
		got := strings.Join(b.lines, "\n")
		shown := strings.Count(got, first) + strings.Count(got, second)
		if strings.Count(got, "packet_tcp_overlaps.members[") != shown || b.packet == nil ||
			!strings.Contains(b.packet.summary(n), fmt.Sprintf("native_preview_members=2 displayed_members=%d ", shown)) {
			t.Errorf("line cap %d split or miscounted overlap: %s", n, got)
		}
	}
}

func TestHMC432PacketOverlapsReport(t *testing.T) {
	const view = "packet_tcp_overlaps"
	for _, version := range []int{1, 2} {
		for _, wrong := range []string{"window: '1..2'", "pid: 12", "packet_target_ip: 192.0.2.1"} {
			script := fmt.Sprintf("version: %d\nsteps:\n  - {label: overlap, view: %s, %s}\n", version, view, wrong)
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
		for _, want := range []string{"packet_count=5", "overlap_packets=0", "retransmission_candidate_packets=0", "time_unit=nanoseconds", "不证明重传或丢包", "native_preview_members=0 displayed_members=0"} {
			if !strings.Contains(report.String(), want) {
				t.Errorf("v%d: missing %q: %s", version, want, report.String())
			}
		}
	}
}
