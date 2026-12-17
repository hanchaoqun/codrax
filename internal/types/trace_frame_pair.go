package types

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// TraceFrameAnchor identifies one frame on its own capture clock. Coordinates
// are optional for a target ID awaiting native enumeration.
type TraceFrameAnchor struct {
	ID      uint64 `json:"frame_id"`
	Marker  string `json:"marker,omitempty"`
	TID     int    `json:"tid,omitempty"`
	StartNS int64  `json:"start_ns,omitempty"`
	EndNS   int64  `json:"end_ns,omitempty"`
}

type TraceFramePair struct {
	Baseline                 TraceFrameAnchor `json:"baseline"`
	Current                  TraceFrameAnchor `json:"current"`
	BaselineSpecified        bool             `json:"-"`
	NativeSelectionRequested bool             `json:"-"`
	SourceQuote              string           `json:"-"`
	SelectionStatus          string           `json:"-"`
}

// NativeFrameSelection is the typed output of the pre-analysis selector.
// Its anchors guide planning, while measurement authority is minted separately.
type NativeFrameSelection struct {
	Workbench      *WorkbenchFrameResult
	Scope          *RuntimeArtifactScopeProfile
	Pair           *TraceFramePair
	Status         string
	AnalysisWindow TraceFrameAnchor
}

func (m *MutableState) PreparedNativeFrameSelection() *NativeFrameSelection {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.preparedNativeFrameSelection
}

func (m *MutableState) SetPreparedNativeFrameSelection(selection *NativeFrameSelection) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.preparedNativeFrameSelection = selection
}

var traceFrameAnchorLine = regexp.MustCompile(`(?mi)^(目标帧|基线帧|target frame|baseline frame) ((?:[^\r\n:：]+? )?([0-9]+))(?:[：:] ?(?:线程号|tid) ([0-9]+)[，,] ?(?:时间范围|window) \[([0-9]+), ?([0-9]+)\) ns[。.]?)?\r?$`)

var traceFrameSelectorLine = regexp.MustCompile(`(?mi)^(?:目标帧|target frame) (?:[^\r\n:：]+? )?([0-9]+)[：:][ \t]*comparison\.target_frame_vsync=([0-9]+)(?:[，,].*|[ \t]*)\r?$`)

// RequestedTraceFramePair binds the Workbench frame declarations to the
// independently admitted comparison paths. Preanalysis prose is advisory.
func (rm RequestModel) RequestedTraceFramePair() (pair TraceFramePair, ok bool) {
	if rm.RuntimeArtifactScopeProfile == nil || !rm.RuntimeArtifactScopeProfile.Comparison.Valid() {
		return pair, false
	}
	if rm.NativeFrameSelection != nil {
		if rm.NativeFrameSelection.Workbench != nil {
			return pair, false
		}
		if rm.NativeFrameSelection.Pair == nil {
			return pair, false
		}
		return *rm.NativeFrameSelection.Pair, true
	}
	return ParseTraceFramePair(rm.RawRequest)
}

// ParseTraceFramePair reads only literal frame declarations, before paths are
// bound by the request entry point. It grants no capture authority by itself.
func ParseTraceFramePair(raw string) (pair TraceFramePair, ok bool) {
	selectors := traceFrameSelectorLine.FindAllStringSubmatch(raw, 2)
	var selectorID uint64
	if len(selectors) > 0 {
		if len(selectors) != 1 || selectors[0][1] != selectors[0][2] {
			return TraceFramePair{}, false
		}
		var err error
		selectorID, err = strconv.ParseUint(selectors[0][1], 10, 64)
		if err != nil {
			return TraceFramePair{}, false
		}
		pair.NativeSelectionRequested = true
	}
	var current, baseline bool
	var quoteStart, quoteEnd int
	for i, match := range traceFrameAnchorLine.FindAllStringSubmatchIndex(raw, -1) {
		if i == 0 {
			quoteStart = match[0]
		}
		quoteEnd = match[1]
		group := func(n int) string { return raw[match[2*n]:match[2*n+1]] }
		anchor := &pair.Current
		seen := &current
		if group(1) == "基线帧" || strings.EqualFold(group(1), "baseline frame") {
			// The Workbench may include a preanalysis baseline alongside its
			// selector. The selector, when present, decides which frame to use.
			if pair.NativeSelectionRequested {
				continue
			}
			anchor, seen = &pair.Baseline, &baseline
		}
		if *seen {
			return TraceFramePair{}, false
		}
		*seen = true
		var err error
		anchor.Marker = group(2)
		anchor.ID, err = strconv.ParseUint(group(3), 10, 64)
		if err != nil {
			return TraceFramePair{}, false
		}
		if match[8] >= 0 {
			tid, tidErr := strconv.Atoi(group(4))
			start, startErr := strconv.ParseInt(group(5), 10, 64)
			end, endErr := strconv.ParseInt(group(6), 10, 64)
			anchor.TID, anchor.StartNS, anchor.EndNS = tid, start, end
			if tidErr != nil || startErr != nil || endErr != nil || !anchor.HasWindow() {
				return TraceFramePair{}, false
			}
		}
	}
	if pair.NativeSelectionRequested && (!current || pair.Current.ID != selectorID) {
		return TraceFramePair{}, false
	}
	pair.BaselineSpecified = baseline
	if current && baseline {
		pair.SourceQuote = strings.TrimSpace(raw[quoteStart:quoteEnd])
	}
	return pair, current
}

