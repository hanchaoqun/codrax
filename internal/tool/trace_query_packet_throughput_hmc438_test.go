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

func TestHMC438PacketThroughputResume(t *testing.T) {
	bus, _ := catalogPublicFixture(t)
	bus.RepoRoot = filepath.Dir(hmc306PublicPCAP(t))
	out, err := (&TraceCatalog{}).Execute(bus, []byte(`{"queries":[{"view":"packet_tcp_throughput","limit":1}]}`))
	if err != nil || !out.Success {
		t.Fatal(err, out.Summary)
	}
	next, c, _ := resumePublic246(t, bus, bus.Mutable.TraceCatalogs()[0])
	q := c.Snapshot().Queries
	if len(q) != 1 {
		t.Fatal("throughput plan missing")
	}
	for _, query := range q {
		r, err := (&TraceQuery{}).Execute(next, refPublic246(c, query))
		if err != nil || !r.Success || len(r.Observations) != 1 || r.Observations[0].Predicate != "packet_tcp_throughput_observation" {
			t.Fatal("wrong view after resume", err, r.Summary)
		}
		pub, ok := types.DecodeRuntimeMeasurementPublication(r.Observations[0])
		if !ok || len(pub.Tables) != 1 || len(pub.Tables[0].Rows) != 1 {
			t.Fatal("no data should not create a window")
		}
	}
}

func TestHMC438PacketThroughputReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC303_PCAP_FIXTURE")
	if path == "" {
		t.Skip("requires original SLL2 capture")
	}
	for _, n := range []int{1, 0, 64} {
		bus, reg := dnsAttachment395(t, path)
		if !strings.Contains(bus.AttachedHitrace, "packet_tcp_throughput") || !strings.Contains(string((&TraceQuery{}).Parameters()), "view=packet_tcp_throughput") {
			t.Fatal("query not discoverable")
		}
		r, err := reg.Execute(bus, "trace_query", json.RawMessage(fmt.Sprintf(`{"view":"packet_tcp_throughput","limit":%d}`, n)))
		if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil || len(bus.Mutable.TraceQueryCallWindows()) != 0 {
			t.Fatal(err, r.Summary)
		}
		o := r.Observations[0]
		data, err := os.ReadFile(o.SourceRef.PayloadRef)
		var src struct {
			Result *pcapinput.TCPThroughputResult `json:"packet_tcp_throughput"`
		}
		if err != nil || json.Unmarshal(data, &src) != nil || src.Result == nil || src.Result.OrderedSHA256 != "bb6c2a8fc1cac7031249b116900fd5c90046b753374303f85ff1874141941ebe" {
			t.Fatal("window receipt mismatch")
		}
		bus.AnalysisIR = nil
		bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
		contract := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
		if contract == nil || len(contract.Choices()) != 2 {
			t.Fatal("missing native contract")
		}
		count := 6
		if n == 1 {
			count = 1
		}
		for _, tab := range contract.Choices() {
			basis, ok := tab.NativeSourceTitleBasis()
			if !ok || !basis.RequireCitedRows || basis.QueryWindow != "" || !tab.HasNativeRawFacts() {
				t.Fatal("missing native scope")
			}
			switch tab.View {
			case types.RuntimeMeasurementSummary:
				if strings.Join(tab.Rows[0], " ") != fmt.Sprintf("6101 4336 1697 2010430 23730 1986700 29377.304 5000.000 6 %d %d", count, 6-count) {
					t.Fatal(tab.Rows)
				}
			case types.RuntimeMeasurementMembers:
				if len(tab.Rows) != count*3 {
					t.Fatal("partial direction group")
				}
				for i, row := range tab.Rows {
					if row[0] != fmt.Sprintf("%d.000", 5000*(i/3)) || row[2] != []string{"发起方", "对端", "未定"}[i%3] || i >= 15 && row[1] != "4377.304" {
						t.Fatal(row)
					}
				}
			default:
				t.Fatal(tab.View)
			}
		}
	}
}
