package pcapinput

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func dnsTestFrame(response bool, family int) []byte {
	msg := []byte{0xfe, 0xed, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 7, 'P', 'R', 'I', 'V', 'A', 'T', 'E', 0, 0, 1, 0, 1}
	if response {
		msg[2] |= 0x80
		msg[13] = 'p'
	}
	ip, udp := ipv4UDP(), 20
	if family == 6 {
		ip, udp = hmc306IPv6(17, "2001:db8::3", "2001:db8::4", 1234, 53), 40
	}
	ip = append(ip, msg...)
	if family == 4 {
		binary.BigEndian.PutUint16(ip[2:], uint16(len(ip)))
	} else {
		binary.BigEndian.PutUint16(ip[4:], uint16(len(ip)-40))
	}
	binary.BigEndian.PutUint16(ip[udp+2:], 53)
	binary.BigEndian.PutUint16(ip[udp+4:], uint16(8+len(msg)))
	if response {
		ip = hmc306Reverse(ip, family)
	}
	f := hmc306Cooked(ip, 10, 4)
	if family == 6 {
		binary.BigEndian.PutUint16(f, 0x86dd)
	}
	return f
}

func TestDNSPublicPairIdentityControls(t *testing.T) {
	const dns = 48 // SLL2 + IPv4 + UDP in this fixture only
	request := dnsTestFrame(false, 4)
	mutations := map[string]func([]byte) []byte{
		"interface":          func(f []byte) []byte { f[7]++; return f },
		"address_family":     func(f []byte) []byte { return dnsTestFrame(true, 6) },
		"endpoint_address":   func(f []byte) []byte { f[35]++; return f },
		"endpoint_direction": func(f []byte) []byte { return append(f[:20], hmc306Reverse(f[20:], 4)...) },
		"client_port":        func(f []byte) []byte { f[43]++; return f },
		"id":                 func(f []byte) []byte { f[dns]++; return f },
		"opcode":             func(f []byte) []byte { f[dns+2] ^= 8; return f },
		"question_name":      func(f []byte) []byte { f[dns+13]++; return f },
		"question_type":      func(f []byte) []byte { f[dns+22]++; return f },
		"question_class":     func(f []byte) []byte { f[dns+24]++; return f },
		"vlan_domain":        func(f []byte) []byte { return hmc306Cooked(f[20:], 10, 0, 0) },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			path := putCapture(t, captureBytes(binary.LittleEndian, false, 276, 65535, request, mutate(dnsTestFrame(true, 4))))
			r, err := StreamDNS(t.Context(), path, 1, nil)
			if err != nil || r.RequestRecords != 1 || r.ResponseRecords != 1 || r.UniquePairs != 0 || r.OrphanResponses != 1 ||
				!reflect.DeepEqual(r.UnansweredRequestRecords, []uint64{1}) || len(r.Percentiles) != 0 {
				t.Fatalf("cross-key pairing: %+v %v", r, err)
			}
		})
	}
}

