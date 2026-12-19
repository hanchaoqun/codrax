package tool

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Extend only the existing soft note. The checksum catches a misplaced or
// changed display sample; it is not a new evidence identity or authorization.
type businessSpanSegmentNote struct {
	*tracequery.TraceSpanSchedulerStates
	Segments tracequery.TraceSpanSchedulerSegments `json:"segments"`
	Binding  string                                `json:"segment_binding"`
}

func traceBusinessSpanSegmentNote(span tracequery.TraceSpanSummary, ref types.ObservationSourceRef, sample tracequery.TraceSpanSchedulerSegments) string {
	start, end, known := types.TraceObservationContinuousQueryWindow(ref)
	if sample.Count <= 0 || ref.Path != span.SourcePath || ref.QueryScopeID == "" || ref.PayloadRef == "" ||
		!known || start > span.StartTs || end < span.EndTs {
		return ""
	}
	receipt, err := json.Marshal([]any{ref.QueryScopeID, ref.PayloadRef, start, end, ref.QueryTargetPID, ref.QueryTargetScope, ref.QueryTargetThread,
		span.Name, span.StartLine, span.EndLine, span.SchedulerStates, sample})
	if err != nil {
		return ""
	}
	data, err := json.Marshal(businessSpanSegmentNote{span.SchedulerStates, sample, fmt.Sprintf("%x", sha256.Sum256(receipt))})
	// Keep the original owner receipt readable by the business diagram lane.
	if err != nil || len(data) > 64<<10 {
		return ""
	}
	return string(data)
}

// TraceBusinessSpanSegmentPreview reads only a canonical live-producer note
// bound to this marker, source, query and original state account. Invalid or
// missing extensions leave legacy totals and their coverage caveats alone.
func TraceBusinessSpanSegmentPreview(r types.ObservationRecord, states *tracequery.TraceSpanSchedulerStates, raw string, limit int) string {
	if limit <= 0 || len(raw) > 64<<10 || r.Predicate != types.TraceBusinessSpanPredicate || r.Origin != types.AnswerEvidenceOriginRuntimeArtifact ||
		!types.RuntimeObservationProducerIsDeterministicQuery(r.Producer) || r.GroundingPolicy != types.ClaimGroundingHard ||
		r.SourceRef.Kind != types.ObservationSourceRuntimeArtifact || r.ProvenanceLane != types.ObservationProvenanceArtifactSpan ||
		r.ClaimKey != types.TraceBusinessSpanPredicate+":"+r.Object || !states.Matches(r.SourceRef.Path, r.Subject, r.Span.StartTs, r.Span.EndTs) {
		return ""
	}
	var stateNotes, syncNotes int
	for _, entry := range r.RichNotes {
		if strings.HasPrefix(entry, types.TraceNoteKeyBusinessSpanSchedulerStates+"=") {
			if entry != types.TraceNoteKeyBusinessSpanSchedulerStates+"="+raw {
				return ""
			}
			stateNotes++
		}
		if strings.HasPrefix(entry, types.TraceNoteKeySpanKind+"=") {
			if entry != types.TraceNoteKeySpanKind+"=sync" {
				return ""
			}
			syncNotes++
		}
	}
	if stateNotes != 1 || syncNotes != 1 {
		return ""
	}
	var note businessSpanSegmentNote
	if json.Unmarshal([]byte(raw), &note) != nil || note.Binding == "" {
		return ""
	}
	span := tracequery.TraceSpanSummary{Name: r.Object, SourcePath: states.SourcePath, StartLine: r.Span.LineStart, EndLine: r.Span.LineEnd,
		StartTs: r.Span.StartTs, EndTs: r.Span.EndTs, SchedulerStates: states}
	if traceBusinessSpanSegmentNote(span, r.SourceRef, note.Segments) != raw {
		return ""
	}
	return formatBusinessSpanSegments(states, note.Segments, limit)
}

func formatBusinessSpanSegments(s *tracequery.TraceSpanSchedulerStates, sample tracequery.TraceSpanSchedulerSegments, limit int) string {
	if sample.Count <= 0 || limit <= 0 || s.Coverage == "unavailable" || s.MeasurementDomain == nil {
		return ""
	}
	n := min(sample.Count, len(sample.Rows))
	var parts []string
	// A compact transition sequence is equivalent only for a complete,
	// touching set of cuts. Never bridge an omitted or unknown interval.
	contiguous := sample.Count == n
	var sequence strings.Builder
	last := s.Window.StartTs
	for i, row := range sample.Rows[:n] {
		if row.Start < last || row.End <= row.Start || row.End > s.Window.EndTs || row.StartLine <= 0 || row.EndLine < 0 || row.EndLine == 0 && i != n-1 {
			return ""
		}
		contiguous = contiguous && (i == 0 || row.Start == last)
		last = row.End
		label := map[tracequery.ThreadState]string{tracequery.StateRunning: "run", tracequery.StateRunnable: "ready", tracequery.StateSSleep: "S", tracequery.StateDSleep: "D", tracequery.StateIOWait: "marked_io"}[row.State]
		if label == "" {
			return ""
		}
		start, end := strconv.FormatFloat(row.Start, 'f', -1, 64), strconv.FormatFloat(row.End, 'f', -1, 64)
		if i == 0 {
			sequence.WriteString(start)
		}
		sequence.WriteString(" " + label + " " + end)
		cut := label + "[" + start + "," + end + ")"
		if row.EndLine == 0 {
			cut += " open"
			sequence.WriteString(" open")
		}
		parts = append(parts, cut)
	}
	// Drop complete cuts from the middle, never truncate a numeric endpoint.
	for len(parts) > 0 {
		text := strings.Join(parts, " ")
		if len(parts) < sample.Count {
			text = fmt.Sprintf("%d/%d %s", len(parts), sample.Count, text)
		}
		if len(text) <= limit {
			return text
		}
		if contiguous && sequence.Len() <= limit {
			return sequence.String()
		}
		idx := len(parts) / 2
		parts = append(parts[:idx], parts[idx+1:]...)
	}
	return ""
}
