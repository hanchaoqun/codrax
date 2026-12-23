package tool

import (
	"fmt"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

// Coverage describes the pairing engine, not the number of groups in
// the query. An unavailable family may have diagnostics but no table in
// which to explain them. Qualify the counters before any preview cutoff.
func ioPairingCoverageLabel(status string) (string, bool) {
	switch status {
	case tracequery.IOInFlightCoverageAvailable:
		return "可用", true
	case tracequery.IOInFlightCoveragePartial:
		return "部分可用", true
	case tracequery.IOInFlightCoverageUnavailable:
		return "仅诊断，非实测", false
	default:
		return "配对可用性未知，不能确定排除数量", false
	}
}

// Starts count events, while intersecting pairs count requests. Neither
// margin is recoverable from displayed groups or diagnostic exclusions.
func ioFamilyWindowNote(c tracequery.IOInFlightPairingCoverage) string {
	s := c.WindowStarts
	if s == nil || s.PairedStartsInWindow < 0 || s.PairedStartsInWindow > s.IssueCount ||
		s.PairedStartsInWindow > c.AcceptedPairCount ||
		(c.Status != tracequery.IOInFlightCoverageAvailable && c.Status != tracequery.IOInFlightCoveragePartial) {
		return ""
	}
	return fmt.Sprintf("全族窗内发起事件 %d，其中获配 %d；相交配对 %d（含窗外发起 %d）。发起按事件计，相交按配对请求计；仅触边或零时长不贡献在途时间。", s.IssueCount, s.PairedStartsInWindow, c.AcceptedPairCount, c.AcceptedPairCount-s.PairedStartsInWindow)
}

// Groups select which query-wide diagnostics to disclose, never how to
// allocate them. In particular block RQ and BIO share a pairing family;
// neither displayed rows nor the intersection of starts and pairs can
// recover its exclusions. Keep these notes outside row annotations.
func ioInFlightCoverageNote(stats *tracequery.IOInFlightStats, groups ...tracequery.IOInFlightGroup) string {
	return strings.Join(ioInFlightCoverageNotes(stats, groups, nil), "")
}

// Keep the complete diagnostic as a standalone note for child tables.
// Roster and distribution tables join these notes in their scope footer.
// A subtotal may be the only surviving row of its layer after truncation.
func ioInFlightCoverageNotes(stats *tracequery.IOInFlightStats, groups []tracequery.IOInFlightGroup, rollups []tracequery.IOInFlightOperationRollup) []string {
	notes, _ := ioInFlightCoverageNotesAndFamily(stats, groups, rollups)
	return notes
}

// Only a single diagnostic with both endpoint and pairing counts can
// supply a family for display reuse. Unknown or mixed coverage stays local.
func ioInFlightCoverageNotesAndFamily(stats *tracequery.IOInFlightStats, groups []tracequery.IOInFlightGroup, rollups []tracequery.IOInFlightOperationRollup) ([]string, string) {
	var block, storage bool
	include := func(layer string) {
		switch layer {
		case "block":
			block = true
		case "":
			return
		default:
			storage = true
		}
	}
	for _, g := range groups {
		include(g.Layer)
	}
	for _, g := range rollups {
		include(g.Layer)
	}
	var notes []string
	var shared string
	for _, c := range stats.Coverage {
		var family string
		switch {
		case c.Family == "block" && block:
			family = "块层"
		case c.Family == "storage" && storage:
			family = "存储层（非块层）"
		default:
			continue
		}
		status, measured := ioPairingCoverageLabel(c.Status)
		if c.Status == tracequery.IOInFlightCoverageUnavailable {
			status = "不可用，" + status
		} else if !measured {
			// An absent status cannot distinguish missing counters from
			// a real zero. Preserve the unknown, not default Go values.
			notes = append(notes, family+"全族"+status+"。")
			continue
		}
		if ioInFlightHasEndpointWindow(stats) {
			if note := ioFamilyWindowNote(c); note != "" {
				notes = append(notes, family+note)
				shared = c.Family
			}
		}
		notes = append(notes, fmt.Sprintf("%s全族配对（%s，不限于单设备或窗内发起）：已配对 %d，未配对发起 %d、完成 %d，配对歧义 %d 组，抑制配对 %d 次，拒收 %d 行，来源未明 %d。采集完整性未知。",
			family, status, c.AcceptedPairCount, c.UnpairedStartCount, c.UnpairedDoneCount,
			c.AmbiguousCohortCount, c.PairingSuppressedCount, c.RejectedEndpointRows, c.UnresolvedSources))
	}
	if len(notes) != 2 {
		shared = ""
	}
	return notes, shared
}