func TestDNSPublicPairPopulationBeforePreviewAndPrivacy(t *testing.T) {
	for _, family := range []int{4, 6} {
		for _, nano := range []bool{true, false} {
			q, r := dnsTestFrame(false, family), dnsTestFrame(true, family)
			other := append([]byte{}, q...)
			other[7]++
			data := captureBytes(binary.BigEndian, nano, 276, 65535, q, r, q, r, other)
			path := putCapture(t, data)
			got, err := StreamDNS(t.Context(), path, 1, []uint64{4, 4, 999})
			wantUnit := "capture_us"
			if nano {
				wantUnit = "capture_ns"
			}
			if err != nil || got.Status != "complete" || got.SourceVersionToken() == "" || got.ValidateCurrentSource() != nil ||
				got.Unit != wantUnit || got.CaptureRecords != 5 || got.PCAPSHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) ||
				got.RequestRecords != 3 || got.ResponseRecords != 2 || got.UniquePairs != 2 || got.UnansweredRequestCount != 1 ||
				!reflect.DeepEqual(got.UnansweredRequestRecords, []uint64{5}) ||
				!reflect.DeepEqual(got.Members, []DNSPair{{1, 2, 1}}) || !reflect.DeepEqual(got.SelectedPairs, []DNSPair{{3, 4, 1}}) ||
				len(got.Percentiles) != 6 || got.Percentiles[1] != (DNSPercentile{50, 1, DNSPair{1, 2, 1}}) ||
				got.Percentiles[3] != (DNSPercentile{95, 2, DNSPair{3, 4, 1}}) {
				t.Fatalf("capture family=%d nano=%v: %+v %v", family, nano, got, err)
			}
			raw, e := json.Marshal(got)
			if e != nil {
				t.Fatal(e)
			}
			edited := got
			edited.UniquePairs++
			var imported DNSResult
			if err := json.Unmarshal(raw, &imported); err != nil || imported.ValidateCurrentSource() == nil || edited.ValidateCurrentSource() == nil {
				t.Fatal("restored/edited capture receipt retained native authority")
			}
			for _, pattern := range []string{"private", "192.0.", "2001:db8", "1234:", path, "source_address", "source_port", "payload", "transaction_id"} {
				if bytes.Contains(bytes.ToLower(raw), []byte(pattern)) {
					t.Fatal("private field crossed wire")
				}
			}
			// Original generation cannot validate once an equivalent copy replaces it.
			replacement := putCapture(t, data)
			if err := os.Rename(replacement, path); err != nil {
				t.Fatal(err)
			}
			if got.ValidateCurrentSource() == nil {
				t.Fatal("replaced generation accepted")
			}
		}
	}
}

