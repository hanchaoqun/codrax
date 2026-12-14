package tool

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Both the individual summary and the group census render the same native
// quantities, with the same unavailable values and precision.
func ioInFlightSummaryColumns() []string {
	return []string{"Peak concurrent requests", "Mean concurrent requests", "In-flight interval union (ms)", "Summed request time (request·ms)", "Accepted complete pairs", "Starts inside query"}
}

func ioInFlightSummaryCells(group tracequery.IOInFlightGroup) []string {
	return append(ioInFlightValueCells(group.Values), strconv.Itoa(group.AcceptedPairCount), strconv.Itoa(group.IssueCount))
}

func ioInFlightValueCells(v *tracequery.IOInFlightValues) []string {
	f := func(v float64) string { return strconv.FormatFloat(v, 'g', 12, 64) }
	if v == nil {
		return []string{"unavailable", "unavailable", "unavailable", "unavailable"}
	}
	return []string{strconv.Itoa(v.PeakRequests), f(v.MeanRequests), f(v.BusyMs), f(v.RequestMs)}
}

// Accepted pairs supply concurrency, member witnesses and the depth series;
// observed in-range issues have a separate count. Presentation limits never
// become an arithmetic population.
func traceQueryIOInFlightReceipt(r types.ObservationRecord, stats *tracequery.IOInFlightStats, group tracequery.IOInFlightGroup) string {
	if group.AcceptedPairCount != len(group.Members)+group.OmittedMembers+group.MemberWitnessUnavailableCount {
		return "" // Do not publish contradictory member accounting.
	}
	// Twelve significant digits suppress binary subtraction noise while
	// preserving small non-zero quantities. Native JSON keeps full precision.
	f := func(v float64) string { return strconv.FormatFloat(v, 'g', 12, 64) }
	label := fmt.Sprintf("IO requests — %s / %s / %s / %s", group.Layer, group.EndpointFamily, group.Dev, group.Operation)
	window := "Continuous time window unavailable (not a measured zero)"
	if stats.Window != nil {
		window = fmt.Sprintf("Window [%s, %s) seconds", traceQueryDisplaySeconds(stats.Window.StartTs), traceQueryDisplaySeconds(stats.Window.EndTs))
	}
	notes := []string{window, "Source: " + group.SourcePath,
		"All issuing threads. Request residence is not thread waiting or response delay. Independent dependency evidence is required for causal attribution.",
		"Request layers may describe the same IO operation: do not add them. Capture completeness is unknown.",
		fmt.Sprintf("Query groups: %d; groups not displayed: %d. Query target PID (%d) does not filter this all-thread account.", stats.GroupCount, stats.OmittedGroups, stats.QueryPID)}
	if stats.LineStart > 0 || stats.LineEnd > 0 {
		notes = append(notes, fmt.Sprintf("Query line range: %d–%d; line selection takes precedence over time parameters.", stats.LineStart, stats.LineEnd))
	}
	for _, coverage := range stats.Coverage {
		if (group.Layer == "block" && coverage.Family == "block") || (group.Layer != "block" && coverage.Family == "storage") {
			notes = append(notes, fmt.Sprintf("Whole pairing family %s (not this device alone): accepted pairs %d; unpaired starts %d; unpaired completions %d; ambiguous cohorts %d; pairing-suppressed rows %d; rejected rows %d; unresolved sources %d.",
				coverage.Family, coverage.AcceptedPairCount, coverage.UnpairedStartCount, coverage.UnpairedDoneCount,
				coverage.AmbiguousCohortCount, coverage.PairingSuppressedCount, coverage.RejectedEndpointRows, coverage.UnresolvedSources))
		}
	}
	table := func(view types.RuntimeMeasurementView, columns []string, rows [][]string, extra ...string) types.RuntimeMeasurementTable {
		return types.RuntimeMeasurementTable{ObservationID: r.ID, View: view, Label: label,
			Columns: columns, Rows: rows, Notes: append(append([]string(nil), notes...), extra...)}
	}
	summary := table(types.RuntimeMeasurementSummary, ioInFlightSummaryColumns(), [][]string{ioInFlightSummaryCells(group)},
		"Concurrent-request peak and mean, busy time, request-time area and accepted complete-pair count use successfully paired requests. Starts inside query is a separate count of in-range issue events retained by source and identity checks: it can include unpaired or ambiguous issues, and excludes start endpoints outside the selected range.",
		"Mean includes time with zero contribution from these accepted pairs, not proof of device idle. Busy time is a union, not duration at peak depth; it measures window time covered by at least one accepted request, not device activity or hardware queue depth. Request-time area is not wall-clock delay. "+types.IORequestStateBoundary)
	if note := ioResidenceNote(group.FullResidenceMs, group.AcceptedPairCount); note != "" {
		summary.Notes = append(summary.Notes, note)
	}
	if n, ok := traceQueryIOInFlightPairedStarts(group); ok {
		summary.Notes = append(summary.Notes, fmt.Sprintf("Started inside the window AND accepted as complete pairs: %d (intersection of Accepted complete pairs and Starts inside query, not a count of completions inside the window).", n))
	}
	// The accepted-pair partition can be known even without an occupancy
	// measurement. Keep it in the group's note, not in an unavailable series.
	if group.Values != nil && ioInFlightSingleGroup(stats) && ioInFlightHasEndpointWindow(stats) && group.SourcePath != "" && group.SourcePath == r.SourceRef.Path {
		if cells := ioInFlightEndpointCells(group.EndpointWindowCounts, group.AcceptedPairCount, group.IssueCount, group.PairedStartsInWindow); cells != nil {
			summary.Columns = append(summary.Columns, ioInFlightEndpointColumns()...)
			summary.Rows[0] = append(summary.Rows[0], cells...)
		}
	}
	if note := ioInFlightEndpointNote(stats, group); note != "" {
		summary.Notes = append(summary.Notes, note)
	}
	if peak := traceQueryIntervalDepthDuration(group.DepthDuration); peak != "" {
		summary.Notes = append(summary.Notes, peak)
	}
	if group.Values == nil {
		if stats.Window == nil {
			summary.Notes = append(summary.Notes, "No continuous time denominator is established; concurrency and time measures are unavailable.")
		} else {
			summary.Notes = append(summary.Notes, "The time window is known, but no usable complete-pair measurements were established for this group; unavailable is not measured zero.")
		}
	}
	var memberRows [][]string
	var memberIDs []string
	memberColumns := []string{"Issuing thread", "Completing thread", "Issue source line", "Completion source line", "Actual start (s)", "Actual end (s)", "Window intersection (s)", "In-window residence (ms)"}
	// Older members and empty populations need not have the independent
	// full measure. Never derive it from displayed (possibly absent) clocks.
	showFull := false
	for _, m := range group.Members {
		if m.FullResidenceMs != nil {
			showFull = true
			memberColumns = append(memberColumns, "Full request residence (ms)")
			break
		}
	}
	for _, m := range group.Members {
		if m.SourcePath != group.SourcePath || m.IssueLocalLine <= 0 || m.CompleteLocalLine <= 0 || m.ID == "" {
			return ""
		}
		contribution := "unavailable"
		intersection := "unavailable"
		if m.WindowContributionMs != nil {
			contribution = f(*m.WindowContributionMs)
			intersection = "no overlap"
		}
		if w := m.WindowContribution; w != nil {
			intersection = "[" + traceQueryDisplaySeconds(w.StartTs) + ", " + traceQueryDisplaySeconds(w.EndTs) + ")"
		}
		row := []string{traceThreadLabel(m.IssueThread), traceThreadLabel(m.CompleteThread),
			strconv.Itoa(m.IssueLocalLine), strconv.Itoa(m.CompleteLocalLine),
			traceQueryDisplaySeconds(m.ActualStartTs), traceQueryDisplaySeconds(m.ActualEndTs), intersection, contribution}
		if showFull {
			full := "unavailable"
			if m.FullResidenceMs != nil {
				full = f(*m.FullResidenceMs)
			}
			row = append(row, full)
		}
		memberRows = append(memberRows, row)
		memberIDs = append(memberIDs, m.ID)
	}
	members := table(types.RuntimeMeasurementMembers,
		memberColumns, memberRows,
		fmt.Sprintf("Accepted complete pairs: %d = displayed witnesses %d + display-limit omissions %d + unavailable endpoint witnesses %d. Concurrency and residence statistics use all accepted pairs, not just these rows; these members do not enumerate the separate issue-event count.", group.AcceptedPairCount, len(group.Members), group.OmittedMembers, group.MemberWitnessUnavailableCount),
		"Actual endpoints are not clipped; only in-window residence is clipped. A completing thread is not automatically the thread that woke the issuer.")
	members.MemberSet = &types.RuntimeMeasurementMemberSet{PopulationID: "accepted_io_pairs", RowIDs: memberIDs, TotalRows: group.AcceptedPairCount,
		ParentGroup: map[string]string{"layer": group.Layer, "endpoint_family": group.EndpointFamily, "device": group.Dev, "operation": group.Operation},
		Complete:    stats.OmittedGroups == 0 && group.OmittedMembers == 0 && group.MemberWitnessUnavailableCount == 0}
	var timelineRows [][]string
	for _, s := range group.Segments {
		timelineRows = append(timelineRows, []string{traceQueryDisplaySeconds(s.StartTs), traceQueryDisplaySeconds(s.EndTs), strconv.Itoa(s.Requests)})
	}
	timeline := table(types.RuntimeMeasurementTimeline, []string{"Start inclusive (s)", "End exclusive (s)", "Concurrent requests"}, timelineRows,
		fmt.Sprintf("Displayed segments: %d; omitted segments: %d. This series uses successfully paired requests; summary concurrency and time measures use the full series. Equal-depth segments may merge across a change of members; do not infer segment membership or issue-event counts from depth alone.", len(group.Segments), group.OmittedSegments))
	publication := types.RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: r.SourceRef,
		Tables: []types.RuntimeMeasurementTable{summary, members, timeline}}
	data, err := json.Marshal(publication)
	if err != nil {
		return ""
	}
	return types.TraceNoteKeyRuntimeMeasurement + "=" + string(data)
}

