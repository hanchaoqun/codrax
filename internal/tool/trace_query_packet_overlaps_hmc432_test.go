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

func TestHMC432PacketOverlapSelection(t *testing.T) {
	path := hmc303PCAP(t)
	bus, reg := dnsAttachment395(t, path)
	const view = "packet_tcp_overlaps"
	if !strings.Contains(bus.AttachedHitrace, view) || !strings.Contains(string((&TraceQuery{}).Parameters()), "view="+view) {
		t.Error("unreachable TCP overlap query")
	}
	for _, field := range []string{`"pid":1`, `"time_start":0`, `"line_end":1`, `"limit":65`, `"packet_target_ip":"192.0.2.1"`} {
		r, err := reg.Execute(bus, "trace_query", json.RawMessage(`{"view":"packet_tcp_overlaps",`+field+`}`))
		if err != nil || r.Success || len(r.Observations) != 0 || r.Repair == nil || r.Repair.Metadata["stage"] != types.ToolRepairStageTraceSourceSelection {
			t.Errorf("selection %s: %v %s", field, err, r.Summary)
		}
	}
	raw := json.RawMessage(`{"view":"packet_tcp_overlaps","source":"attached_trace"}`)
	r, err := reg.Execute(bus, "trace_query", raw)
	if err != nil || !r.Success || len(r.Observations) != 1 {
		t.Fatalf("two UDP packets: %v %s", err, r.Summary)
	}
	pub, ok := types.DecodeRuntimeMeasurementPublication(r.Observations[0])
	if !ok || len(pub.Tables) != 1 || pub.Tables[0].View != types.RuntimeMeasurementSummary || strings.Join(pub.Tables[0].Rows[0], " ") != "2 0 0 0 0 0 0 0 0 0" {
		t.Fatal("expected zero overlap without member evidence")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, append(data, 0), 0600); err != nil {
		t.Fatal(err)
	}
	for _, stale := range []bool{true, false} {
		if !stale {
			bus, reg = dnsAttachment395(t, path)
		}
		r, err = reg.Execute(bus, "trace_query", raw)
		if err != nil || r.Success || len(r.Observations) > 0 {
			t.Fatal("stale/incomplete source acquired zero result", stale)
		}
	}
}

func TestHMC432PacketOverlapResume(t *testing.T) {
	bus, _ := catalogPublicFixture(t)
	bus.RepoRoot = filepath.Dir(hmc306PublicPCAP(t))
	out, err := (&TraceCatalog{}).Execute(bus, []byte(`{"queries":[{"view":"packet_tcp_overlaps","limit":1}]}`))
	if err != nil || !out.Success {
		t.Fatal(err, out.Summary)
	}
	next, c, _ := resumePublic246(t, bus, bus.Mutable.TraceCatalogs()[0])
	queries := c.Snapshot().Queries
	if len(queries) != 1 {
		t.Fatal("missing packet overlap plan")
	}
	for _, q := range queries {
		r, err := (&TraceQuery{}).Execute(next, refPublic246(c, q))
		if err != nil || !r.Success || len(r.Observations) != 1 || r.Observations[0].Predicate != "packet_tcp_overlaps_observation" {
			t.Fatal("resumed a different view", err, r.Summary)
		}
	}
}

func TestHMC432PacketOverlapReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC303_PCAP_FIXTURE")
	if path == "" {
		t.Skip("requires original SLL2 capture")
	}
	for _, limit := range []int{1, 0, 64} {
		bus, reg := dnsAttachment395(t, path)
		raw := json.RawMessage(fmt.Sprintf(`{"view":"packet_tcp_overlaps","limit":%d}`, limit))
		r, err := reg.Execute(bus, "trace_query", raw)
		if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil || len(bus.Mutable.TraceQueryCallWindows()) != 0 {
			t.Fatalf("limit=%d: %v %.180s", limit, err, r.Summary)
		}
		o := r.Observations[0]
		if o.Predicate != "packet_tcp_overlaps_observation" || o.SourceRef.QueryWindowKnown || o.SourceRef.ClockAlignment != "unaligned" {
			t.Fatal("wrong identity or scheduling authority")
		}
		payload, err := os.ReadFile(o.SourceRef.PayloadRef)
		var env map[string]json.RawMessage
		var tcp pcapinput.TCPOverlapsResult
		shown := min(limit, 35)
		if limit == 0 {
			shown = 32
		}
		if err != nil || json.Unmarshal(payload, &env) != nil || len(env) != 3 || json.Unmarshal(env["packet_tcp_overlaps"], &tcp) != nil || tcp.OrderedSHA256 != "aa11b842a4735f5fcbb05570442696d352d1690e2f0882b0dc9433fdd9c557d6" || len(tcp.Members) != shown {
			t.Fatalf("limit=%d: wrong envelope/roster", limit)
		}
		bus.AnalysisIR = nil
		bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
		c := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
		if c == nil || len(c.Choices()) != 2 {
			t.Fatal("lost native measurement tables")
		}
		for _, table := range c.Choices() {
			basis, ok := table.NativeSourceTitleBasis()
			if !ok || !basis.RequireCitedRows || !strings.Contains(basis.ReferenceLimit, "loss") || basis.QueryWindow != "" || !table.HasNativeRawFacts() {
				t.Fatal("lost candidate scope", table.View)
			}
			switch table.View {
			case types.RuntimeMeasurementSummary:
				if !table.DefaultPresentation || len(table.Rows) != 1 || strings.Join(table.Rows[0], " ") != fmt.Sprintf("6101 4336 1697 2010430 35 23730 7 5205 %d %d", shown, 35-shown) {
					t.Fatal("wrong denominators", table.Rows)
				}
			case types.RuntimeMeasurementMembers:
				if len(table.Rows) != shown || strings.Join(table.Rows[0], " | ") != "286 | 95 | 1002.239 | 62 | 62 | —" || !strings.Contains(r.Summary, "[0] 286 | 95 | 1002.239 | 62 | 62 | —") {
					t.Fatal("wrong timing, row origin or candidate status")
				}
				candidates := 0
				for i, m := range tcp.Members {
					syn := "—"
					if m.SYNRecord != 0 {
						syn = fmt.Sprint(m.SYNRecord)
						candidates++
					}
					if table.Rows[i][5] != syn || table.Rows[i][0] != fmt.Sprint(m.Record) {
						t.Fatal("detached candidate", i)
					}
				}
				want := map[int]int{1: 0, 0: 6, 64: 7}[limit]
				if candidates != want || !strings.Contains(r.Summary, fmt.Sprintf("查询保留候选 %d/7", want)) {
					t.Fatal("query retention masked missing candidates", limit, candidates)
				}
			default:
				t.Fatal("unexpected view")
			}
			changed := table.Clone()
			changed.Rows[0][0] = "0"
			if changed.HasNativeRawFacts() {
				t.Fatal("modified packet acquired native authority")
			}
		}
	}
}
