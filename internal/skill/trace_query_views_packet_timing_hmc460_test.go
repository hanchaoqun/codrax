package skill

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func TestHMC460PacketTimingGuideSharedByRowsAndExplorer(t *testing.T) {
	var shared string
	var count int
	for _, row := range TraceQueryViewTeachings() {
		switch row.View {
		case tracequery.ViewPacketDNS, tracequery.ViewPacketTCPHandshakes, tracequery.ViewPacketTCPOverlaps, tracequery.ViewPacketTCPFirstByte, tracequery.ViewPacketTCPThroughput:
			count++
			for _, part := range []string{"source", "path", "limit", "1..64", "default 32", "no target or Trace filters", "packet_duration_unit", "default ms", "us", "微秒", "ns", "time_unit", "DNS", "unit"} {
				if !strings.Contains(row.Params, part) {
					t.Errorf("%s missing %q in timing params: %s", row.View, part, row.Params)
				}
			}
			if count == 1 {
				shared = row.Params
			} else if row.Params != shared {
				t.Errorf("%s diverged from timing guide: %s", row.View, row.Params)
			}
		default:
			if strings.Contains(row.Params+row.When, "packet_duration_unit") {
				t.Errorf("%s does not support packet timing units", row.View)
			}
		}
	}
	matrix := RenderTraceQueryViewMatrix()
	if count != 5 || shared == "" || strings.Count(matrix, shared) != 1 || strings.Count(matrix, "packet_duration_unit") != 1 {
		t.Errorf("timing rows=%d; expected one shared guide in the live explorer matrix", count)
	}
}