func (f TraceFrameAnchor) HasWindow() bool { return f.TID > 0 && f.EndNS > f.StartNS }

func (f TraceFrameAnchor) Seconds() (float64, float64) {
	return float64(f.StartNS) / 1e9, float64(f.EndNS) / 1e9
}

func (f TraceFrameAnchor) MatchesWindow(tid int, start, end int64) bool {
	return f.HasWindow() && f.TID == tid && f.StartNS == start && f.EndNS == end
}

func (f TraceFrameAnchor) String() string {
	if !f.HasWindow() {
		return fmt.Sprintf("frame %d", f.ID)
	}
	return fmt.Sprintf("frame %d, tid=%d, [%d.%09d, %d.%09d) seconds", f.ID, f.TID, f.StartNS/1e9, f.StartNS%1e9, f.EndNS/1e9, f.EndNS%1e9)
}

// FramePairState exposes request coordinates or the current native selector's
// retained pair receipt, along with each side's verified unavailable state.
func (c *RuntimeComparisonCatalog) FramePairState() (TraceFramePair, [2]bool, bool) {
	if c == nil || c.framePair == nil {
		return TraceFramePair{}, [2]bool{}, false
	}
	return *c.framePair, c.framePairUnavailable, true
}

func resolveTraceFramePair(request *RequestModel, results []ToolResult, mutable *MutableState, repoRoot string) (TraceFramePair, [2]bool, bool) {
	pair, ok := request.RequestedTraceFramePair()
	if !ok {
		return pair, [2]bool{}, false
	}
	var unavailable [2]bool
	if !pair.BaselineSpecified && pair.SelectionStatus == "" {
		for i := len(results) - 1; i >= 0; i-- {
			ref := results[i].RuntimeMeasurementPair
			if ref.selectedFrames != nil && mutable != nil && ref.generation != nil && ref.generation == mutable.currentTraceFramePairGeneration() {
				pair = *ref.selectedFrames
				break
			}
		}
	}
	for _, result := range results {
		ref := result.RuntimeMeasurementPair
		report, valid := ref.reportFor(mutable)
		if !valid {
			continue
		}
		anchors := [2]TraceFrameAnchor{pair.Baseline, pair.Current}
		for j, side := range report.Sides {
			var query struct {
				View      string      `json:"view"`
				Path      string      `json:"path"`
				PID       int         `json:"pid"`
				LineStart int         `json:"line_start"`
				LineEnd   int         `json:"line_end"`
				Start     json.Number `json:"time_start"`
				End       json.Number `json:"time_end"`
			}
			if json.Unmarshal(side.Request, &query) != nil {
				continue
			}
			lo, loErr := query.Start.Float64()
			hi, hiErr := query.End.Float64()
			start, loOK := TraceComparisonTimeNS(lo)
			end, hiOK := TraceComparisonTimeNS(hi)
			if loErr != nil || hiErr != nil || !loOK || !hiOK || !anchors[j].MatchesWindow(query.PID, start, end) {
				continue
			}
			if side.Status == "unavailable" && len(side.ProducerStates) > 0 {
				unavailable[j] = true
			}
			// An exact window_stats may publish events or business spans but
			// leave the full state account incomplete. Keep that verified gap
			// separate from marker coverage and from successful state operands.
			if query.View == "window_stats" && query.LineStart == 0 && query.LineEnd == 0 && ref.comparisonResults[j] != nil &&
				RuntimeArtifactComparisonPathEqual(query.Path, request.RuntimeArtifactScopeProfile.Comparison.Sides()[j].Path, repoRoot) {
				result := *ref.comparisonResults[j]
				if _, current := nativeFactCurrentPublication(mutable, result); current {
					complete := false
					for _, row := range result.Observations {
						for _, measured := range row.TraceComparisonMeasurements {
							complete = complete || measured.Metric == "frame.window_duration" && matchesFrameStateAccount(anchors[j], measured)
						}
					}
					unavailable[j] = unavailable[j] || !complete
				}
			}
		}
	}
	return pair, unavailable, true
}

