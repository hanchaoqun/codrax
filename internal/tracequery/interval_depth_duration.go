package tracequery

// IntervalDepthDuration accounts for time at the maximum simultaneous count
// of an admitted interval population over its full half-open query window.
// Zero contribution is not a measurement of system or device idle. A nil
// account means there was no usable measurement; peak zero can be measured.
type IntervalDepthDuration struct {
	WindowMs           float64 `json:"window_ms"`
	ZeroContributionMs float64 `json:"zero_contribution_ms"`
	PeakDepth          int     `json:"peak_depth"`
	PeakDurationMs     float64 `json:"peak_duration_ms"`
	// Maximal connected spans at peak depth. Zero means the producer
	// did not count spans; duration alone cannot establish continuity.
	PeakSpans int `json:"peak_spans,omitempty"`
	// Only published for repeated peaks. Range of whole connected runs,
	// never an individual member's residence or an average per run.
	PeakSpanMs *PeakSpanRange `json:"peak_span_ms,omitempty"`
	// Optional full-sweep coverage. A depth change while still positive
	// is not a break in coverage. No run count is inferred from duration.
	PositiveSpans     int     `json:"positive_spans,omitempty"`
	ZeroSpans         int     `json:"zero_spans,omitempty"`
	LongestPositiveMs float64 `json:"longest_positive_ms,omitempty"`
}

type PeakSpanRange struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// Track a single open peak run independently of the timeline display cap.
// Exchange of requests or threads at unchanged depth does not split a run.
type intervalPeakRuns struct {
	open   float64
	bounds PeakSpanRange
	count  int
}

func (p *intervalPeakRuns) close() {
	if p.open == 0 {
		return
	}
	if p.count == 0 || p.open < p.bounds.Min {
		p.bounds.Min = p.open
	}
	p.bounds.Max = max(p.bounds.Max, p.open)
	p.count++
	p.open = 0
}

func (p *intervalPeakRuns) publish(d *IntervalDepthDuration, includeSingle bool) {
	p.close()
	if p.count > 1 {
		bounds := p.bounds
		d.PeakSpanMs = &bounds
	}
	if p.count > 1 || includeSingle {
		d.PeakSpans = p.count
	}
}

// Called only on the native sweep's positive-width spans, after grouping,
// clipping and simultaneous endpoint handling. No displayed bucket,
// retained timeline prefix or member witness participates in this count.
func (d *IntervalDepthDuration) add(depth int, ms float64, runs *intervalPeakRuns) {
	if depth == 0 {
		d.ZeroContributionMs += ms
	}
	if depth > d.PeakDepth {
		d.PeakDepth, d.PeakDurationMs = depth, ms
		*runs = intervalPeakRuns{open: ms}
	} else if depth == d.PeakDepth {
		d.PeakDurationMs += ms
		runs.open += ms
	} else {
		runs.close()
	}
}
