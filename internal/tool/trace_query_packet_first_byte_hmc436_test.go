package tool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC436PacketFirstByte(t *testing.T) {
	path := hmc303PCAP(t)
	bus, reg := dnsAttachment395(t, path)
	const view = "packet_tcp_first_byte"
	if !strings.Contains(bus.AttachedHitrace, view) || !strings.Contains(string((&TraceQuery{}).Parameters()), "view="+view) {
		t.Error("first data view missing from attachment or tool teaching")
	}
	for _, extra := range []string{`"pid":7`, `"time_start":0`, `"packet_target_ip":"192.0.2.1"`, `"limit":65`} {
		r, err := reg.Execute(bus, "trace_query", json.RawMessage(`{"view":"packet_tcp_first_byte",`+extra+`}`))
		if err != nil || r.Success || len(r.Observations) > 0 || r.Repair == nil || r.Repair.Metadata["stage"] != types.ToolRepairStageTraceSourceSelection {
			t.Errorf("missing selection repair for %s", extra)
		}
	}
	raw := json.RawMessage(`{"view":"packet_tcp_first_byte","source":"attached_trace"}`)
	r, err := reg.Execute(bus, "trace_query", raw)
	if err != nil || !r.Success || len(r.Observations) != 1 {
		t.Fatalf("two UDP packets: %v %.150s", err, r.Summary)
	}
	pub, ok := types.DecodeRuntimeMeasurementPublication(r.Observations[0])
	if !ok || len(pub.Tables) != 1 || strings.Join(pub.Tables[0].Rows[0], " ") != "2 0 0 0 0 0 0 0 0 0 0 0 0" {
		t.Fatal("expected full scan with no TCP data and no invented members")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, append(b, 0), 0600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			bus, reg = dnsAttachment395(t, path)
		}
		r, err = reg.Execute(bus, "trace_query", raw)
		if err != nil || r.Success || len(r.Observations) > 0 {
			t.Fatal("stale or incomplete source acquired a zero result")
		}
	}
}

func TestHMC436PacketFirstByteResume(t *testing.T) {
	bus, _ := catalogPublicFixture(t)
	bus.RepoRoot = filepath.Dir(hmc306PublicPCAP(t))
	out, err := (&TraceCatalog{}).Execute(bus, []byte(`{"queries":[{"view":"packet_tcp_first_byte","limit":1}]}`))
	if err != nil || !out.Success {
		t.Fatal(err, out.Summary)
	}
	next, c, _ := resumePublic246(t, bus, bus.Mutable.TraceCatalogs()[0])
	q := c.Snapshot().Queries
	if len(q) != 1 {
		t.Fatal("first byte plan missing")
	}
	for _, query := range q {
		r, err := (&TraceQuery{}).Execute(next, refPublic246(c, query))
		if err != nil || !r.Success || len(r.Observations) != 1 || r.Observations[0].Predicate != "packet_tcp_first_byte_observation" {
			t.Fatal("different view after resume", err, r.Summary)
		}
	}
}

func TestHMC436PacketFirstByteReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC303_PCAP_FIXTURE")
	if path == "" {
		t.Skip("requires original SLL2 capture")
	}
	for _, limit := range []int{1, 0, 64} {
		bus, reg := dnsAttachment395(t, path)
		r, err := reg.Execute(bus, "trace_query", json.RawMessage(fmt.Sprintf(`{"view":"packet_tcp_first_byte","limit":%d}`, limit)))
		if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil || len(bus.Mutable.TraceQueryCallWindows()) != 0 {
			t.Fatalf("limit=%d: %v %.150s", limit, err, r.Summary)
		}
		o := r.Observations[0]
		payload, err := os.ReadFile(o.SourceRef.PayloadRef)
		var env map[string]json.RawMessage
		var data pcapinput.TCPFirstByteResult
		shown := 23
		if limit == 1 {
			shown = 1
		}
		if err != nil || json.Unmarshal(payload, &env) != nil || len(env) != 3 || json.Unmarshal(env["packet_tcp_first_byte"], &data) != nil || data.OrderedSHA256 != "4394bd621d1ab274a096638d622afd374df5b3d52c0ffb8bdef8c5f2d87b2d37" || len(data.Members) != shown {
			t.Fatal("unexpected full roster or retention")
		}
		if o.Predicate != "packet_tcp_first_byte_observation" || o.SourceRef.QueryWindowKnown || o.SourceRef.ClockAlignment != "unaligned" {
			t.Fatal("wrong clock or predicate")
		}
		bus.AnalysisIR = nil
		bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
		contract := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
		if contract == nil || len(contract.Choices()) != 2 {
			t.Fatal("missing current measurement tables")
		}
		for _, table := range contract.Choices() {
			basis, ok := table.NativeSourceTitleBasis()
			if !ok || !basis.RequireCitedRows || !strings.Contains(basis.ReferenceLimit, "timeout") || basis.QueryWindow != "" || !table.HasNativeRawFacts() {
				t.Fatalf("missing packet boundary: %s", table.View)
			}
			switch table.View {
			case types.RuntimeMeasurementSummary:
				if !table.DefaultPresentation || len(table.Rows) != 1 || strings.Join(table.Rows[0], " ") != fmt.Sprintf("6101 4336 1697 23 0 23 23 21 21 20 1 %d %d", shown, 23-shown) {
					t.Fatalf("wrong total: %v", table.Rows)
				}
			case types.RuntimeMeasurementMembers:
				if len(table.Rows) != shown || table.DefaultPresentation {
					t.Fatal("wrong retained count or default")
				}
				if shown == 23 {
					for i, want := range map[int]string{6: "1566（0） — 1570（2780） 12.174 1571（0） 12.174", 13: "2553 2545（0） — — — — —", 16: "4686 4681（0） — — — — —"} {
						if !strings.HasSuffix(strings.Join(table.Rows[i], " "), want) {
							t.Fatalf("row %d: %v", i, table.Rows[i])
						}
					}
				}
			default:
				t.Fatal("unexpected table")
			}
		}
	}
}

func TestHMC436PacketFirstByteBeforeAnchor(t *testing.T) {
	zero := uint64(0)
	early := &pcapinput.TCPDataPoint{Record: 4}
	row := pcapinput.TCPFirstByte{SYNRecord: 1, SYNACKRecord: 2, ThirdACKRecord: 3, UnanchoredReverse: early, ReverseStreamStart: early, InitiatorData: &pcapinput.TCPDataPoint{Record: 5}, FirstReverse: &pcapinput.TCPDataPoint{Record: 6, StreamOffset: 8, FromInitiator: &zero}}
	p := packetTCPFirstBytePublication(types.ObservationRecord{ID: "tcp"}, pcapinput.TCPFirstByteResult{TimeUnit: "nanoseconds", TripleCount: 1, EligibleOpenings: 1, WithInitiatorData: 1, WithFirstReverse: 1, Shown: 1, Members: []pcapinput.TCPFirstByte{row}})
	if got := strings.Join(p.Tables[1].Rows[0], " "); got != "1 2 3 — 5（0） 4（0） 6（8） 0.000000 4（0） —" {
		t.Fatalf("earlier peer point or measured zero lost: %s", got)
	}
}
