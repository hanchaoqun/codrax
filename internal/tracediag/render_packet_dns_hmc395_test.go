package tracediag

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/tracequery"
)

// Two pairs (one zero interval) and one unanswered request. Uncompressed
// labels and both IP addresses must remain private to the native decoder.
func hmc395DNSCapture(t *testing.T, partial bool) string {
	t.Helper()
	b := make([]byte, 24)
	binary.LittleEndian.PutUint32(b, 0xa1b23c4d)
	binary.LittleEndian.PutUint16(b[4:], 2)
	binary.LittleEndian.PutUint16(b[6:], 4)
	binary.LittleEndian.PutUint32(b[16:], 65535)
	binary.LittleEndian.PutUint32(b[20:], 276)
	for i, tick := range []uint32{1, 1, 2, 8, 9} {
		msg := []byte{55, 8, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 6, 'h', 'i', 'd', 'd', 'e', 'n', 0, 0, 1, 0, 1}
		frame := make([]byte, 48)
		frame[0], frame[7] = 8, 2
		ip, udp := frame[20:], frame[40:]
		ip[0], ip[9] = 0x45, 17
		binary.BigEndian.PutUint16(ip[2:], uint16(len(ip)+len(msg)))
		binary.BigEndian.PutUint16(udp[4:], uint16(len(udp)+len(msg)))
		a, bHost, src, dst := byte(1), byte(2), uint16(4000), uint16(53)
		if i%2 == 1 {
			msg[2] |= 0x80
			a, bHost, src, dst = bHost, a, dst, src
		}
		copy(ip[12:20], []byte{192, 0, 2, a, 192, 0, 2, bHost})
		binary.BigEndian.PutUint16(udp, src)
		binary.BigEndian.PutUint16(udp[2:], dst)
		frame = append(frame, msg...)
		n := uint32(len(frame))
		for _, word := range []uint32{1700000000, tick, n, n} {
			b = binary.LittleEndian.AppendUint32(b, word)
		}
		b = append(b, frame...)
	}
	if partial {
		b = append(b, 1)
	}
	path := filepath.Join(t.TempDir(), "capture.pcap")
	if err := os.WriteFile(path, b, 0400); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHMC395PacketDNSAtomicReportBudget(t *testing.T) {
	path := hmc395DNSCapture(t, false)
	q, err := tracequery.StreamPacketQuery(t.Context(), path, tracequery.ViewPacketDNS, 1)
	if err != nil {
		t.Fatal(err)
	}
	render := func(limit int) stepBody {
		return renderStepBody(&Step{View: q.Payload.View, effMaxLines: limit}, stepOutcome{result: &q.Payload})
	}
	full := render(120)
	report := strings.Join(full.lines, "\n")
	for _, token := range []string{
		"unit=capture_ns", "unique_pairs=2", "unanswered_request_count=1", "ambiguous_requests=0",
		"packet_dns.percentiles[0]: percentile=0 rank=1 request_record=1 response_record=2 elapsed=0",
		"packet_dns.percentiles[3]: percentile=95 rank=2 request_record=3 response_record=4 elapsed=6",
		"packet_dns.members[0]: request_record=1 response_record=2 elapsed=0",
		"packet_dns.unanswered_request_records[0]: 5",
	} {
		if !strings.Contains(report, token) {
			t.Fatalf("missing %q:\n%s", token, report)
		}
	}
	for _, token := range []string{"packet_dns.members[1]", ".DNSPair", "192.0.2.", "hidden", "1700000000", "event_count=", "line_count=", "clock_regressions=", filepath.Dir(path)} {
		if strings.Contains(report, token) {
			t.Errorf("private or invented identity: %s", token)
		}
	}
	for limit := 1; limit <= len(full.lines); limit++ {
		body := render(limit)
		if body.total != full.total || !reflect.DeepEqual(body.lines, full.lines[:limit]) || body.packet == nil {
			t.Fatalf("cap %d changed a pair or population", limit)
		}
	}
	if err := q.ValidateCurrentSource(); err != nil {
		t.Fatal("render mutated native evidence", err)
	}
}

func TestHMC395PacketDNSPublicReports(t *testing.T) {
	run := func(path string, version, cap int) (int, string) {
		t.Helper()
		var out bytes.Buffer
		n, err := Run(t.Context(), Options{
			ScriptPath: hmc310PacketBudgetScript(t, version, cap, tracequery.ViewPacketDNS),
			TracePath:  path, TraceInputPreparer: traceinput.NewCoordinator(traceinput.Options{}),
		}, &out)
		if err != nil {
			t.Fatal(err)
		}
		return n, out.String()
	}
	for _, v := range []int{1, 2} {
		for _, cap := range []int{1, 10, 100} {
			n, body := run(hmc395DNSCapture(t, false), v, cap)
			if n != 0 || !strings.Contains(body, "native_status=complete") {
				t.Fatalf("v%d cap=%d: %s", v, cap, body)
			}
			for _, item := range []struct {
				path, count string
			}{
				{"members", "displayed_members"},
				{"percentiles", "displayed_percentiles"},
				{"unanswered_request_records", "displayed_unanswered"},
			} {
				shown := strings.Count(body, "- packet_dns."+item.path+"[")
				if !strings.Contains(body, fmt.Sprintf(" %s=%d", item.count, shown)) {
					t.Fatalf("v%d cap=%d: %s count not bound to actual complete rows", v, cap, item.path)
				}
			}
		}
		n, body := run(hmc395DNSCapture(t, true), v, 100)
		if n != 1 || !strings.Contains(body, "pcap_dns_capture_incomplete") || strings.Contains(body, "unique_pairs=") || strings.Contains(body, "native_status=complete") {
			t.Fatalf("partial capture authorized a prefix: %s", body)
		}
	}
}
