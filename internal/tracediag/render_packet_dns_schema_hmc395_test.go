package tracediag

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/tracequery"
)

const packetDNSSchemaAddition = "PacketDNS|*pcapinput.DNSResult|packet_dns,omitempty"

// Reverse just the new first public field; every historical schema still
// checks its original types, order, tags and digest.
func resultSchemaBeforePacketDNS(t *testing.T, schema string) string {
	t.Helper()
	schema = resultSchemaBeforeTCPHandshakes(t, schema)
	schema = schemaBeforeWorkbenchFrames(t, reflect.TypeOf(tracequery.Result{}), schema)
	previous, ok := strings.CutPrefix(schema, packetDNSSchemaAddition+";")
	if !ok || strings.Contains(previous, packetDNSSchemaAddition) {
		t.Fatal("expected one reviewed optional packet DNS field before packet flows")
	}
	return previous
}

func TestHMC395PacketDNSResultSchemaAddsOnlyReviewedOptionalField(t *testing.T) {
	typ := reflect.TypeOf(tracequery.Result{})
	_, schema := detailSchemaFingerprint(typ)
	previous := resultSchemaBeforePacketDNS(t, schema)
	sum := sha256.Sum256([]byte(previous))
	if got := hex.EncodeToString(sum[:]); got != "35cf3dc4d2457f636f9aae0b8fff71bd248c09695a4a09f3e0725a1a2553bddf" {
		t.Fatalf("packet DNS changed another Result field: got=%s", got)
	}
	if policySkipsDetailField(&nonEventDetailPolicy, typ, "PacketDNS") || resultMetaFields["PacketDNS"] {
		t.Fatal("packet DNS lost its independent detail surface")
	}
	for _, present := range []bool{false, true} {
		var result tracequery.Result
		if present {
			result.PacketDNS = &pcapinput.DNSResult{}
		}
		raw, err := json.Marshal(result)
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(raw, &fields) != nil || (fields["packet_dns"] != nil) != present {
			t.Fatal("packet DNS optionality changed", err)
		}
	}
}

func TestHMC395PacketDNSExactDetailTypes(t *testing.T) {
	want := map[reflect.Type]string{
		reflect.TypeOf(pcapinput.DNSResult{}):     "View|string|view;Status|string|status;Scope|string|scope;PCAPSHA256|string|pcap_sha256;CaptureRecords|uint64|capture_records;RequestRecords|uint64|request_records;ResponseRecords|uint64|response_records;UniquePairs|uint64|unique_pairs;UnansweredRequestCount|uint64|unanswered_request_count;UnansweredRequestRecords|[]uint64|unanswered_request_records;OrphanResponses|uint64|orphan_responses;AmbiguousRequests|uint64|ambiguous_requests;AmbiguousResponses|uint64|ambiguous_responses;InvalidTimePairs|uint64|invalid_time_pairs;UnsupportedDNSRecords|uint64|unsupported_dns_records;PercentileRule|string|percentile_rule;Unit|string|unit;Percentiles|[]pcapinput.DNSPercentile|percentiles;Members|[]pcapinput.DNSPair|members;SelectedPairs|[]pcapinput.DNSPair|selected_pairs;PairRosterSHA256|string|pair_roster_sha256",
		reflect.TypeOf(pcapinput.DNSPercentile{}): "Percentile|int|percentile;Rank|int|rank;DNSPair|pcapinput.DNSPair|",
		reflect.TypeOf(pcapinput.DNSPair{}):       "RequestRecord|uint64|request_record;ResponseRecord|uint64|response_record;Elapsed|uint64|elapsed",
	}
	if len(want) != len(packetDNSExactDetailTypes) {
		t.Fatal("unreviewed DNS type admitted")
	}
	for typ, expected := range want {
		_, schema := detailSchemaFingerprint(typ)
		if !packetDNSExactDetailTypes[typ] || schema != expected {
			t.Errorf("DNS %s binding or detail schema drifted: %s", typ.Name(), schema)
		}
	}
}