func (c *RuntimeComparisonCatalog) HasFramePairObservation(id string) bool {
	return c != nil && c.framePairObservations[id]
}

func (c *RuntimeComparisonCatalog) IsOutsideFramePair(id string) bool {
	if c == nil {
		return false
	}
	inFrame, known := c.framePairObservations[id]
	return known && !inFrame
}

func (m *MutableState) currentTraceFramePairGeneration() *traceSourceReadGeneration {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.traceSourceReadGeneration
}

// FrameWindowOperands finds exact independently measured frame windows. A
// short diagnostic query or a measurement of a peer does not cover a side.
func (c *RuntimeComparisonCatalog) FrameWindowOperands(pair TraceFramePair) (operands [2]string) {
	return c.frameStateOperands(pair, "frame.window_duration")
}

func (c *RuntimeComparisonCatalog) FrameWindowObservationIDs() [2]string {
	pair, _, active := c.FramePairState()
	if !active {
		return [2]string{}
	}
	ids := c.FrameWindowOperands(pair)
	return [2]string{c.measurementObservations[ids[0]], c.measurementObservations[ids[1]]}
}

func (c *RuntimeComparisonCatalog) SameFrameObservationQuery(a, b string) bool {
	query := c.frameObservationQueries[a]
	return query != "" && query == c.frameObservationQueries[b]
}

func (c *RuntimeComparisonCatalog) frameStateOperands(pair TraceFramePair, metric string) (operands [2]string) {
	if c == nil {
		return operands
	}
	for i, side := range [2]map[string]TraceComparisonMeasurement{c.Baseline, c.Current} {
		anchor := [2]TraceFrameAnchor{pair.Baseline, pair.Current}[i]
		for id, m := range side {
			if m.Metric == metric && matchesFrameStateAccount(anchor, m) &&
				(operands[i] == "" || id < operands[i]) {
				operands[i] = id
			}
		}
	}
	return operands
}

func matchesFrameStateAccount(anchor TraceFrameAnchor, m TraceComparisonMeasurement) bool {
	return m.Caliber == "target_thread_state_partition" && m.Coverage == "complete" &&
		m.StartLine > 0 && m.EndLine >= m.StartLine && m.Value != nil && anchor.MatchesWindow(m.ThreadID, m.StartNS, m.EndNS) &&
		m.QueryStartNS != nil && m.QueryEndNS != nil && *m.QueryStartNS == anchor.StartNS && *m.QueryEndNS == anchor.EndNS
}

// If one operand is the locked main-thread state account, its counterpart
// must use the other locked main thread and full frame window.
func (c *RuntimeComparisonCatalog) alignFrameStateOperands(b, t *TraceComparisonMeasurement) (*TraceComparisonMeasurement, *TraceComparisonMeasurement) {
	pair, _, paired := c.FramePairState()
	if !paired || !pair.Baseline.HasWindow() || !pair.Current.HasWindow() || b == nil || t == nil || b.Metric != t.Metric ||
		b.Caliber != "target_thread_state_partition" || t.Caliber != b.Caliber {
		return b, t
	}
	baseExact := matchesFrameStateAccount(pair.Baseline, *b)
	targetExact := matchesFrameStateAccount(pair.Current, *t)
	// Coordinates alone are insufficient: a clipped result can look like an
	// exact frame while having been acquired in another query window.
	frameMetric := b.Metric == "frame.window_duration" ||
		pair.Baseline.MatchesWindow(b.ThreadID, b.StartNS, b.EndNS) ||
		pair.Current.MatchesWindow(t.ThreadID, t.StartNS, t.EndNS)
	if !frameMetric || baseExact && targetExact {
		return b, t
	}
	ids := c.frameStateOperands(pair, b.Metric)
	if !baseExact {
		value, ok := c.Baseline[ids[0]]
		b = nil
		if ok {
			b = &value
		}
	}
	if !targetExact {
		value, ok := c.Current[ids[1]]
		t = nil
		if ok {
			t = &value
		}
	}
	return b, t
}
