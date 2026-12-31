package tracequery

import (
	"fmt"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
)

// IsPacketTimingView identifies views with selectable table duration units.
// Inventory timestamps and flow bounds retain their own clock representation.
func IsPacketTimingView(view string) bool {
	switch CanonicalViewName(view) {
	case ViewPacketDNS, ViewPacketTCPHandshakes, ViewPacketTCPOverlaps, ViewPacketTCPFirstByte, ViewPacketTCPThroughput:
		return true
	}
	return false
}

// PacketTimingQueryParams is guidance for the interactive table, not a
// selector on the raw capture or a tracediag script field.
func PacketTimingQueryParams() string {
	return fmt.Sprintf("source/path, optional preview limit 1..%d (default %d); no target or Trace filters. For packet_tcp_* and packet_dns, select packet_duration_unit on the first query (default ms; us for microseconds/微秒; ns for nanoseconds). Use table units directly; raw time_unit (DNS: unit) is unchanged.", pcapinput.MaxLimit, pcapinput.DefaultLimit)
}
