package types

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

// MarkNativeWakeupDispatchMint is called by the native tool only after it
// verifies and publishes both physical endpoints. Serialized tool/model
// inputs cannot recreate this private right to rebind at the preflight edge.
func MarkNativeWakeupDispatchMint(r *ObservationRecord, note string) {
	if r != nil {
		r.traceWakeupDispatchMint = note
	}
}

// Keep the original producer receipt intact. On an exact same-source
// preflight enrichment only, first validate the unmodified receipt with
// its original owner and live mint, then change only its binding on a copy.
// A qualified publication is independently verifiable after serialization.
func rebindNativeWakeupDispatch(r *ObservationRecord, prior ObservationRecord, exact bool) {
	original := prior.SourceRef
	if (prior.ClaimAuthority.IsValid() || prior.ClaimAuthority == ObservationClaimAuthorityUnknown) &&
		original.Kind == r.SourceRef.Kind && prior.Origin == r.Origin && original.ArtifactKind == r.SourceRef.ArtifactKind &&
		original.ArtifactID == r.SourceRef.ArtifactID && RuntimeArtifactCaptureIdentityPath(original) == RuntimeArtifactCaptureIdentityPath(r.SourceRef) {
		return
	}
	const prefix = TraceNoteKeyWakeupMeasuredWait + "="
	for i, note := range r.RichNotes {
		raw, ok := strings.CutPrefix(note, prefix)
		if !ok {
			continue
		}
		// Only the exact typed note minted by this live native producer can
		// be rebound. No model or legacy/unknown JSON field gets reissued.
		issued := exact && original.ArtifactKind == "trace" && r.SourceRef.ArtifactKind == "trace" && note == r.traceWakeupDispatchMint
		// Preserve the base wait and extensions unknown to this version. An
		// unverified credential must be removed before downstream authority
		// inference, even when it is not (yet) valid under the new owner.
		var fields map[string]json.RawMessage
		if json.Unmarshal([]byte(raw), &fields) != nil {
			return
		}
		removed := false
		for key := range fields {
			if strings.EqualFold(key, "first_dispatch") {
				delete(fields, key)
				removed = true
			}
		}
		if !removed {
			continue
		}
		if issued {
			if d, e, valid := DecodeTraceWakeupFirstDispatch(prior); valid {
				var wait TraceWakeupMeasuredWait
				if json.Unmarshal(fields["wait"], &wait) == nil {
					d.Binding = d.Receipt(r.SourceRef, e, wait)
					if d.Binding != "" {
						b, err := json.Marshal(d)
						if err == nil {
							fields["first_dispatch"] = b
						}
					}
				}
			}
		}
		b, err := json.Marshal(fields)
		if err != nil {
			return
		}
		r.RichNotes = append([]string(nil), r.RichNotes...)
		r.RichNotes[i] = prefix + string(b)
		r.traceWakeupDispatchMint = "" // a consumed permission, not a second producer
	}
}

// TraceWakeupFirstDispatch is display-only. A wake target CPU is not a run
// CPU; only the native producer with the matching runnable and switch-in
// witnesses mints this extension. It is not part of edge/diagram identity.
type TraceWakeupFirstDispatch struct {
	Timestamp float64 `json:"ts"`
	Line      int     `json:"line"`
	CPU       int     `json:"cpu"`
	Binding   string  `json:"binding"`
}

// Bind to the physical wake, its measured pre-wake segment and the exact
// publication owner/clock. A later tool-call ID is bookkeeping, not a
// different observation. A replay under a different source must abstain.
func (d TraceWakeupFirstDispatch) Receipt(ref ObservationSourceRef, event RuntimeWakeupEvent, wait TraceWakeupMeasuredWait) string {
	start, end, ok := TraceObservationContinuousQueryWindow(ref)
	if !ok || !ref.QueryLineRangeKnown || ref.Path == "" || ref.QueryScopeID == "" || ref.PayloadRef == "" ||
		ref.QueryTargetScope != "thread" || ref.QueryTargetPID != event.Wakee.PID || event.Wakee.PID <= 0 ||
		ref.TimeDomain == "" || ref.TimeDomain != ref.CanonicalTimeDomain || ref.ClockAlignment != "identity" ||
		ref.ClockCalibrated || ref.ClockOffsetSec != nil || ref.ClockSlope != nil ||
		!wait.Valid() || wait.SegmentEndTs != event.Timestamp || wait.EndTs != event.Timestamp ||
		wait.StartTs < start || !(event.Timestamp < d.Timestamp && d.Timestamp < end) || d.Line <= event.Line || d.CPU < 0 {
		return ""
	}
	b, err := json.Marshal([]any{ref.Kind, ref.Path, ref.ArtifactID, ref.ArtifactKind, RuntimeArtifactCaptureIdentityPath(ref),
		ref.TraceExcerptScope, ref.RawRef, ref.PayloadRef, ref.QueryScopeID, ref.QueryTargetThread, start, end,
		ref.TimeDomain, ref.CanonicalTimeDomain, event, wait, d.Timestamp, d.Line, d.CPU})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

func DecodeTraceWakeupFirstDispatch(r ObservationRecord) (TraceWakeupFirstDispatch, RuntimeWakeupEvent, bool) {
	p, e, ok := decodeTraceWakeupWaitPublication(r)
	if !ok || p.FirstDispatch == nil || len(r.SupportRefs) != 1 || r.SupportRefs[0] != fmt.Sprintf("%s:%d", r.SourceRef.Path, e.Line) {
		return TraceWakeupFirstDispatch{}, e, false
	}
	// A wire omission/null is not CPU0. Check the required operands before
	// constructing the value type (also used by the producer for signing).
	var wire struct {
		Timestamp *float64 `json:"ts"`
		Line      *int     `json:"line"`
		CPU       *int     `json:"cpu"`
		Binding   string   `json:"binding"`
	}
	if json.Unmarshal(p.FirstDispatch, &wire) != nil || wire.Timestamp == nil || wire.Line == nil || wire.CPU == nil {
		return TraceWakeupFirstDispatch{}, e, false
	}
	d := TraceWakeupFirstDispatch{Timestamp: *wire.Timestamp, Line: *wire.Line, CPU: *wire.CPU, Binding: wire.Binding}
	return d, e, d.Binding != "" && d.Binding == d.Receipt(r.SourceRef, e, p.Wait)
}
