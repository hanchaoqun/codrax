package types

import "fmt"

// TraceBusinessSpanDisplayFacts leaves the first publication, alias binding
// and selection order unchanged. Only the writing view may additionally cite
// a separate current measurement of that very same physical marker. Never
// graft its notes or source onto the selected relation receipt.
func TraceBusinessSpanDisplayFacts(ledger ObservationLedger, rm *RequestModel, m *MutableState) ([]ObservationRecord, map[string][]ObservationRecord) {
	aliases := map[string]string{}
	facts := traceBusinessSpanFacts(ledger, rm, aliases)
	if len(aliases) == 0 || m == nil || ledger.runtimeDisplayScopes == nil || ledger.runtimeDisplayScopes.input.runtimeMeasurementPairConsumer != m {
		return facts, nil
	}
	lookup := map[string]ObservationRecord{}
	for _, r := range facts[:min(len(facts), TraceBusinessSpanFactLimit)] {
		if businessSpanDisplayPair(r) && traceObservationRichNoteValue(r.RichNotes, TraceNoteKeyBusinessSpanSchedulerStates) == "" {
			lookup[r.ID] = r
		}
	}
	if len(lookup) == 0 {
		return facts, nil
	}
	wanted := map[string]ObservationRecord{}
	ids := map[string]int{}
	for _, r := range ledger.Records {
		ids[r.ID]++
		if lookup[r.ID].ID != "" || lookup[aliases[r.ID]].ID != "" {
			wanted[r.ID] = r
		}
	}
	witness := businessSpanDisplayWitnesses(m, wanted)
	out := map[string][]ObservationRecord{}
	for _, r := range ledger.Records {
		id := aliases[r.ID]
		first, ok := lookup[id]
		if !ok {
			continue
		}
		if ids[r.ID] != 1 || ids[id] != 1 || !businessSpanDisplayPair(r) ||
			first.SourceRef.QueryScopeID == r.SourceRef.QueryScopeID ||
			first.SourceRef.CaptureIdentityPath != r.SourceRef.CaptureIdentityPath ||
			first.SourceRef.ArtifactKind != r.SourceRef.ArtifactKind ||
			witness[id].TID <= 0 || witness[id] != witness[r.ID] {
			delete(lookup, id)
			delete(out, id)
			continue
		}
		if traceObservationRichNoteValue(r.RichNotes, TraceNoteKeyBusinessSpanSchedulerStates) != "" {
			out[id] = append(out[id], r)
		}
	}
	return facts, out
}

// The alias key already binds source, clocks, exact query and marker times,
// B/E lines, owner label, name and value. For this optional handoff require
// the full synchronous pair, not a clipped interval or a line selection.
func businessSpanDisplayPair(r ObservationRecord) bool {
	start, end, known := TraceObservationContinuousQueryWindow(r.SourceRef)
	return known && start == r.Span.StartTs && end == r.Span.EndTs &&
		!r.Negative && r.Role == AnswerAggregateRoleSupportingCoverage && r.ClaimKey == TraceBusinessSpanPredicate+":"+r.Object &&
		r.SourceRef.PayloadRef != "" && r.SourceRef.QueryScopeID != "" && r.Span.LineEnd > r.Span.LineStart &&
		len(r.SupportRefs) == 1 && r.SupportRefs[0] == fmt.Sprintf("%s:%d-%d", r.SourceRef.Path, r.Span.LineStart, r.Span.LineEnd) &&
		traceObservationRichNoteValue(r.RichNotes, TraceNoteKeySpanKind) == "sync" &&
		traceObservationRichNoteValue(r.RichNotes, TraceNoteKeyActualWindow) == "" &&
		traceObservationRichNoteValue(r.RichNotes, TraceNoteKeySpanName) == r.Object
}

// A span_window lookup or business_span_ref measurement intentionally does
// not allow window replay. Validate the individual producer row and its
// original registered B/E receipt instead. This grants no replay, population
// or causal authority. File identity checks never scan the capture.
func businessSpanDisplayWitnesses(m *MutableState, wanted map[string]ObservationRecord) map[string]TraceBusinessSpanCandidate {
	ta := m.TurnAArtifacts()
	if ta == nil {
		return nil
	}
	out := map[string]TraceBusinessSpanCandidate{}
	// Only the registered version of each path in this dispatch is usable.
	// Resolve it once, not once per query or marker.
	sources := map[string]TraceQuerySourceReadRef{}
	conflict := map[string]bool{}
	for _, results := range [][]ToolResult{ta.ToolResults, m.SystemTraceSupplementResults()} {
		for _, result := range results {
			checkedCore, validCore := false, false
			for _, raw := range result.Observations {
				r, ok := wanted[raw.ID]
				if !ok || conflict[r.ID] {
					continue
				}
				// Check the entire producer core once per relevant result, even
				// when only one marker's state note will ultimately be shown.
				if !checkedCore {
					seal := result.TraceQueryWindowReplay.currentRows
					digest, ok := nativeFactCoreDigest(result)
					checkedCore, validCore = true, ok && seal != nil && digest == seal.nativeCoreDigest
				}
				if !validCore {
					delete(out, r.ID)
					conflict[r.ID] = true
					continue
				}
				// Read only a producer-owned path, never one from a modified row.
				path := result.TraceQuerySourceRead.path
				source, checked := sources[path]
				if !checked {
					source, ok = m.ResolveTraceQuerySourceRead(path)
					if !ok {
						source = TraceQuerySourceReadRef{}
					}
					sources[path] = source
				}
				d := m.businessSpanDisplayWitness(result, source, raw, r)
				if d.TID == 0 || out[r.ID].TID != 0 && out[r.ID] != d {
					delete(out, r.ID)
					conflict[r.ID] = true
				} else {
					out[r.ID] = d
				}
			}
		}
	}
	return out
}

func (m *MutableState) businessSpanDisplayWitness(result ToolResult, source TraceQuerySourceReadRef, raw, r ObservationRecord) TraceBusinessSpanCandidate {
	seal := result.TraceQueryWindowReplay.currentRows
	var none TraceBusinessSpanCandidate
	if seal == nil || source.generation == nil || seal.generation != source.generation || seal.generation != result.TraceQuerySourceRead.generation ||
		source.path != r.SourceRef.Path || !source.identity.SameVersion(result.TraceQuerySourceRead.identity) ||
		!result.Success || result.ToolName != "trace_query" || result.ReusedFromRunMemo || result.TraceViewCancellation != nil {
		return none
	}
	digest, ok := runtimeCurrentQueryRowDigest(r)
	original, valid := runtimeCurrentQueryRowDigest(raw)
	if _, found := seal.populations[runtimeDisplayKey(r.SourceRef)].rows[TraceBusinessSpanPredicate][digest]; !ok || !valid || original != digest || !found {
		return none
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, ref := range result.TraceBusinessSpanRefs {
		d := ref.Data()
		if d.Kind == "sync" && d.Path == source.path && d.Name == r.Object && d.StartLine == r.Span.LineStart &&
			d.EndLine == r.Span.LineEnd && d.StartTs == r.Span.StartTs && d.EndTs == r.Span.EndTs &&
			RuntimeWakeupThreadLabel(RuntimeWakeupThread{PID: d.TID, Comm: d.Thread}) == r.Subject &&
			ref.source.generation == source.generation && source.generation == m.traceSourceReadGeneration && ref.source.identity.SameVersion(source.identity) &&
			sameTraceBusinessSpanRef(ref, m.traceBusinessSpanRefs[ref.token]) {
			return d
		}
	}
	return none
}
