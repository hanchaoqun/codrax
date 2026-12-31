package tool

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Independent full-file walk of the pinned SLL2 capture: 23 triples in
// SYN order (digest f71a8062…), not extrema from the answer or prefix.
func TestHMC462PacketTimingRangesReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC303_PCAP_FIXTURE")
	if path == "" {
		t.Skip("requires original SLL2 capture")
	}
	for _, tc := range []struct {
		view, unit string
		limit      int
		want       []string
	}{
		{"packet_tcp_handshakes", "ms", 1, []string{
			"SYN-ACK → ACK（23 组）", "最大 1026.790 ms（SYN 2418，未保留明细）",
			"SYN → ACK 总计（23 组）", "最小 1009.048 ms（SYN 1259，未保留明细）",
		}},
		{"packet_tcp_handshakes", "us", 7, []string{
			"最小 1004554 µs（SYN 1259，明细行 6）", "最大 1026790 µs（SYN 2418，未保留明细）",
			"最小 1009048 µs（SYN 1259，明细行 6）",
		}},
		{"packet_tcp_handshakes", "ms", 64, []string{
			"SYN → SYN-ACK（23 组）", "最小 3.910 ms（SYN 1737，明细行 9）", "最大 30.030 ms（SYN 2123，明细行 10）",
			"最大 1026.790 ms（SYN 2418，明细行 14）", "最小 1009.048 ms（SYN 1259，明细行 6）", "最大 1050.948 ms（SYN 2123，明细行 10）",
		}},
		{"packet_tcp_first_byte", "ns", 1, []string{
			"首见间隔（21 组）", "起点间隔（21 组）", "最小 4649000 ns（SYN 1737，未保留明细）", "最大 31080000 ns（SYN 2123，未保留明细）",
		}},
		{"packet_tcp_overlaps", "ms", 1, []string{"两包间隔（35 组）", "未保留明细"}},
	} {
		t.Run(fmt.Sprintf("%s_%s_%d", tc.view, tc.unit, tc.limit), func(t *testing.T) {
			bus, reg := dnsAttachment395(t, path)
			args, _ := json.Marshal(map[string]any{"source": "attached_trace", "view": tc.view, "packet_duration_unit": tc.unit, "limit": tc.limit})
			r, err := reg.Execute(bus, "trace_query", args)
			if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil {
				t.Fatalf("query failed: %v %.100s", err, r.Summary)
			}
			bus.AnalysisIR = nil
			bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
			c := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
			if c == nil || len(c.Choices()) != 2 {
				t.Fatal("missing or unexpected table")
			}
			for _, tab := range c.Choices() {
				if tab.View == types.RuntimeMeasurementMembers {
					if len(tab.Rows) > tc.limit {
						t.Fatal("extrema enlarged preview")
					}
					continue
				}
				a := tab.RowAnnotations()
				if tab.View != types.RuntimeMeasurementSummary || !tab.HasNativeRawFacts() || len(a) != 1 || !strings.Contains(a[0], "全件") || !strings.Contains(r.Summary, a[0]) {
					t.Fatal("full-scan ranges not delivered with native summary[0]")
				}
				if basis, ok := tab.NativeSourceTitleBasis(); !ok || !basis.RequireCitedRows || !strings.Contains(basis.ReferenceLimit, "full-scan ranges") || !strings.Contains(basis.ReferenceLimit, "capture point") {
					t.Fatal("extrema scope did not reach citation contract")
				}
				for _, want := range tc.want {
					if !strings.Contains(a[0], want) {
						t.Errorf("missing %s in %s", want, a[0])
					}
				}
				if tc.limit == 1 && strings.Contains(a[0], "明细行 ") {
					t.Fatal("unretained endpoint received a row address")
				}
				tab.Notes[tab.RowNoteIndices[0]] += "!"
				if tab.HasNativeRawFacts() || tab.RowAnnotations()[0] != "" {
					t.Fatal("changed range retained authority")
				}
			}
		})
	}
	r, c := packetReceipt440(t, path, "packet_inventory", 32)
	const coverage = "全件清点：查询保留 32/6101 条，省略 6069 条"
	for _, tab := range c.Choices() {
		if tab.View == types.RuntimeMeasurementSummary {
			if notes := tab.RowAnnotations(); len(notes) != 1 || !strings.Contains(notes[0], coverage) || !strings.Contains(r.Summary, coverage) {
				t.Fatal("inventory confused view retention with complete capture")
			}
			return
		}
	}
	t.Fatal("inventory lost summary")
}