// Finalize only receipts minted by this query after physical clock/source
// provenance and capture-read stamps have completed. This is not a consumer
// repair of mismatched evidence; downstream decoding remains exact.
func traceQueryFinalizeMeasurementSources(result *types.ToolResult) {
	if result == nil || !result.Success {
		return
	}
	for i := range result.Observations {
		r := &result.Observations[i]
		if !types.RuntimeObservationProducerIsDeterministicQuery(r.Producer) || !types.RuntimeMeasurementPredicateIsRegistered(r.Predicate) {
			continue
		}
		for j, note := range r.RichNotes {
			raw, ok := strings.CutPrefix(note, types.TraceNoteKeyRuntimeMeasurement+"=")
			if !ok {
				continue
			}
			var p types.RuntimeMeasurementPublication
			if json.Unmarshal([]byte(raw), &p) != nil || p.ObservationID != r.ID ||
				p.Source.Path != r.SourceRef.Path || p.Source.PayloadRef != r.SourceRef.PayloadRef || p.Source.QueryScopeID != r.SourceRef.QueryScopeID {
				continue
			}
			p.Source = r.SourceRef
			if encoded, err := json.Marshal(p); err == nil {
				r.RichNotes[j] = types.TraceNoteKeyRuntimeMeasurement + "=" + string(encoded)
			}
		}
		*r = types.FinalizeRuntimeRawMeasurement(*r)
		*r = types.FinalizeRuntimeMeasurementFactIdentity(*r)
	}
}
