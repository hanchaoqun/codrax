package tool

import (
	"bytes"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

func dnsAttachment395(t *testing.T, path string) (*types.BusContext, *Registry) {
	t.Helper()
	m, err := traceinput.Prepare(t.Context(), traceinput.Options{InputPath: path, PreviewBytes: 1024})
	if err != nil {
		t.Fatal(err)
	}
	bus := &types.BusContext{RepoRoot: t.TempDir(), WorkDir: t.TempDir(), AttachedTraceMaterial: m, AttachedHitrace: m.Preview(), Mutable: types.NewMutableState("dns capture"), AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{RuntimeArtifactScopeProfile: requestWindowTestProfile(10, 11)}}}
	reg := NewRegistry()
	RegisterDefaults(reg)
	return bus, reg
}

func TestHMC395PacketDNSPublicSelection(t *testing.T) {
	path := hmc303PCAP(t)
	bus, reg := dnsAttachment395(t, path)
	if !strings.Contains(bus.AttachedHitrace, "packet_dns") || !bytes.Contains((&TraceQuery{}).Parameters(), []byte("packet_dns")) {
		t.Error("DNS missing from attachment/tool teaching")
	}
	for _, raw := range []string{
		`{"view":"packet_dns","time_start":0}`, `{"view":"packet_dns","thread":"main"}`,
		`{"view":"packet_dns","line_end":1}`, `{"view":"packet_dns","limit":65}`, `{"view":"packet_dns","pid":7}`,
	} {
		r, err := reg.Execute(bus, "trace_query", json.RawMessage(raw))
		if err != nil || r.Success || r.Repair == nil || r.Repair.Metadata["stage"] != types.ToolRepairStageTraceSourceSelection || len(r.Observations) != 0 {
			t.Fatalf("invalid selector published or misrouted: %s %v", raw, err)
		}
	}
	raw := json.RawMessage(`{"view":"packet_dns","source":"attached_trace","limit":1}`)
	r, err := reg.Execute(bus, "trace_query", raw)
	if err != nil || !r.Success || len(r.Observations) != 1 || r.Observations[0].Predicate != "packet_dns_observation" || r.Observations[0].SourceRef.QueryWindowKnown || len(bus.Mutable.TraceQueryCallWindows()) != 0 || r.TraceEvidenceAuthority != nil {
		t.Fatalf("empty DNS inherited scheduler window or not published: %v %s", err, r.Summary)
	}
	if _, _, ok := bus.Mutable.ResolveTraceQueryWindowReplay(r.TraceQueryWindowReplay); ok {
		t.Fatal("minted scheduler replay")
	}
	payload, err := os.ReadFile(r.Observations[0].SourceRef.PayloadRef)
	var envelope map[string]json.RawMessage
	var d pcapinput.DNSResult
	if err != nil || json.Unmarshal(payload, &envelope) != nil || len(envelope) != 3 || json.Unmarshal(envelope["packet_dns"], &d) != nil || d.Status != "complete" || d.UniquePairs != 0 || d.CaptureRecords != 2 || len(d.Percentiles) != 0 {
		t.Fatal("empty scoped result differs from source")
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(before, 0), 0600); err != nil {
		t.Fatal(err)
	}
	for _, next := range []int{0, 1} {
		if next == 1 {
			bus, reg = dnsAttachment395(t, path)
		}
		if r, e := reg.Execute(bus, "trace_query", raw); e != nil || r.Success || len(r.Observations) != 0 {
			t.Fatalf("stale or partial source published: %d %v", next, e)
		}
	}
}

func TestHMC395PacketDNSClockPrecision(t *testing.T) {
	for _, tt := range []struct {
		n          uint64
		unit, want string
	}{
		{0, "capture_us", "0.000"},
		{31360, "capture_us", "31.360"},
		{1<<53 + 1, "capture_ns", "9007199254.740993"},
	} {
		if got := packetDNSMillis(tt.n, tt.unit); got != tt.want {
			t.Fatalf("%d %s: %s", tt.n, tt.unit, got)
		}
	}
}

func TestHMC395PacketDNSReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("requires reference PCAP")
	}
	for _, limit := range []int{1, 4, 64} {
		bus, reg := dnsAttachment395(t, path)
		params := map[string]any{"view": "packet_dns", "limit": limit}
		if limit == 64 {
			params["path"] = path
		}
		raw, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		r, err := reg.Execute(bus, "trace_query", raw)
		if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil || r.Observations[0].SourceRef.QueryWindowKnown {
			t.Fatalf("limit=%d: %v %s", limit, err, r.Summary)
		}
		payload, err := os.ReadFile(r.Observations[0].SourceRef.PayloadRef)
		var result struct {
			DNS pcapinput.DNSResult `json:"packet_dns"`
		}
		if err != nil || json.Unmarshal(payload, &result) != nil || result.DNS.PairRosterSHA256 != "f3fe7162972b7bd50b3d6233f4553643e77b2b0c373fc0a40207fad2956c9a77" || len(result.DNS.Members) != limit {
			t.Fatalf("limit=%d: unexpected pair roster %s, %v", limit, result.DNS.PairRosterSHA256, err)
		}
		bus.AnalysisIR = nil
		bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
		c := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
		if c == nil || len(c.Choices()) != 3 {
			t.Fatalf("limit=%d: missing native tables", limit)
		}
		for _, table := range c.Choices() {
			if !table.HasNativeRawFacts() {
				t.Fatalf("unsealed %s", table.View)
			}
			basis, ok := table.NativeSourceTitleBasis()
			if !ok || basis.ReferenceLimit == "" || !basis.RequireCitedRows || basis.QueryWindow != "" {
				t.Fatalf("missing row-level scope %s: %+v", table.View, basis)
			}
			changed := table.Clone()
			changed.Rows[0][0] = "unverified"
			if changed.HasNativeRawFacts() {
				t.Fatal("mutated row retained authority")
			}
			switch table.View {
			case types.RuntimeMeasurementSummary:
				if len(table.Rows) != 1 || strings.Join(table.Rows[0], " ") != "6101 228 226 226 2 0 0 0 0 0" {
					t.Fatalf("summary %v", table.Rows)
				}
			case types.RuntimeMeasurementDistribution:
				const p95 = "P95 | 226 | 215 | 4085 | 4093 | 31.360"
				if len(table.Rows) != 6 || strings.Join(table.Rows[3], " | ") != p95 || !strings.Contains(r.Summary, "[3] "+p95) {
					t.Fatalf("percentiles %v", table.Rows)
				}
			case types.RuntimeMeasurementMembers:
				unmatched := min(limit, 2)
				if len(table.Rows) != limit+unmatched {
					t.Fatalf("preview size %d", len(table.Rows))
				}
				for i, n := range []int{6091, 6094}[:unmatched] {
					if strings.Join(table.Rows[i], " ") != "未见回复 "+strconv.Itoa(n)+" — —" {
						t.Fatalf("unmatched %v", table.Rows[i])
					}
				}
			default:
				t.Fatalf("unexpected %s", table.View)
			}
		}
	}
}
