package types

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
)

const (
	WorkbenchIOWaitBreakdownFact = "io_wait_breakdown"
	WorkbenchIOIRQSleep          = "irq_woken_sleep"
	WorkbenchIOMarkedD           = "marked_d"
)

type WorkbenchIOInterval struct {
	WorkbenchFrameRange
	Kind              string `json:"kind"`
	StartLine         int    `json:"start_line"`
	EndLine           int    `json:"end_line"`
	EpisodeStartNS    int64  `json:"episode_start_ns,omitempty"` // Physical endpoints when the accounting interval was clipped.
	EpisodeEndNS      int64  `json:"episode_end_ns,omitempty"`
	WakerTID          int    `json:"waker_tid,omitempty"`
	Waker             string `json:"waker,omitempty"`
	BlockedReasonLine int    `json:"blocked_reason_line,omitempty"`
	Caller            string `json:"caller,omitempty"`
}

type WorkbenchIOWaitBreakdown struct {
	WorkbenchFrameRange
	Basis         string                `json:"basis,omitempty"`
	EvidenceRef   string                `json:"evidence_ref,omitempty"`
	SourceID      string                `json:"source_id"`
	SourceVersion string                `json:"source_version"`
	TID           int                   `json:"tid"`
	Coverage      string                `json:"coverage"`
	IRQSleepNS    int64                 `json:"irq_sleep_ns"`
	MarkedDNS     int64                 `json:"marked_d_ns"`
	TotalNS       int64                 `json:"total_ns"`
	Intervals     []WorkbenchIOInterval `json:"intervals,omitempty"`
}

type WorkbenchIOSourceSummary struct {
	Name    string
	Count   int
	TotalNS int64
}

type WorkbenchIOKindSummary struct {
	Count     int
	TotalNS   int64
	OverlapNS int64
	Longest   *WorkbenchIOInterval
	Sources   []WorkbenchIOSourceSummary
}

// SummarizeKind projects the already classified intervals into the facts used
// by the planner, the Finalizer, and the rendered frame measurement table.
func (d *WorkbenchIOWaitBreakdown) SummarizeKind(kind string, closedStartNS, closedEndNS int64) WorkbenchIOKindSummary {
	var summary WorkbenchIOKindSummary
	bySource := make(map[string]WorkbenchIOSourceSummary)
	for i := range d.Intervals {
		e := &d.Intervals[i]
		if e.Kind != kind {
			continue
		}
		ns := e.EndNS - e.StartNS
		summary.Count++
		summary.TotalNS += ns
		summary.OverlapNS += max(int64(0), min(e.EndNS, closedEndNS)-max(e.StartNS, closedStartNS))
		if longest := summary.Longest; longest == nil || ns > longest.EndNS-longest.StartNS {
			summary.Longest = e
		}
		name := e.Waker
		if kind == WorkbenchIOMarkedD {
			name = e.Caller
		}
		if name != "" {
			part := bySource[name]
			part.Name = name
			part.Count++
			part.TotalNS += ns
			bySource[name] = part
		}
	}
	ranked := slices.SortedFunc(maps.Values(bySource), func(a, b WorkbenchIOSourceSummary) int {
		return cmp.Or(cmp.Compare(b.TotalNS, a.TotalNS), strings.Compare(a.Name, b.Name))
	})
	summary.Sources = ranked[:min(3, len(ranked))]
	return summary
}

// A breakdown can be reused only for its own selected thread, interval and
// accounting rule. An incomplete roster describes observed intervals only.
func (s *WorkbenchFrameSide) IOIntervalBreakdown() *WorkbenchIOWaitBreakdown {
	if s == nil || s.Frame == nil || s.Window == nil || len(s.Facts[WorkbenchIOWaitBreakdownFact]) == 0 {
		return nil
	}
	if s.ioWaitBreakdown != nil {
		return s.ioWaitBreakdown
	}
	// Archived receipts do not carry the process-local typed projection.
	var d WorkbenchIOWaitBreakdown
	if err := json.Unmarshal(s.Facts[WorkbenchIOWaitBreakdownFact], &d); err != nil ||
		d.SourceID != s.SourceID || d.SourceVersion != s.SourceVersion ||
		d.TID != s.Frame.TID || d.WorkbenchFrameRange != s.Window.WorkbenchFrameRange {
		return nil
	}
	return &d
}

// BindIOIntervalBreakdown admits a submitted breakdown on the selected side
// once, after native frame and window selection. A rejected roster leaves its
// accepted main.io measurement intact for a targeted evidence acquisition.
func (s *WorkbenchFrameSide) BindIOIntervalBreakdown() {
	s.ioWaitBreakdown = nil
	d := s.IOIntervalBreakdown()
	if d == nil || !d.validIntervals() {
		delete(s.Facts, WorkbenchIOWaitBreakdownFact)
		return
	}
	s.ioWaitBreakdown = d
}

func (s *WorkbenchFrameSide) SetMeasuredIOIntervalBreakdown(d *WorkbenchIOWaitBreakdown) {
	d.SourceID, d.SourceVersion = s.SourceID, s.SourceVersion
	s.ioWaitBreakdown = d
	if s.Facts == nil {
		s.Facts = make(map[string]json.RawMessage)
	}
	s.Facts[WorkbenchIOWaitBreakdownFact], _ = json.Marshal(d)
}

func (d *WorkbenchIOWaitBreakdown) validIntervals() bool {
	if d.Coverage != "complete" && d.Coverage != "incomplete" {
		return false
	}
	var irq, marked, prevEnd int64
	for _, segment := range d.Intervals {
		if !d.Contains(segment.StartNS, segment.EndNS) || segment.StartNS < prevEnd || segment.StartLine <= 0 || segment.EndLine <= 0 {
			return false
		}
		switch segment.Kind {
		case WorkbenchIOIRQSleep:
			irq += segment.EndNS - segment.StartNS
		case WorkbenchIOMarkedD:
			if segment.BlockedReasonLine <= 0 {
				return false
			}
			marked += segment.EndNS - segment.StartNS
		default:
			return false
		}
		prevEnd = segment.EndNS
	}
	return irq == d.IRQSleepNS && marked == d.MarkedDNS && irq+marked == d.TotalNS
}
