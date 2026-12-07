package tracequery

// launch_ledger_window.go — HMC-04.3 slice 4: projection of the
// whole-artifact launch ledger onto one user window (design §5.6).
//
// Identity never depends on the window: the window only selects what is
// listed and computes in-window quantities beside the full ones. Every
// instance, record and endpoint carries a typed window relation; zero,
// unknown and begin-only durations are encoded distinctly, never as 0.

const (
	launchWindowInside       = "inside"
	launchWindowBeginsBefore = "begins_before"
	launchWindowEndsAfter    = "ends_after"
	launchWindowSpans        = "spans"
	launchWindowEndOnly      = "end_only"
	launchWindowOutside      = "outside"
	// A record whose only witnessed side lies before (begin) or after (end)
	// the window and whose other side is unknown may reach into or across
	// the window: its relation is unknown, never "outside".
	launchWindowBeginsBeforeEndUnknown = "begins_before_end_unknown"
	launchWindowEndsAfterBeginUnknown  = "ends_after_begin_unknown"
)

type launchWindow struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

type launchProjectedRecord struct {
	Token      launchTokenID  `json:"token"`
	Relation   string         `json:"window_relation"`
	Completion string         `json:"completion"`
	Full       launchDuration `json:"full_duration"`
	InWindow   launchDuration `json:"in_window_duration"`
}

type launchProjectedEndpoint struct {
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Relation string `json:"window_relation,omitempty"`
}

type launchProjectedInstance struct {
	ID        string                    `json:"id"`
	Relation  string                    `json:"window_relation"`
	Anchor    launchProjectedRecord     `json:"anchor"`
	Phases    []launchProjectedRecord   `json:"phases,omitempty"`
	Endpoints []launchProjectedEndpoint `json:"endpoints"`
}

type launchWindowProjection struct {
	Window    launchWindow              `json:"window"`
	Instances []launchProjectedInstance `json:"instances"`
	// Omitted counts the ledger instances outside the window (identity is
	// unchanged; they are simply not listed).
	Omitted int `json:"omitted_outside_window"`
}

// launchRecordWindowRelation classifies one record against [ws, we]. A
// record open at capture end runs at least to the capture's last row; a
// begin-before-capture record began before the capture's first row.
func launchRecordWindowRelation(r launchRecord, w launchWindow, ledger *launchLedger) (string, launchDuration) {
	var begin, end *float64
	if r.Begin != nil {
		x := r.Begin.Ts
		begin = &x
	}
	if r.End != nil {
		x := r.End.Ts
		end = &x
	}
	switch r.Completion {
	case launchCompletionOpenAtCaptureEnd:
		if begin == nil {
			return launchWindowOutside, launchDuration{}
		}
		switch {
		case *begin > w.End:
			return launchWindowOutside, launchDuration{}
		case *begin >= w.Start:
			return launchWindowEndsAfter, launchWindowClip(*begin, ledger.CaptureLast.Ts, w, ledger.CaptureLast.Ts >= w.End)
		default:
			return launchWindowSpans, launchWindowClip(w.Start, ledger.CaptureLast.Ts, w, ledger.CaptureLast.Ts >= w.End)
		}
	case launchCompletionBeginBeforeCapture:
		if end == nil {
			return launchWindowOutside, launchDuration{}
		}
		provable := ledger.CaptureFirst.Ts <= w.Start
		switch {
		case *end < w.Start:
			return launchWindowOutside, launchDuration{}
		case *end <= w.End:
			if provable {
				return launchWindowBeginsBefore, launchWindowClip(w.Start, *end, w, true)
			}
			return launchWindowEndOnly, launchDuration{}
		default:
			if provable {
				return launchWindowSpans, launchWindowClip(w.Start, w.End, w, true)
			}
			return launchWindowEndOnly, launchDuration{}
		}
	}
	if begin == nil && end == nil {
		return launchWindowOutside, launchDuration{}
	}
	if begin == nil || end == nil {
		// Only one side is witnessed and its other side is unknown.
		x := begin
		if x == nil {
			x = end
		}
		switch {
		case begin != nil && *x > w.End, end != nil && *x < w.Start:
			// Began after the window, or ended before it.
			return launchWindowOutside, launchDuration{}
		case begin != nil && *x < w.Start:
			return launchWindowBeginsBeforeEndUnknown, launchDuration{}
		case end != nil && *x > w.End:
			return launchWindowEndsAfterBeginUnknown, launchDuration{}
		case begin == nil:
			return launchWindowEndOnly, launchDuration{}
		}
		return launchWindowEndsAfter, launchDuration{}
	}
	b, e := *begin, *end
	switch {
	case e < w.Start || b > w.End:
		return launchWindowOutside, launchDuration{}
	case b >= w.Start && e <= w.End:
		return launchWindowInside, launchWindowClip(b, e, w, true)
	case b < w.Start && e > w.End:
		return launchWindowSpans, launchWindowClip(b, e, w, true)
	case b < w.Start:
		return launchWindowBeginsBefore, launchWindowClip(b, e, w, true)
	default:
		return launchWindowEndsAfter, launchWindowClip(b, e, w, true)
	}
}

// launchWindowClip is the in-window length of [b, e]; known only when both
// clipped bounds are proven. Callers pass only intervals that meet the
// window, so the clipped interval is never reversed.
func launchWindowClip(b, e float64, w launchWindow, proven bool) launchDuration {
	if !proven {
		return launchDuration{}
	}
	if b < w.Start {
		b = w.Start
	}
	if e > w.End {
		e = w.End
	}
	return launchDuration{Known: true, Ms: (e - b) * 1000}
}

func launchPointWindowRelation(p *launchPoint, w launchWindow) string {
	if p == nil {
		return ""
	}
	if p.Ts < w.Start || p.Ts > w.End {
		return launchWindowOutside
	}
	return launchWindowInside
}

// project lists the instances whose anchor record or any own record or
// witnessed endpoint touches the window.
func (l *launchLedger) project(w launchWindow) launchWindowProjection {
	out := launchWindowProjection{Window: w, Instances: []launchProjectedInstance{}}
	for _, inst := range l.Instances {
		rel, in := launchRecordWindowRelation(inst.Anchor, w, l)
		p := launchProjectedInstance{
			ID:        inst.ID,
			Anchor:    launchProjectedRecord{Token: inst.Anchor.Token, Relation: rel, Completion: inst.Anchor.Completion, Full: inst.Anchor.Duration, InWindow: in},
			Endpoints: []launchProjectedEndpoint{},
		}
		touches := rel != launchWindowOutside
		for _, ph := range inst.Phases {
			r, d := launchRecordWindowRelation(ph, w, l)
			if r != launchWindowOutside {
				touches = true
				p.Phases = append(p.Phases, launchProjectedRecord{Token: ph.Token, Relation: r, Completion: ph.Completion, Full: ph.Duration, InWindow: d})
			}
		}
		for _, ep := range inst.Endpoints {
			pe := launchProjectedEndpoint{Kind: ep.Kind, Status: ep.Status, Relation: launchPointWindowRelation(ep.At, w)}
			if pe.Relation == launchWindowInside {
				touches = true
			}
			p.Endpoints = append(p.Endpoints, pe)
		}
		if !touches {
			out.Omitted++
			continue
		}
		p.Relation = rel
		if rel == launchWindowOutside {
			// The anchor closed before the window while the instance's own
			// later records or endpoints reach into it (every own record
			// follows its anchor in the leader sequence).
			p.Relation = launchWindowBeginsBefore
		}
		out.Instances = append(out.Instances, p)
	}
	return out
}