func TestDNSAmbiguousReuseIsNotNewLatency(t *testing.T) {
	q, r := dnsTestFrame(false, 4), dnsTestFrame(true, 4)
	path := putCapture(t, captureBytes(binary.LittleEndian, false, 276, 65535, r, q, q, r, q, r, r))
	got, err := StreamDNS(t.Context(), path, 5, nil)
	if err != nil || got.UniquePairs != 0 || got.AmbiguousRequests != 3 || got.AmbiguousResponses != 3 ||
		got.OrphanResponses != 1 || got.UnansweredRequestCount != 0 || len(got.Percentiles) != 0 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestDNSMissingInterfaceIsNotProofOfSameInterface(t *testing.T) {
	q, r := dnsTestFrame(false, 4), dnsTestFrame(true, 4)
	path := putCapture(t, captureBytes(binary.LittleEndian, false, 101, 65535, q[20:], r[20:]))
	got, e := StreamDNS(t.Context(), path, 1, nil)
	if e != nil || got.CaptureRecords != 2 || got.UnsupportedDNSRecords != 2 || got.UniquePairs != 0 || got.UnansweredRequestCount != 0 {
		t.Fatalf("unknown interface granted pair authority: %+v %v", got, e)
	}
}

func TestDNSIncompleteMessagesAndNegativeTimeAreNotLatencies(t *testing.T) {
	q, r := dnsTestFrame(false, 4), dnsTestFrame(true, 4)
	comp := append([]byte{}, q...)
	comp[60] = 0xc0
	multi := append([]byte{}, q...)
	multi[53] = 2
	frag := append([]byte{}, q...)
	frag[26] = 0x20
	trunc := append([]byte{}, q...)
	trunc[45]++
	shortQ := append([]byte{}, q...)
	shortQ[45] = byte(len(q) - 40 - 1)
	// snaplen/decoder budget cannot turn a truncated UDP message into a
	// complete transaction; hash still includes every physical byte.
	large := append(append([]byte{}, q...), make([]byte, 5000)...)
	binary.BigEndian.PutUint16(large[22:], uint16(len(large)-20))
	binary.BigEndian.PutUint16(large[44:], uint16(len(large)-40))
	data := captureBytes(binary.LittleEndian, false, 276, 65535, q, r, comp, multi, frag, trunc, shortQ, large)
	binary.LittleEndian.PutUint32(data[24+16+len(q)+4:], 35117)
	got, err := StreamDNS(t.Context(), putCapture(t, data), 64, nil)
	if err != nil || got.UniquePairs != 0 || got.InvalidTimePairs != 1 || got.RequestRecords != 1 || got.ResponseRecords != 1 ||
		got.UnsupportedDNSRecords != 5 || got.PCAPSHA256 != fmt.Sprintf("%x", sha256.Sum256(data)) {
		t.Fatalf("%+v %v", got, err)
	}
	partial := putCapture(t, data[:len(data)-1])
	if p, e := StreamDNS(t.Context(), partial, 1, nil); e == nil || p.Status != "" || p.PairRosterSHA256 != "" {
		t.Fatal("partial capture published")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := StreamDNS(ctx, partial, 1, nil); !errors.Is(e, context.Canceled) {
		t.Fatal("cancellation not retained")
	}
	if _, e := StreamDNS(t.Context(), partial, 1, []uint64{0}); e == nil {
		t.Fatal("zero ordinal accepted")
	}
}

func TestDNSOperandBudgetFailsClosed(t *testing.T) {
	q := dnsTestFrame(false, 4)
	packets := make([][]byte, maxDNSOperands+1)
	for i := range packets {
		packets[i] = q
	}
	r, e := StreamDNS(t.Context(), putCapture(t, captureBytes(binary.LittleEndian, false, 276, 65535, packets...)), 1, nil)
	if !errors.Is(e, errDNSBudget) || r.Status != "" || r.PCAPSHA256 != "" || len(r.Percentiles) != 0 {
		t.Fatal("budget overrun published a complete result")
	}
}

// This opt-in acceptance compares a real source fingerprint, every paired
// physical identity via a digest, multiple concurrent endpoints and six
// nearest-rank witnesses against an independent offline packet-byte oracle.
func TestDNSRealCaptureIndependentOracle(t *testing.T) {
	path := os.Getenv("CODRAX_HMC_REAL_DNS_PCAP")
	if path == "" {
		t.Skip("set CODRAX_HMC_REAL_DNS_PCAP to the pinned real capture")
	}
	r, e := StreamDNS(t.Context(), path, 1, []uint64{60, 62})
	if e != nil {
		t.Fatal(e)
	}
	if r.PCAPSHA256 != "099ddab49c3c957b5e311d11e8f9ba2e2d7a380f0910bd8becf27a394fbac91a" ||
		r.PairRosterSHA256 != "f3fe7162972b7bd50b3d6233f4553643e77b2b0c373fc0a40207fad2956c9a77" ||
		r.CaptureRecords != 6101 || r.RequestRecords != 228 || r.ResponseRecords != 226 || r.UniquePairs != 226 ||
		r.AmbiguousRequests+r.AmbiguousResponses+r.InvalidTimePairs+r.OrphanResponses+r.UnsupportedDNSRecords != 0 ||
		r.Unit != "capture_us" || r.PercentileRule != "nearest_rank" ||
		r.UnansweredRequestCount != 2 || !reflect.DeepEqual(r.UnansweredRequestRecords, []uint64{6091}) ||
		!reflect.DeepEqual(r.SelectedPairs, []DNSPair{{52, 60, 29804}, {54, 62, 27873}}) ||
		!reflect.DeepEqual(r.Percentiles, []DNSPercentile{
			{0, 1, DNSPair{3905, 3915, 19863}}, {50, 113, DNSPair{256, 273, 24837}}, {90, 204, DNSPair{2728, 2746, 29688}},
			{95, 215, DNSPair{4085, 4093, 31360}}, {99, 224, DNSPair{3881, 3902, 74221}}, {100, 226, DNSPair{4038, 4073, 88639}},
		}) {
		t.Fatalf("real capture numeric receipt mismatch: %+v", r)
	}
	full, e := StreamDNS(t.Context(), path, 4, []uint64{60, 62})
	if e != nil || full.PairRosterSHA256 != r.PairRosterSHA256 || !reflect.DeepEqual(full.UnansweredRequestRecords, []uint64{6091, 6094}) {
		t.Fatal("limited preview changed complete accounting")
	}
	raw, e := json.Marshal(full)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("redacted native DNS receipt: %s", raw)
}
