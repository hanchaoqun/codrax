package tracediag

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/traceinput"
)

func TestHMC396PacketTargetRejectsBeforePreparation(t *testing.T) {
	for _, v := range []int{1, 2} {
		for _, bad := range []string{
			"packet_inventory, packet_target_ip: 192.0.2.1",
			"packet_dns, packet_target_ip: 192.0.2.1",
			"event_search, packet_target_ip: 192.0.2.1",
			"format_census, packet_target_ip: 192.0.2.1",
			"packet_flows, packet_target_ip: null",
			"packet_flows, packet_target_ip: ~",
			"packet_flows, packet_target_ip: ''",
			"packet_flows, packet_target_ip: ' 192.0.2.1'",
			"packet_flows, packet_target_ip: 'fe80::1%en0'",
			"packet_flows, packet_target_ip: 192.0.2.1:443",
			"packet_flows, packet_target_ip: 192.0.2.0/24",
			"packet_flows, packet_target_ip: [192.0.2.1]",
			"packet_flows, packet_target_ip: {ip: 192.0.2.1}",
			"packet_flows, packet_target_ip: !!binary MTkyLjAuMi4x",
			"packet_flows, packet_target_ip: 192.0.2.1, typo: 42",
			"packet_flows, <<: {packet_target_ip: null}",
		} {
			path, _, _ := writeRunFixtures(t, fmt.Sprintf("version: %d\nsteps:\n  - {label: fail, view: %s}\n", v, bad))
			var report bytes.Buffer
			prep := &hmc308TrackingPreparer{delegate: traceinput.NewCoordinator(traceinput.Options{})}
			_, err := Run(t.Context(), Options{ScriptPath: path, TracePath: path + ".absent", TraceInputPreparer: prep}, &report)
			if err == nil || !strings.Contains(err.Error(), "packet_target_ip") || prep.calls != 0 || report.Len() != 0 {
				t.Fatalf("v%d invalid %q: err=%v preparations=%d report=%s", v, bad, err, prep.calls, report.String())
			}
		}
	}
}

func TestHMC396PacketTargetScriptRun(t *testing.T) {
	capture := hmc308PacketFile(t, 2, false)
	for _, v := range []int{1, 2} {
		for _, tc := range []struct {
			raw, canonical string
			matches        int
		}{
			{"", "", 2},
			{"192.0.2.1", "192.0.2.1", 2},
			{"192.0.2.2", "192.0.2.2", 2},
			{"2001:0db8:0::1", "2001:db8::1", 0},
		} {
			script := fmt.Sprintf("version: %d\nsteps:\n  - label: flows\n    view: packet_flows\n", v)
			if tc.raw != "" {
				script += "    packet_target_ip: " + tc.raw + "\n"
			}
			path, _, _ := writeRunFixtures(t, script)
			var report bytes.Buffer
			failed, err := Run(t.Context(), Options{ScriptPath: path, TracePath: capture, TraceInputPreparer: traceinput.NewCoordinator(traceinput.Options{})}, &report)
			body := report.String()
			if err != nil || failed != 0 || !strings.Contains(body, fmt.Sprintf("packet_count=%d", tc.matches)) || strings.Contains(body, "packet_flows.members[") != (tc.matches != 0) {
				t.Fatalf("v%d target %q: err=%v failed=%d report=%s", v, tc.raw, err, failed, body)
			}
			if tc.raw == "" {
				if strings.Contains(body, "packet_target_ip=") || strings.Contains(body, "packet_flows.target") {
					t.Fatalf("v%d omitted target changed unfiltered report: %s", v, body)
				}
				continue
			}
			want := fmt.Sprintf("packet_flows.target: ip=%s scanned_packets=2 nonmatching_packets=%d unresolved_packets=0", tc.canonical, 2-tc.matches)
			if !strings.Contains(body, "packet_target_ip="+tc.raw+" ") || !strings.Contains(body, want) {
				t.Fatalf("v%d target %q: missing original echo or native selection %q: %s", v, tc.raw, want, body)
			}
		}
	}
}
