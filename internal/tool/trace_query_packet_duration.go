package tool

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Display only. The sealed raw capture, time base, and query population
// always retain their original units and precision.
type packetDurationUnit string

const packetMillis packetDurationUnit = "ms"

func traceQueryPacketDurationUnit(p traceQueryParams) (packetDurationUnit, *types.ToolResult) {
	if p.PacketDurationUnit == nil {
		return packetMillis, nil
	}
	var unit packetDurationUnit
	switch tracequery.CanonicalViewName(p.View) {
	case tracequery.ViewPacketDNS, tracequery.ViewPacketTCPHandshakes, tracequery.ViewPacketTCPOverlaps, tracequery.ViewPacketTCPFirstByte, tracequery.ViewPacketTCPThroughput:
		if p.Comparison == nil && json.Unmarshal(p.PacketDurationUnit, &unit) == nil && (unit == packetMillis || unit == "us" || unit == "ns") {
			return unit, nil
		}
	}
	r := traceQueryPacketSelectionRepair("packet_duration_unit must be ms, us or ns on a single packet_dns or packet_tcp_* timing query. Omit on other views.")
	r.Repair.Fields = []string{"view", "packet_duration_unit"}
	return "", &r
}

func (u packetDurationUnit) label() string {
	if u == "us" {
		return "µs"
	}
	return string(u)
}

// Format directly from original ticks without float rounding or integer
// overflow, including microsecond captures displayed in nanoseconds.
func (u packetDurationUnit) elapsed(ticks uint64, nanos bool) string {
	switch {
	case u == packetMillis && nanos:
		return fmt.Sprintf("%d.%06d", ticks/1000000, ticks%1000000)
	case u == packetMillis || u == "us" && nanos:
		return fmt.Sprintf("%d.%03d", ticks/1000, ticks%1000)
	case u == "ns" && !nanos && ticks != 0:
		return strconv.FormatUint(ticks, 10) + "000"
	default:
		return strconv.FormatUint(ticks, 10)
	}
}
