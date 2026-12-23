package tool

import (
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A census comes from the pre-limit count on this query, never by counting
// selected summaries or concatenating their request witnesses. One source
// receipt cannot attest to multiple physical captures.
func traceQueryIOInFlightGroupRoster(stats *tracequery.IOInFlightStats, ref types.ObservationSourceRef, scope, at string, groupKeys []string) (types.ObservationRecord, bool) {
	if stats == nil || ref.Path == "" || scope == "" || len(groupKeys) == 0 ||
		len(groupKeys) != len(stats.Groups) || stats.OmittedGroups < 0 ||
		stats.GroupCount-len(stats.Groups) != stats.OmittedGroups {
		return types.ObservationRecord{}, false
	}
	seen := make(map[string]bool, len(groupKeys))
	rows := make([][]string, 0, len(groupKeys))
	allMatchedKnown := stats.OmittedGroups == 0
	for i, group := range stats.Groups {
		key := groupKeys[i]
		if group.SourcePath != ref.Path || key == "" || seen[key] {
			return types.ObservationRecord{}, false
		}
		seen[key] = true
		cells := append([]string{group.Layer, group.EndpointFamily, group.Dev, group.Operation}, ioInFlightSummaryCells(group)...)
		pairedStarts := "unavailable"
		n, valid := traceQueryIOInFlightPairedStarts(stats, group)
		if valid {
			pairedStarts = strconv.Itoa(n)
		}
		// Legacy marginals can be displayed but never grant column coverage.
		allMatchedKnown = allMatchedKnown && valid && group.EndpointWindowCounts != nil
		rows = append(rows, append(cells, pairedStarts))
	}
	const predicate = types.RuntimeIOInFlightGroupsPredicate
	r := types.ObservationRecord{
		ID: "trace_query:" + scope + "#" + predicate, Predicate: predicate, ClaimKey: predicate + ":" + scope,
		Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query", Role: types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: types.ClaimGroundingHard, ProvenanceLane: types.ObservationProvenanceArtifactSpan,
		SourceRef: ref, Subject: "IO request groups", Unit: "groups", Value: strconv.Itoa(stats.GroupCount),
		Summary:    fmt.Sprintf("IO 请求分组：共 %d 组，查询保留 %d 组（省略 %d 组）。", stats.GroupCount, len(rows), stats.OmittedGroups) + ioCoverageWitness(stats, ref.Path),
		ObservedAt: at, Confidence: 1,
	}
	columns := append([]string{"Layer", "Endpoint family", "Device", "Operation"}, ioInFlightSummaryColumns()...)
	table := types.RuntimeMeasurementTable{ObservationID: r.ID, View: types.RuntimeMeasurementMembers, Label: "IO requests by layer, device and operation",
		Columns: append(columns, "Starts inside query with complete pairs"), Rows: rows,
		MemberSet: &types.RuntimeMeasurementMemberSet{PopulationID: predicate, RowIDs: groupKeys, TotalRows: stats.GroupCount, Complete: stats.OmittedGroups == 0},
		Notes: []string{r.Summary, "Source: " + ref.Path,
			"All issuing threads. Concurrency, interval union and area use accepted complete pairs; starts inside the query can also include ambiguous or unpaired requests. " + types.IORequestStateBoundary + ioDepthBoundary + ioInFlightCoverageNote(stats, stats.Groups...)},
	}
	table.Grouping = ioInFlightGrouping(len(rows), 3, false)
	details, sharedBytes, _ := ioInFlightRowMeasures(stats, false)
	table.AppendRowDetails("", details)
	tables := []types.RuntimeMeasurementTable{table}
	if events, ok := ioInFlightEndpointDistribution(r, stats); ok {
		tables[0].SharedRowDetailBytes = sharedBytes
		tables = append(tables, events)
		for _, rollup := range stats.OperationRollups {
			r.Summary += " " + ioInFlightRollupSummary(stats, rollup)
		}
	}
	b, err := json.Marshal(types.RuntimeMeasurementPublication{Version: 1, ObservationID: r.ID, Source: ref, Tables: tables})
	if err != nil {
		return types.ObservationRecord{}, false
	}
	r.RichNotes = []string{types.TraceNoteKeyRuntimeMeasurement + "=" + string(b)}
	if ioInFlightHasEndpointWindow(stats) {
		r = types.PublishRuntimeMeasurementQueryWindow(r, stats.Window.StartTs, stats.Window.EndTs, false)
	}
	if allMatchedKnown {
		return types.PublishIOGroupCountColumns(r, len(columns)-1, len(columns)-2, len(columns)), true
	}
	return types.PublishIOGroupCountColumns(r, len(columns)-1, len(columns)-2), true
}
