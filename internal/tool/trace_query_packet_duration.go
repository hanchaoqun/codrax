package tool

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/pcapinput"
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
	if tracequery.IsPacketTimingView(p.View) {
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

type packetIntervalColumn struct {
	name string
	span pcapinput.IntervalRange
}

// Bind the ranges to summary[0]. Each witness has a physical packet number,
// but only the retained prefix has addressable member rows.
func (u packetDurationUnit) addRanges(p types.RuntimeMeasurementPublication, sourceUnit, record string, cols ...packetIntervalColumn) {
	retained := len(p.Tables[1].Rows)
	witness := func(w pcapinput.IntervalWitness) string {
		row := "未保留明细"
		if w.Index >= 0 && w.Index < retained {
			row = fmt.Sprintf("明细行 %d", w.Index)
		}
		return fmt.Sprintf("%s %s（%s %d，%s）", u.elapsed(w.Ticks, sourceUnit == "nanoseconds"), u.label(), record, w.Record, row)
	}
	var ranges, withSpread []string
	for _, c := range cols {
		if c.span.Count == 0 {
			continue
		}
		line := fmt.Sprintf("%s（%d 组）：最小 %s，最大 %s", c.name, c.span.Count, witness(c.span.Min), witness(c.span.Max))
		ranges = append(ranges, line)
		// A repeated or rounded value is not a constant latency. Difference
		// the full-scan witnesses before unit conversion, never preview rows.
		if c.span.Count > 1 && c.span.Max.Ticks >= c.span.Min.Ticks {
			line += fmt.Sprintf("，极差 %s %s", u.elapsed(c.span.Max.Ticks-c.span.Min.Ticks, sourceUnit == "nanoseconds"), u.label())
		}
		withSpread = append(withSpread, line)
	}
	// Never lose a native min/max witness just to explain its spread.
	bind := func(lines []string) bool {
		return addPacketGroupNotes(p, 0, 1, []string{"全件各列按有值组独立统计，并列取首条，明细行号从 0 开始。" + strings.Join(lines, "；") + "。"})
	}
	if len(ranges) != 0 && !bind(withSpread) {
		bind(ranges)
	}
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
