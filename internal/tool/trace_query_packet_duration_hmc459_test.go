package tool

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC459PacketDurationSelection(t *testing.T) {
	path := hmc306PublicPCAP(t)
	bus, reg := dnsAttachment395(t, path)
	for _, extra := range []string{
		`"view":"packet_tcp_overlaps","packet_duration_unit":null`,
		`"view":"packet_dns","packet_duration_unit":"seconds"`,
		`"view":"packet_tcp_first_byte","packet_duration_unit":""`,
		`"view":"packet_inventory","packet_duration_unit":"us"`,
		`"view":"window_stats","packet_duration_unit":"ms"`,
		`"comparison":{},"packet_duration_unit":"ns"`,
	} {
		r, err := reg.Execute(bus, "trace_query", json.RawMessage("{"+extra+"}"))
		if err != nil || r.Success || r.Repair == nil || !strings.Contains(r.Summary, "packet_duration_unit") || len(r.Observations) != 0 {
			t.Errorf("silent unit fallback: %s: %v %.180s", extra, err, r.Summary)
		}
	}
	b, _ := catalogPublicFixture(t)
	b.RepoRoot = filepath.Dir(path)
	r, err := (&TraceCatalog{}).Execute(b, []byte(`{"queries":[{"view":"packet_tcp_overlaps","packet_duration_unit":"us","limit":1}]}`))
	if err != nil || !r.Success || len(b.Mutable.TraceCatalogs()) != 1 {
		t.Fatal(err, r.Summary)
	}
	next, c, _ := resumePublic246(t, b, b.Mutable.TraceCatalogs()[0])
	if len(c.Snapshot().Queries) != 1 {
		t.Fatal("duration query lost")
	}
	for _, q := range c.Snapshot().Queries {
		if !strings.Contains(string(q.Parameters), `"packet_duration_unit":"us"`) {
			t.Fatal("lost duration unit on resume")
		}
		res, err := (&TraceQuery{}).Execute(next, refPublic246(c, q))
		if err != nil || !res.Success || !strings.Contains(res.Summary, "对端") {
			t.Fatalf("resumed query: %v %s", err, res.Summary)
		}
	}
}

func TestHMC459PacketDurationPrecision(t *testing.T) {
	us, ns := packetDurationUnit("us"), packetDurationUnit("ns")
	zero := uint64(0)
	if got := us.firstPacketInterval(nil, "microseconds"); got != "—" {
		t.Fatal("missing", got)
	}
	if got := us.firstPacketInterval(&pcapinput.TCPDataPoint{FromInitiator: &zero}, "microseconds"); got != "0" {
		t.Fatal("tie", got)
	}
	if got := us.elapsed(9007199254740993, true); got != "9007199254740.993" {
		t.Fatal("rounded", got)
	}
	if got := ns.elapsed(^uint64(0), false); got != "18446744073709551615000" {
		t.Fatal("overflow", got)
	}
	if got := ns.elapsed(0, false); got != "0" {
		t.Fatal("zero", got)
	}
}

func TestHMC459PacketDurationReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC303_PCAP_FIXTURE")
	if path == "" {
		t.Skip("requires original SLL2 capture")
	}
	bus, reg := dnsAttachment395(t, path)
	for _, view := range []string{"packet_tcp_overlaps", "packet_dns", "packet_tcp_first_byte", "packet_tcp_handshakes", "packet_tcp_throughput"} {
		t.Run(view, func(t *testing.T) {
			var results []types.ToolResult
			for _, unit := range []string{"", "ms", "us", "ns"} {
				args := map[string]any{"source": "attached_trace", "view": view, "limit": 64}
				if unit != "" {
					args["packet_duration_unit"] = unit
				}
				raw, _ := json.Marshal(args)
				r, err := reg.Execute(bus, "trace_query", raw)
				if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil {
					t.Fatalf("%s: %v %.220s", unit, err, r.Summary)
				}
				o := r.Observations[0]
				obs := func(i int) types.ObservationRecord { return results[i].Observations[0] }
				if unit != "" && (o.SourceRef.PayloadRef != obs(0).SourceRef.PayloadRef || (o.ID == obs(0).ID) != (unit == "ms") || (unit == "ns" && o.ID == obs(2).ID)) {
					t.Fatal("raw capture changed or presentation identity collided", unit)
				}
				results = append(results, r)
			}
			bus.AnalysisIR = nil
			bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results})
			c := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
			if c == nil {
				t.Fatal("lost measurement")
			}
			for i, unit := range []string{"ms", "ms", "µs", "ns"} {
				r := results[i]
				found := false
				for _, table := range c.Choices() {
					if table.ObservationID != r.Observations[0].ID || table.View != types.RuntimeMeasurementMembers {
						continue
					}
					found = true
					if !table.HasNativeRawFacts() || !strings.Contains(strings.Join(table.Columns, " "), unit) || !strings.Contains(r.Summary, strings.Join(table.Columns, " | ")) {
						t.Fatalf("lost units: %s %v", unit, table.Columns)
					}
					if view == "packet_tcp_throughput" && !strings.Contains(table.RowAnnotations()[0], " "+unit+"，") {
						t.Fatal("wrong window subtotal", unit)
					}
					if view != "packet_tcp_overlaps" {
						continue
					}
					basis, ok := table.NativeSourceTitleBasis()
					if !ok || !strings.Contains(basis.ReferenceLimit, "peer") || !strings.Contains(r.Summary, "对端") {
						t.Fatal("missing receiver boundary")
					}
					data, err := os.ReadFile(r.Observations[0].SourceRef.PayloadRef)
					var p struct {
						Overlaps pcapinput.TCPOverlapsResult `json:"packet_tcp_overlaps"`
					}
					if err != nil || json.Unmarshal(data, &p) != nil || len(p.Overlaps.Members) != 35 || len(table.Rows) != 35 {
						t.Fatal("incomplete roster")
					}
					for j, m := range p.Overlaps.Members {
						want := []string{fmt.Sprintf("%d.%03d", m.Elapsed/1000, m.Elapsed%1000), fmt.Sprintf("%d.%03d", m.Elapsed/1000, m.Elapsed%1000), strconv.FormatUint(m.Elapsed, 10), strconv.FormatUint(1000*m.Elapsed, 10)}[i]
						if table.Rows[j][2] != want || table.Rows[j][0] != fmt.Sprint(m.Record) {
							t.Errorf("row %d: %v want %s", j, table.Rows[j], want)
						}
					}
				}
				if !found {
					t.Error("missing distinct table", unit)
				}
			}
		})
	}
}
