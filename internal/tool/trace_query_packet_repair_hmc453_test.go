package tool

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC453PacketSelectionRepair(t *testing.T) {
	for _, view := range tracequery.CanonicalViewNames() {
		if !tracequery.IsPacketView(view) {
			continue
		}
		t.Run(view, func(t *testing.T) {
			c := tracequery.ViewCapacityFor(view)
			if c.MaxLimit != pcapinput.MaxLimit || c.DefaultLimit != pcapinput.DefaultLimit {
				t.Fatal("view budget must agree with packet reader")
			}
			bus, reg := dnsAttachment395(t, hmc306PublicPCAP(t))
			for _, tc := range []struct {
				extra  string
				fields []string
			}{
				{`"limit":200`, []string{"limit"}},
				{`"limit":-1,"pid":7,"line_start":1`, []string{"limit", "line_start", "pid"}},
				{`"limit":0,"pid":7`, []string{"pid"}},
			} {
				target := ""
				if view == tracequery.ViewPacketFlows {
					target = `,"packet_target_ip":"192.0.2.253"`
				}
				raw := fmt.Sprintf(`{"view":%q,"source":"attached_trace",%s%s}`, view, tc.extra, target)
				r, err := reg.Execute(bus, "trace_query", json.RawMessage(raw))
				if err != nil || r.Success || r.Repair == nil || r.Repair.Code != "packet_inventory_selection_invalid" ||
					r.Repair.Metadata["stage"] != types.ToolRepairStageTraceSourceSelection || len(r.Observations) != 0 ||
					!slices.Equal(r.Repair.Fields, tc.fields) || r.Repair.Hint != r.Summary {
					t.Errorf("wrong correction targets for %s: %+v", tc.extra, r.Repair)
					continue
				}
				if strings.Contains(r.Summary, "[]") || strings.Contains(r.Summary, "192.0.2.253") ||
					strings.Contains(r.Summary, "Unsupported explicit fields") != slices.Contains(tc.fields, "pid") ||
					strings.Contains(r.Summary, fmt.Sprintf("1..%d", c.MaxLimit)) != slices.Contains(tc.fields, "limit") ||
					(target != "" && !strings.Contains(r.Summary, "keep packet_target_ip")) {
					t.Errorf("misleading retry: %s", r.Summary)
				}
			}
		})
	}
}
