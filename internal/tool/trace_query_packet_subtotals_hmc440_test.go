package tool

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func packetReceipt440(t *testing.T, path, view string, limit int) (types.ToolResult, *types.RuntimeMeasurementContract) {
	t.Helper()
	bus, reg := dnsAttachment395(t, path)
	r, err := reg.Execute(bus, "trace_query", json.RawMessage(fmt.Sprintf(`{"view":"%s","limit":%d}`, view, limit)))
	if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil {
		t.Fatalf("missing %s measurement: %v", view, err)
	}
	bus.AnalysisIR = nil
	bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
	c := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
	if c == nil || len(c.Choices()) == 0 {
		t.Fatal("no current contract")
	}
	for _, table := range c.Choices() {
		if !table.HasNativeRawFacts() {
			t.Fatal("lost native seal")
		}
	}
	return r, c
}

func TestHMC440PacketInventoryExceptions(t *testing.T) {
	for _, truncated := range []int{0, 1} {
		path := hmc303PCAP(t)
		if truncated == 1 {
			// Only the second record is short; the preview omits it.
			body, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			binary.LittleEndian.PutUint32(body[24+16+48+12:], 49)
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
		}
		r, c := packetReceipt440(t, path, "packet_inventory", 1)
		want := fmt.Sprintf("采集截断 %d 条，未截断 %d 条", truncated, 2-truncated)
		if !strings.Contains(r.Summary, want) || len(c.Choices()) != 3 {
			t.Fatalf("missing full-file split: %s", want)
		}
		for _, table := range c.Choices() {
			if table.View == types.RuntimeMeasurementSummary {
				a := table.RowAnnotations()
				if len(a) != 1 || !strings.Contains(a[0], want) {
					t.Fatal("exception split not bound to summary[0]")
				}
			}
		}
	}
	r, _ := packetReceipt440(t, hmc303PCAP(t), "packet_tcp_handshakes", 1)
	if !strings.Contains(r.Summary, "不代表服务端数量") || !strings.Contains(r.Summary, "中间包") {
		t.Fatal("missing handshake identity boundary")
	}
}

func TestHMC440PacketWindowReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC303_PCAP_FIXTURE")
	if path == "" {
		t.Skip("requires original SLL2 capture")
	}
	for _, limit := range []int{1, 64} {
		r, c := packetReceipt440(t, path, "packet_tcp_throughput", limit)
		if len(c.Choices()) != 2 || !strings.Contains(r.Summary, "重复 8148 B") {
			t.Fatal("missing native first window subtotal")
		}
		for _, table := range c.Choices() {
			if table.View != types.RuntimeMeasurementMembers {
				continue
			}
			n := min(limit, 6)
			a := table.RowAnnotations()
			if len(a) != n*3 || len(table.Rows) != n*3 {
				t.Fatal("changed row identity or missing annotation")
			}
			for i, repeated := range []int{8148, 93, 446, 4468, 9554, 1021}[:n] {
				note := a[3*i]
				if a[3*i+1] != note || a[3*i+2] != note || !strings.Contains(note, fmt.Sprintf("重复 %d B", repeated)) ||
					!strings.Contains(note, fmt.Sprintf("行 %d–%d", 3*i, 3*i+2)) || strings.Count(strings.Join(table.Notes, "\n"), note) != 1 {
					t.Fatalf("window %d not bound once: %s", i, note)
				}
			}
			if n == 6 {
				for _, part := range []string{"25000.000 ms", "负载 1031484 B", "首见 1030463 B", "1883.283409", "52947/1030463", "5.138%"} {
					if !strings.Contains(a[15], part) {
						t.Errorf("tail lacks %s: %s", part, a[15])
					}
				}
			} else if strings.Contains(strings.Join(table.Notes, "\n"), "1030463") {
				t.Fatal("preview acquired omitted window")
			}
			changed := table.Clone()
			changed.Notes[changed.RowNoteIndices[0]] += "!"
			if changed.HasNativeRawFacts() || changed.RowAnnotations()[0] != "" {
				t.Fatal("edited note retained authority or row binding")
			}
		}
	}
}

func TestHMC440PacketWindowBudgetAndUnknowns(t *testing.T) {
	p := pcapinput.TCPThroughputResult{TimeUnit: "nanoseconds", Members: make([]pcapinput.TCPThroughputWindow, 64)}
	for i := range p.Members {
		p.Members[i].StartOffset = uint64(i) * 5_000_000_000
		p.Members[i].ObservedDuration = 5_000_000_000
	}
	p.Members[62].Unattributed = pcapinput.TCPDataRate{DataPackets: 1, DataBytes: 1000, DistinctBytes: 1000}
	p.Members[63].ObservedDuration = 0
	p.Members[63].Unattributed = pcapinput.TCPDataRate{DataPackets: 1, DataBytes: 1000, RepeatedBytes: 1000}
	r := types.ObservationRecord{ID: "windows"}
	out := packetTCPThroughputPublication(r, p)
	body, err := json.Marshal(out)
	a := out.Tables[1].RowAnnotations()
	if err != nil || len(body) > 64<<10 || len(a) != 192 || !out.Tables[1].IsValid() {
		t.Fatal("64-window receipt lost or too large", len(body), len(a))
	}
	if !strings.Contains(a[0], "首见占比 —") || !strings.Contains(a[0], "0 kbit/s") || !strings.Contains(a[186], "1.6 kbit/s") || !strings.Contains(a[189], "— kbit/s") || !strings.Contains(a[189], "首见占比 —") {
		t.Fatal("zero, unknown, or nanosecond clock lost", a[0], a[186], a[189])
	}
	r.SourceRef.PayloadRef = strings.Repeat("p", 22000)
	large := packetTCPThroughputPublication(r, p)
	large.Source.RawRef = r.SourceRef.PayloadRef
	b, err := json.Marshal(large)
	if err != nil || len(b) > 64<<10 || len(large.Tables[1].Rows) != 192 || len(large.Tables[1].RowAnnotations()) != 0 || !large.Tables[1].IsValid() {
		t.Fatalf("optional notes displaced original receipt: %d bytes", len(b))
	}
}
