package tool

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC461PacketTimingReferenceReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC303_PCAP_FIXTURE")
	if path == "" {
		t.Skip("requires original SLL2 capture")
	}
	for _, tc := range []struct {
		view  string
		limit int
	}{
		{"packet_tcp_first_byte", 1}, // no witness for the later stream start
		{"packet_tcp_first_byte", 7}, // the later start is retained, not every opening
		{"packet_tcp_first_byte", 64},
		{"packet_tcp_handshakes", 1}, {"packet_tcp_overlaps", 1},
		{"packet_dns", 1}, {"packet_tcp_throughput", 1},
	} {
		bus, reg := dnsAttachment395(t, path)
		raw, _ := json.Marshal(map[string]any{"source": "attached_trace", "view": tc.view, "limit": tc.limit, "packet_duration_unit": "us"})
		r, err := reg.Execute(bus, "trace_query", raw)
		if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil {
			t.Fatalf("%+v: %v %.140s", tc, err, r.Summary)
		}
		bus.AnalysisIR = nil
		bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
		c := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
		if c == nil || len(c.Choices()) < 2 {
			t.Fatalf("%+v: missing native tables", tc)
		}
		for _, table := range c.Choices() {
			if table.View == types.RuntimeMeasurementSummary && tc.view == "packet_tcp_overlaps" {
				continue // counts only; no intervals here
			}
			basis, ok := table.NativeSourceTitleBasis()
			if !ok || !basis.RequireCitedRows || !table.HasNativeRawFacts() || !strings.Contains(basis.ReferenceLimit, "capture point") || !strings.Contains(basis.ReferenceLimit, "app RTT") {
				t.Errorf("%+v %s: inadequate attribution boundary: %s", tc, table.View, basis.ReferenceLimit)
			}
			want := []string{"采集点自身", "应用往返"}
			if tc.view == "packet_tcp_first_byte" {
				if !strings.Contains(basis.ReferenceLimit, "both intervals") {
					t.Errorf("%+v %s: no comparable cohort", tc, table.View)
				}
				want = append(want, "两项间隔均有值 21 组", "同包 20、异包 1", "两项均缺 2 组")
				if tc.limit == 1 {
					want = append(want, "异包明细仅保留 0/1")
					if strings.Contains(r.Summary, "间隔相等 21 组") {
						t.Fatal("unseen later record supplied timestamp equality")
					}
				} else {
					want = append(want, "间隔相等 21 组、不同 0 组")
				}
			}
			for _, fact := range want {
				if !strings.Contains(r.Summary, fact) || !strings.Contains(strings.Join(table.Notes, " "), fact) {
					t.Errorf("%+v %s: missing %q in preview or publication", tc, table.View, fact)
				}
			}
		}
	}
}

func TestHMC461PacketFirstByteMissingIsNotATie(t *testing.T) {
	zero, one := uint64(0), uint64(1)
	anchor := &pcapinput.TCPDataPoint{Record: 6}
	first := &pcapinput.TCPDataPoint{Record: 7, StreamOffset: 10, FromInitiator: &zero}
	early := &pcapinput.TCPDataPoint{Record: 5}
	later := &pcapinput.TCPDataPoint{Record: 8, FromInitiator: &one}
	p := pcapinput.TCPFirstByteResult{
		EligibleOpenings: 4, WithInitiatorData: 3, WithFirstReverse: 2, WithReverseStart: 1, StartSeenLater: 1,
		Shown: 4, TimeUnit: "nanoseconds", Members: []pcapinput.TCPFirstByte{
			{InitiatorData: anchor, FirstReverse: first, ReverseStreamStart: later},
			{InitiatorData: anchor, FirstReverse: first, UnanchoredReverse: early, ReverseStreamStart: early},
			{InitiatorData: anchor}, {UnanchoredReverse: early, ReverseStreamStart: early},
		},
	}
	pub := packetTCPFirstBytePublication(types.ObservationRecord{ID: "coverage"}, p)
	for _, table := range pub.Tables {
		notes := strings.Join(table.Notes, " ")
		for _, fact := range []string{"两项间隔均有值 1 组", "仅首见间隔有值 1 组", "两项均缺 2 组", "未见发起首数据包 1 组", "间隔相等 0 组、不同 1 组"} {
			if !strings.Contains(notes, fact) {
				t.Errorf("%s: missing %q", table.View, fact)
			}
		}
	}
	if row := pub.Tables[1].Rows[1]; row[7] != "0.000000" || row[9] != "—" {
		t.Fatalf("clock tie or earlier start changed: %v", row)
	}
	empty := packetTCPFirstBytePublication(types.ObservationRecord{ID: "none"}, pcapinput.TCPFirstByteResult{})
	if notes := strings.Join(empty.Tables[0].Notes, " "); !strings.Contains(notes, "无可比较的间隔") || strings.Contains(notes, "间隔相等") {
		t.Fatalf("empty population claimed timing comparison: %s", notes)
	}
}
