package tracequery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
)

func TestHMC395PacketDNSCatalogAndSourceBinding(t *testing.T) {
	got, err := TraceCapabilities("packet_dns", true)
	c := ViewCapacityFor(ViewPacketDNS)
	if err != nil || len(got.Views) != 1 || len(got.Metrics) != 1 || got.Metrics[0].ID != ViewPacketDNS ||
		!reflect.DeepEqual(got.Views[0].InputFormats, []string{"pcap"}) || !reflect.DeepEqual(got.Views[0].Limitations, []string{PacketDNSTeaching}) ||
		!IsPacketView(ViewPacketDNS) || c.DefaultLimit != pcapinput.DefaultLimit || c.MaxLimit != pcapinput.MaxLimit ||
		c.Execution != ExecutionStreamingPacket || got.Views[0].Execution.CoordinateDomain != "packet_source_native_clock" {
		t.Fatal("missing or inconsistent packet DNS catalog", err)
	}
	path := hmc308Capture(t, nil)
	r, err := StreamPacketQuery(t.Context(), path, ViewPacketDNS, 0)
	if err != nil || r.ValidateCurrentSource() != nil || r.SourceVersionToken() == "" {
		t.Fatal("empty valid capture must retain its identity", err)
	}
	d := r.Payload.PacketDNS
	if d == nil || d.Status != "complete" || d.CaptureRecords != 0 || d.UniquePairs != 0 || d.Members == nil ||
		d.Percentiles == nil || len(d.Percentiles) != 0 || d.PairRosterSHA256 == "" || d.SourceVersionToken() != r.SourceVersionToken() {
		t.Fatal("empty packet DNS query produced partial or invented evidence")
	}
	raw, err := json.Marshal(r)
	var restored PacketQueryResult
	if err != nil || json.Unmarshal(raw, &restored) != nil || restored.ValidateCurrentSource() == nil ||
		restored.SourceVersionToken() != "" || restored.Payload.PacketDNS.ValidateCurrentSource() == nil {
		t.Fatal("JSON restoration granted authority")
	}
	d.UniquePairs++
	if r.ValidateCurrentSource() == nil {
		t.Fatal("changed count retained authority")
	}
	d.UniquePairs--
	if err := os.Rename(hmc308Capture(t, nil), path); err != nil {
		t.Fatal(err)
	}
	if r.ValidateCurrentSource() == nil {
		t.Fatal("replaced capture retained authority")
	}
}

func TestHMC395PacketDNSRejectsInvalidOrIncompleteInput(t *testing.T) {
	path := hmc308Capture(t, []byte{1})
	for _, limit := range []int{-1, 65, 1} {
		r, err := StreamPacketQuery(t.Context(), path, ViewPacketDNS, limit)
		if err == nil || !reflect.DeepEqual(r, PacketQueryResult{}) || r.ValidateCurrentSource() == nil ||
			(limit == 1) != strings.Contains(err.Error(), "pcap_dns_capture_incomplete") {
			t.Fatalf("limit=%d: unexpected rejection or partial result: %v", limit, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := StreamPacketQuery(ctx, path, ViewPacketDNS, 1); !errors.Is(err, context.Canceled) || r.SourceVersionToken() != "" {
		t.Fatal("canceled request retained authority")
	}
}

func TestHMC395PacketDNSRealCaptureIndependentOracle(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned original")
	}
	// Both the independent physical-record oracle and the standalone
	// stream must agree with the query. The percentile can reference a
	// record beyond every preview without authorizing a new transaction.
	for _, limit := range []int{1, 0, 64} {
		r, err := StreamPacketQuery(t.Context(), path, ViewPacketDNS, limit)
		if err != nil || r.ValidateCurrentSource() != nil || r.Payload.PacketDNS == nil {
			t.Fatal("missing packet DNS query", err)
		}
		d := r.Payload.PacketDNS
		native, err := pcapinput.StreamDNS(t.Context(), path, limit, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(r.Payload)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 3 || string(fields["view"]) != `"packet_dns"` || fields["source_path"] == nil {
			t.Fatal("packet result acquired unrelated fields")
		}
		want, err := json.Marshal(native)
		shown := limit
		if shown == 0 {
			shown = pcapinput.DefaultLimit
		}
		if err != nil || !bytes.Equal(want, fields["packet_dns"]) || len(d.Members) != shown || len(d.UnansweredRequestRecords) != min(shown, 2) ||
			d.CaptureRecords != 6101 || d.Unit != "capture_us" || d.UniquePairs != 226 || d.RequestRecords != 228 || d.ResponseRecords != 226 ||
			d.PCAPSHA256 != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" ||
			d.PairRosterSHA256 != "f3fe7162972b7bd50b3d6233f4553643e77b2b0c373fc0a40207fad2956c9a77" ||
			len(d.Percentiles) != 6 || d.Percentiles[3] != (pcapinput.DNSPercentile{Percentile: 95, Rank: 215, DNSPair: pcapinput.DNSPair{RequestRecord: 4085, ResponseRecord: 4093, Elapsed: 31360}}) {
			t.Fatalf("limit=%d: population, units or witnesses changed", limit)
		}
	}
}
