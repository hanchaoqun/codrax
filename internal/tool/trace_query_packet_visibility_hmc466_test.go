package tool

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A real scan can have no truncated frames, yet no evidence that every
// packet was captured. Timing variation comes from the full scan, while
// each exception's cutoff must come from its own retained member.
func TestHMC466PacketVisibilityReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC303_PCAP_FIXTURE")
	if path == "" {
		t.Skip("requires original SLL2 capture")
	}
	for _, v := range []string{"packet_inventory", "packet_flows", "packet_tcp_first_byte", "packet_tcp_handshakes", "packet_tcp_overlaps", "packet_tcp_throughput", "packet_dns"} {
		r, c := packetReceipt440(t, path, v, 1)
		for _, tab := range c.Choices() {
			b, ok := tab.NativeSourceTitleBasis()
			if !ok || !b.RequireCitedRows || tab.HasNativeMeasurementFacts() || !strings.Contains(b.ReferenceLimit, "complete capture") || !strings.Contains(b.ReferenceLimit, "absent") {
				t.Errorf("%s/%s: lost visibility limits or upgraded authority", v, tab.View)
			}
			notes := strings.Join(tab.Notes, " ")
			for _, want := range []string{"不证明采集完整", "未解码不代表内容不存在"} {
				if !strings.Contains(notes, want) || strings.Count(r.Summary, want) != 1 {
					t.Errorf("%s/%s: missing or repeated %q", v, tab.View, want)
				}
			}
			if v == "packet_tcp_handshakes" && tab.View == types.RuntimeMeasurementSummary {
				a := tab.RowAnnotations()
				for _, want := range []string{"极差 26.120 ms", "极差 22.236 ms", "极差 41.900 ms"} {
					if len(a) != 1 || !strings.Contains(r.Summary, want) || !strings.Contains(a[0], want) {
						t.Errorf("missing full-scan spread despite prefix: %s", want)
					}
				}
			}
			if v == "packet_tcp_first_byte" && (strings.Contains(r.Summary, "截止包 2553") || len(tab.RowDetails()) != 0) {
				t.Fatal("prefix inherited non-retained cutoffs")
			}
		}
	}
	r, c := packetReceipt440(t, path, "packet_tcp_first_byte", 64)
	for _, tab := range c.Choices() {
		if tab.View != types.RuntimeMeasurementMembers {
			continue
		}
		rows := tab.RowDetails()
		if len(rows) != 23 {
			t.Fatal("missing original row alignment")
		}
		for i, d := range rows {
			want := map[int]string{13: "SYN 2194，截止包 2553", 16: "SYN 4218，截止包 4686"}[i]
			if want == "" && d != "" || want != "" && (!strings.Contains(d, want) || !strings.Contains(r.Summary, d) || !strings.Contains(d, "发起后未见反向数据")) {
				t.Errorf("bad missing witness at row %d: %q", i, d)
			}
		}
		tab.RowDetailOffsets[1]++
		if tab.HasNativeRawFacts() {
			t.Fatal("changed exception binding retained authority")
		}
		return
	}
	t.Fatal("missing retained roster")
}

func TestHMC466PacketRangeBudget(t *testing.T) {
	span := pcapinput.IntervalRange{Count: 2,
		Min: pcapinput.IntervalWitness{Ticks: 8001, Record: 11},
		Max: pcapinput.IntervalWitness{Ticks: 8002, Record: 12, Index: 1},
	}
	build := func(pad int) types.RuntimeMeasurementPublication {
		p := types.RuntimeMeasurementPublication{Tables: []types.RuntimeMeasurementTable{
			{Label: strings.Repeat("s", pad), Rows: [][]string{{"2"}}},
			{Rows: [][]string{{"11"}}},
		}}
		packetMillis.addRanges(p, "nanoseconds", "SYN", packetIntervalColumn{"时差", span})
		return p
	}
	p := build(0)
	if a := p.Tables[0].RowAnnotations(); len(a) != 1 || !strings.Contains(a[0], "极差 0.000001 ms") {
		t.Fatal("sub-microsecond variation lost")
	}
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	tight := build(packetPublicationLimit - len(b) + 1)
	a := tight.Tables[0].RowAnnotations()
	if !fitsPacketPublication(tight) || len(a) != 1 || strings.Contains(a[0], "极差") ||
		!strings.Contains(a[0], "0.008001 ms（SYN 11，明细行 0）") || !strings.Contains(a[0], "0.008002 ms（SYN 12，未保留明细）") {
		t.Fatal("optional spread displaced a full-scan witness")
	}
}

func TestHMC466PacketCutoffMeansObservationOnly(t *testing.T) {
	early := &pcapinput.TCPDataPoint{Record: 4}
	a := &pcapinput.TCPDataPoint{Record: 5}
	elapsed := uint64(0)
	b := &pcapinput.TCPDataPoint{Record: 6, StreamOffset: 2, FromInitiator: &elapsed}
	p := pcapinput.TCPFirstByteResult{
		Status: "complete", PacketCount: 88, EligibleOpenings: 3, Shown: 3, WithInitiatorData: 2, WithFirstReverse: 2,
		Members: []pcapinput.TCPFirstByte{
			{SYNRecord: 1, InitiatorData: a, FirstReverse: b, ReverseStreamStart: early, UnanchoredReverse: early},
			{SYNRecord: 2, InitiatorData: a, FirstReverse: b, CloseRecord: 6},
			{SYNRecord: 3, UnanchoredReverse: early},
		},
	}
	pub := packetTCPFirstBytePublication(types.ObservationRecord{ID: "missing"}, p)
	rows := pub.Tables[1].RowDetails()
	if len(rows) != 3 || !strings.Contains(rows[0], "截止包 88（文件末包）") || !strings.Contains(rows[0], "早于发起") ||
		!strings.Contains(rows[1], "截止包 6") || !strings.Contains(rows[1], "未见反向流起点") ||
		!strings.Contains(rows[2], "未见发起首数据") || strings.Contains(rows[2], "未见反向数据") {
		t.Fatalf("missing reasons or scope mixed: %v", rows)
	}
}
