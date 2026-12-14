package tool

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC396PacketTargetPublicSelection(t *testing.T) {
	path := hmc306PublicPCAP(t)
	bus, reg := dnsAttachment395(t, path)
	if !strings.Contains(bus.AttachedHitrace, "packet_target_ip") || !bytes.Contains((&TraceQuery{}).Parameters(), []byte("packet_target_ip")) {
		t.Fatal("missing target teaching")
	}
	for _, raw := range []string{
		`{"view":"packet_inventory","packet_target_ip":"192.0.2.1"}`,
		`{"view":"packet_dns","packet_target_ip":"192.0.2.1"}`,
		`{"view":"event_search","packet_target_ip":"192.0.2.1"}`,
		`{"view":"packet_flows","packet_target_ip":"192.0.2.1","limit":65}`,
		`{"view":"packet_flows","packet_target_ip":"192.0.2.1","pid":1}`,
		`{"view":"packet_flows","packet_target_ip":null}`,
		`{"view":"packet_flows","packet_target_ip":""}`,
		`{"view":"packet_flows","packet_target_ip":"fe80::1%en0"}`,
		`{"view":"packet_flows","packet_target_ip":"192.0.2.0/24"}`,
		`{"view":"packet_flows","packet_target_ip":"192.0.2.1:443"}`,
		`{"view":"packet_flows","packet_target_ip":["192.0.2.1"]}`,
	} {
		if r, err := reg.Execute(bus, "trace_query", json.RawMessage(raw)); err != nil || r.Success || len(r.Observations) > 0 {
			t.Fatalf("invalid scope published: %s %v", raw, err)
		}
	}
	ids := map[string]bool{}
	for _, ip := range []string{"", "192.0.2.1", "192.0.2.2", "192.0.2.253", "192.0.2.254"} {
		params := map[string]any{"view": "packet_flows", "limit": 1, "source": "path", "path": path}
		if ip != "" {
			params["packet_target_ip"] = ip
		}
		raw, _ := json.Marshal(params)
		r, err := reg.Execute(bus, "trace_query", raw)
		if err != nil || !r.Success || len(r.Observations) != 1 {
			t.Fatal(ip, err, r.Summary)
		}
		ref := r.Observations[0].SourceRef
		if ref.QueryScopeID == "" || ids[ref.QueryScopeID] || ref.ClockAlignment != "unaligned" {
			t.Fatal("selector identity collided", ip)
		}
		ids[ref.QueryScopeID] = true
		b, err := os.ReadFile(ref.PayloadRef)
		var payload tracequery.Result
		if err != nil || json.Unmarshal(b, &payload) != nil || payload.PacketFlows == nil {
			t.Fatal("missing payload", ip)
		}
		f := payload.PacketFlows
		if ip == "" {
			if f.Target != nil || f.PacketCount != 4 {
				t.Fatal("omission no longer selects all")
			}
		} else if f.Target == nil || f.Target.IP != ip || f.Target.ScannedPackets != 4 {
			t.Fatal("scope lost", ip)
		}
		if ip == "192.0.2.1" || ip == "192.0.2.2" {
			if f.PacketCount != 4 || len(f.Members) != 1 || *f.FlowCount != 2 || f.OmittedTrackedFlows != 1 {
				t.Fatal("target preview changed population", ip)
			}
		}
	}
	before, err := os.ReadFile(path)
	if err != nil || os.WriteFile(path, append(before, 1), 0600) != nil {
		t.Fatal("cannot stage malformed suffix")
	}
	bus, reg = dnsAttachment395(t, path)
	r, err := reg.Execute(bus, "trace_query", json.RawMessage(`{"view":"packet_flows","packet_target_ip":"192.0.2.253"}`))
	if err != nil || r.Success || len(r.Observations) != 0 || r.RawRef == "" || !strings.Contains(r.Summary, "192.0.2.253") {
		t.Fatal("malformed tail signed as a miss or lost the partial scope", err, r.Summary)
	}
}

func TestHMC396PacketTargetMissReal(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned original capture")
	}
	check := func() {
		b, err := os.ReadFile(path)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" {
			t.Fatal("pinned capture absent or changed")
		}
	}
	check()
	defer check()
	bus, reg := dnsAttachment395(t, path)
	for _, limit := range []int{1, 64} {
		raw := json.RawMessage(fmt.Sprintf(`{"source":"attached_trace","view":"packet_flows","packet_target_ip":"192.0.2.253","limit":%d}`, limit))
		r, err := reg.Execute(bus, "trace_query", raw)
		if err != nil || !r.Success || len(r.Observations) != 1 || r.TraceEvidenceAuthority != nil || r.Observations[0].SourceRef.QueryWindowKnown || len(bus.Mutable.TraceQueryCallWindows()) != 0 {
			t.Fatalf("limit=%d: no successful isolated packet target observation; repair=%v", limit, r.Repair != nil)
		}
		payload, err := os.ReadFile(r.Observations[0].SourceRef.PayloadRef)
		var result struct {
			Flows struct {
				Count   *uint64           `json:"flow_count"`
				Packets *uint64           `json:"packet_count"`
				Members []json.RawMessage `json:"members"`
				Target  struct {
					IP      string  `json:"ip"`
					Scanned uint64  `json:"scanned_packets"`
					Other   uint64  `json:"nonmatching_packets"`
					Unknown *uint64 `json:"unresolved_packets"`
				} `json:"target"`
			} `json:"packet_flows"`
		}
		if err != nil || json.Unmarshal(payload, &result) != nil {
			t.Fatal("missing raw endpoint observation")
		}
		f := result.Flows
		if f.Count == nil || *f.Count != 0 || f.Packets == nil || *f.Packets != 0 || f.Members == nil || len(f.Members) != 0 || f.Target.IP != "192.0.2.253" || f.Target.Scanned != 6101 || f.Target.Other != 6101 || f.Target.Unknown == nil || *f.Target.Unknown != 0 || bytes.Contains(payload, []byte("endpoint_a")) {
			t.Fatal("explicit target miss broadened, hidden, or treated as unresolved")
		}
		if !strings.Contains(r.Summary, f.Target.IP) || !strings.Contains(r.Summary, "6101") {
			t.Fatal("no target scope in tool handoff")
		}
		bus.AnalysisIR = nil
		bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: []types.ToolResult{r}})
		contract := types.BuildRuntimeMeasurementContract(types.ObservationLedgerInputFromBusContext(bus, 0))
		if contract == nil || len(contract.Choices()) != 1 {
			t.Fatal("missing summary or empty details granted row authority")
		}
		table := contract.Choices()[0]
		if !table.HasNativeRawFacts() || table.View != types.RuntimeMeasurementSummary || len(table.Rows) != 1 || !strings.Contains(strings.Join(table.Rows[0], "|"), "192.0.2.253|6101|6101|0|0") {
			t.Fatal("explicit native scope was lost in summary")
		}
		t.Logf("limit=%d scanned=6101 nonmatching=6101 unresolved=0 matched=0 groups=0 verified", limit)
	}
}
