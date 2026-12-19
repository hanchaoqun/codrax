package tool

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC420PacketTCPHandshakesPublic(t *testing.T) {
	path := hmc303PCAP(t) // two UDP records, no TCP
	bus, reg := dnsAttachment395(t, path)
	const view = "packet_tcp_handshakes"
	if !strings.Contains(bus.AttachedHitrace, view) {
		t.Errorf("handshake view missing from %d-byte source preview", len(bus.AttachedHitrace))
	}
	if !strings.Contains(string((&TraceQuery{}).Parameters()), "view="+view) {
		t.Error("handshake view missing from tool guidance")
	}
	for _, extra := range []string{`"pid":1`, `"time_start":0`, `"time_end":0`, `"line_end":1`, `"limit":65`, `"thread":"main"`, `"packet_target_ip":"192.0.2.1"`} {
		raw := json.RawMessage(`{"view":"packet_tcp_handshakes",` + extra + `}`)
		r, err := reg.Execute(bus, "trace_query", raw)
		if err != nil || r.Success || len(r.Observations) != 0 || r.Repair == nil || r.Repair.Metadata["stage"] != types.ToolRepairStageTraceSourceSelection {
			t.Errorf("selector %s was not explicitly rejected: %v %s", extra, err, r.Summary)
		}
	}
	raw := json.RawMessage(`{"view":"packet_tcp_handshakes","source":"attached_trace"}`)
	r, err := reg.Execute(bus, "trace_query", raw)
	if err != nil || !r.Success || len(r.Observations) != 1 || !strings.Contains(r.Summary, "[0] 2 | 0 | 0 | 0") {
		t.Fatalf("expected complete zero-triple observation: %v %s", err, r.Summary)
	}
	p, ok := types.DecodeRuntimeMeasurementPublication(r.Observations[0])
	if !ok || len(p.Tables) != 1 || p.Tables[0].View != types.RuntimeMeasurementSummary {
		t.Fatal("empty capture scope gained member timing or lost the census")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, 0), 0600); err != nil {
		t.Fatal(err)
	}
	for _, stale := range []bool{true, false} {
		if !stale {
			bus, reg = dnsAttachment395(t, path)
		}
		r, err = reg.Execute(bus, "trace_query", raw)
		if err != nil || r.Success || len(r.Observations) != 0 {
			t.Fatalf("stale=%v: stale or incomplete capture became measured zero", stale)
		}
	}
}

func TestHMC420PacketTCPHandshakesCapturePrecision(t *testing.T) {
	p := packetTCPHandshakesPublication(types.ObservationRecord{}, pcapinput.TCPHandshakesResult{
		TimeUnit: "nanoseconds", PacketCount: 3, TripleCount: 1, ShownTriples: 1,
		Members: []pcapinput.TCPHandshake{{
			SYNRecord: 1, SYNACKRecord: 2, ThirdACKRecord: 3,
			SYNToSYNACK: 1, SYNACKToThirdACK: 1 << 53, SYNToThirdACK: 1<<53 + 1,
		}},
	})
	if got := strings.Join(p.Tables[1].Rows[0], " "); got != "1 2 3 0.000001 9007199254.740992 9007199254.740993" {
		t.Fatalf("capture-clock precision lost: %s", got)
	}
}

func TestHMC420PacketTCPHandshakesReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC303_PCAP_FIXTURE")
	if path == "" {
		t.Skip("requires original PCAP")
	}
	for _, limit := range []int{1, 64} {
		bus, reg := dnsAttachment395(t, path)
		params := map[string]any{"view": "packet_tcp_handshakes", "limit": limit}
		if limit == 64 {
			params["path"] = path
			params["source"] = "path"
		}
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		r, err := reg.Execute(bus, "trace_query", raw)
		if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil || len(bus.Mutable.TraceQueryCallWindows()) != 0 {
			t.Fatalf("limit=%d: %v %s", limit, err, r.Summary)
		}
		o := r.Observations[0]
		if o.Predicate != "packet_tcp_handshakes_observation" || o.SourceRef.QueryWindowKnown || o.SourceRef.ClockAlignment != "unaligned" {
			t.Fatal("wrong view or inherited Trace authority")
		}
		if _, _, ok := bus.Mutable.ResolveTraceQueryWindowReplay(r.TraceQueryWindowReplay); ok {
			t.Fatal("packet observation acquired scheduler replay")
		}
		payload, err := os.ReadFile(o.SourceRef.PayloadRef)
		var envelope map[string]json.RawMessage
		var tcp pcapinput.TCPHandshakesResult
		shown := min(limit, 23)
		if err != nil || json.Unmarshal(payload, &envelope) != nil || len(envelope) != 3 || json.Unmarshal(envelope["packet_tcp_handshakes"], &tcp) != nil ||
			tcp.TripleCount != 23 || tcp.OrderedTripletsSHA256 != "f71a80622cec6d4e924d09abe17077b3f5545209d7b68d16692c33ad98d140b6" || len(tcp.Members) != shown {
			t.Fatalf("limit=%d: wrong full population or preview", limit)
		}
		bus.AnalysisIR = nil
		bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
		c := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
		if c == nil || len(c.Choices()) != 2 {
			t.Fatal("missing summary or physical members")
		}
		for _, table := range c.Choices() {
			basis, ok := table.NativeSourceTitleBasis()
			if !ok || basis.ReferenceLimit == "" || !basis.RequireCitedRows || basis.QueryWindow != "" || !table.HasNativeRawFacts() || len(table.Rows) == 0 {
				t.Fatalf("bad authority for %s", table.View)
			}
			changed := table.Clone()
			changed.Rows[0][0] = "0"
			if changed.HasNativeRawFacts() {
				t.Fatal("edited row retained native authority")
			}
			switch table.View {
			case types.RuntimeMeasurementSummary:
				if len(table.Rows) != 1 || !table.DefaultPresentation || strings.Join(table.Rows[0], " ") != fmt.Sprintf("6101 23 %d %d", shown, 23-shown) {
					t.Fatalf("wrong summary: %v", table.Rows)
				}
			case types.RuntimeMeasurementMembers:
				const first = "40 | 41 | 208 | 4.051 | 1005.528 | 1009.579"
				if len(table.Rows) != shown || strings.Join(table.Rows[0], " | ") != first || !strings.Contains(r.Summary, "[0] "+first) {
					t.Fatalf("wrong physical rows or duration conversion: %v", table.Rows[0])
				}
			default:
				t.Fatalf("unexpected view %s", table.View)
			}
		}
	}
}
