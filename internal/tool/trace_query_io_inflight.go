package tool

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// These are projections of the engine's admitted-pair account. They neither
// pair endpoints nor create a root-cause fact or a target-thread wait measure.
func traceQueryIOInFlightGroup(group tracequery.IOInFlightGroup) string {
	return fmt.Sprintf("layer=%s endpoint_family=%s dev=%s op=%s all_issuers",
		sanitizeForBanner(group.Layer), sanitizeForBanner(group.EndpointFamily),
		sanitizeForBanner(group.Dev), sanitizeForBanner(group.Operation))
}

func traceQueryIOInFlightSummary(stats *tracequery.IOInFlightStats, group tracequery.IOInFlightGroup) string {
	counts := fmt.Sprintf("完整配对请求=%d 范围内发起=%d", group.AcceptedPairCount, group.IssueCount)
	if matched, ok := traceQueryIOInFlightPairedStarts(stats, group); ok {
		counts = fmt.Sprintf("范围内发起=%d，其中获配=%d；相交完整配对请求=%d", group.IssueCount, matched, group.AcceptedPairCount)
	}
	if v := group.Values; v != nil {
		return fmt.Sprintf("peak_requests=%d mean_requests=%.12g requests;并集 busy_ms=%.12g ms;面积 request_ms=%.12g request·ms;%s；非完成次数/覆盖率",
			v.PeakRequests, v.MeanRequests, v.BusyMs, v.RequestMs, counts)
	}
	return fmt.Sprintf("IO在途未测量 / unavailable (%s); %s; 非完成次数/覆盖率；not measured zero or causal proof", group.ValuesUnavailableReason, counts)
}

// All displays use the same explicit marginal. An older group without a
// partition may describe it, but a present partition must corroborate it.
// Neither retained witnesses nor count equality establish an intersection.
func traceQueryIOInFlightPairedStarts(stats *tracequery.IOInFlightStats, g tracequery.IOInFlightGroup) (int, bool) {
	if !ioInFlightHasEndpointWindow(stats) || g.PairedStartsInWindow == nil {
		return 0, false
	}
	if g.EndpointWindowCounts != nil {
		a, ok := ioInFlightGroupEndpoints(stats, g)
		return a.pairedStarts(), ok
	}
	if n := *g.PairedStartsInWindow; n >= 0 && n <= g.AcceptedPairCount && n <= g.IssueCount {
		return n, true
	}
	return 0, false
}

func traceQueryDisplaySeconds(value float64) string {
	// Preserve every observed fractional digit; six places is a minimum for
	// readability, not a rounding boundary that could collapse short spans.
	text := strconv.FormatFloat(value, 'f', -1, 64)
	whole, fraction, found := strings.Cut(text, ".")
	if !found {
		fraction = ""
	}
	if len(fraction) < 6 {
		fraction += strings.Repeat("0", 6-len(fraction))
	}
	return whole + "." + fraction
}

func traceQueryIOInFlightBasis(stats *tracequery.IOInFlightStats) string {
	window := "unknown"
	if w := stats.Window; ioInFlightHasEndpointWindow(stats) {
		window = traceQueryDisplaySeconds(w.StartTs) + ".." + traceQueryDisplaySeconds(w.EndTs) + " seconds"
	}
	lines := ""
	if stats.LineStart > 0 || stats.LineEnd > 0 {
		lines = fmt.Sprintf("; lines=%d..%d", stats.LineStart, stats.LineEnd)
	}
	return "selected_window=" + window + lines + "; accepted_complete_pairs; no causal proof"
}

func traceQueryIOInFlightCoverageSummary(stats *tracequery.IOInFlightStats, c tracequery.IOInFlightPairingCoverage) string {
	label, measured := ioPairingCoverageLabel(c.Status)
	if !measured {
		if c.Status != tracequery.IOInFlightCoverageUnavailable {
			return c.Family + " " + label
		}
		// Preserve diagnostics (including rejected endpoints), never
		// synthesize measurements or a window-start margin from them.
		return fmt.Sprintf("%s %s: %s；rejected=%d unresolved=%d; diagnostic_pairs=%d unpaired_start=%d unpaired_done=%d ambiguous_cohorts=%d pairing_suppressed=%d (starts, not cohorts); capture unknown",
			c.Family, c.Status, label, c.RejectedEndpointRows, c.UnresolvedSources, c.AcceptedPairCount,
			c.UnpairedStartCount, c.UnpairedDoneCount, c.AmbiguousCohortCount, c.PairingSuppressedCount)
	}
	if !ioInFlightHasEndpointWindow(stats) {
		c.WindowStarts = nil
	}
	// The reviewer sees a bounded prefix. Keep the cohort definition intact
	// and retain the same diagnostic keys on every observation surface.
	return fmt.Sprintf("%s %s: %spairs=%d unpaired_start=%d ambiguous_cohorts=%d pairing_suppressed=%d (starts, not cohorts) unpaired_done=%d rejected=%d unresolved=%d; capture unknown",
		c.Family, c.Status, ioFamilyWindowNote(c), c.AcceptedPairCount, c.UnpairedStartCount,
		c.AmbiguousCohortCount, c.PairingSuppressedCount, c.UnpairedDoneCount, c.RejectedEndpointRows, c.UnresolvedSources)
}

func ioLayerPairing(stats *tracequery.IOInFlightStats, layer string) (string, string) {
	family := "storage"
	if layer == "block" {
		family = "block"
	}
	status := "unknown"
	for _, c := range stats.Coverage {
		if c.Family == family {
			status = c.Status
		}
	}
	return family, status
}

// The requested PID is not an issuer filter. Keep the same population and
// endpoint convention on a standalone distribution and a clipped preview.
func ioInFlightQueryScope(stats *tracequery.IOInFlightStats) string {
	issuers := "发起范围未知"
	if stats.IssuerScope == tracequery.IOInFlightIssuerScopeAll {
		issuers = "全部发起线程"
	}
	return fmt.Sprintf("%s，查询窗 [%s, %s) 秒", issuers, traceQueryDisplaySeconds(stats.Window.StartTs), traceQueryDisplaySeconds(stats.Window.EndTs))
}

// The subtotal can precede the family diagnostics. Carry availability,
// never an allocation of family counts to a single device.
func ioSubtotalScope(stats *tracequery.IOInFlightStats, layer string) string {
	if !ioInFlightHasEndpointWindow(stats) {
		return ""
	}
	family, status := ioLayerPairing(stats, layer)
	label, measured := ioPairingCoverageLabel(status)
	name := "存储层"
	if family == "block" {
		name = "块层"
	}
	if !measured {
		if status == tracequery.IOInFlightCoverageUnavailable {
			label = "不可用，仅诊断"
		} else {
			label = "状态未知"
		}
	}
	return ioInFlightQueryScope(stats) + "；" + name + "配对" + label + "；不能推断设备忙闲。"
}

func traceQueryIOInFlightGroupCoverage(stats *tracequery.IOInFlightStats, group tracequery.IOInFlightGroup) string {
	family, status := ioLayerPairing(stats, group.Layer)
	coverage := fmt.Sprintf("%s pairing=%s; query_groups=%d query_omitted_groups=%d omitted_segments=%d; capture unknown",
		family, status, stats.GroupCount, stats.OmittedGroups, group.OmittedSegments)
	// Keep continuity with coverage, leaving the summary's peak and
	// denominator intact even in the compact six-note review.
	if note := ioConnectedSpans(group.Values, group.DepthDuration); note != "" {
		coverage += "; " + note
	}
	return coverage
}

func traceQueryIOInFlightTimeline(group tracequery.IOInFlightGroup) string {
	return traceQueryCompactTimeline(types.TraceNoteKeyIOInFlightTimeline, "requests", len(group.Segments), group.OmittedSegments, func(index int) (float64, float64, int) {
		s := group.Segments[index]
		return s.StartTs, s.EndTs, s.Requests
	})
}

func traceQueryIOInFlightNotes(stats *tracequery.IOInFlightStats, group tracequery.IOInFlightGroup) []string {
	basis := traceQueryIOInFlightBasis(stats)
	// The bounded summary already carries peak duration and its denominator.
	// Put the independent full measure beside the count margins, not after it.
	scope := ioResidenceNote(group.FullResidenceMs, group.AcceptedPairCount) +
		"values_unavailable=" + group.ValuesUnavailableReason + "; 在途按窗裁剪；行优先无时间分母；未完成不补窗尾；跨层不可加；非设备忙闲/排队或目标等待"
	if n, ok := traceQueryIOInFlightPairedStarts(stats, group); ok {
		basis += fmt.Sprintf("; paired_starts_in_window=%d", n)
	}
	if a, ok := ioInFlightGroupEndpoints(stats, group); ok {
		// This existing same-group note has room in the compact review.
		// Appending to the window/starts basis would truncate the count.
		scope = fmt.Sprintf("paired_completions_in_window=%d; paired_both_in_window=%d; ", a.pairedCompletions(), a.BothInside) + scope
	}
	notes := traceQueryTypedKVNotes([][2]string{
		{types.TraceNoteKeyIOInFlightGroup, traceQueryIOInFlightGroup(group)},
		{types.TraceNoteKeyIOInFlightBasis, basis},
		{types.TraceNoteKeyIOInFlightCoverage, traceQueryIOInFlightGroupCoverage(stats, group)},
		{"storage_source_path", group.SourcePath},
		{types.TraceNoteKeyIOInFlightTimeline, traceQueryIOInFlightTimeline(group)},
		{types.TraceNoteKeyIOInFlightScope, scope},
	})
	return append(notes, traceQueryIOInFlightWindowNotes(stats)...)
}

func traceQueryIOInFlightWindowNotes(stats *tracequery.IOInFlightStats) []string {
	if !ioInFlightHasEndpointWindow(stats) {
		return nil
	}
	// The existing finalizer scope projector consumes this precise producer
	// field, not the explanatory basis prose above. Preserve native precision.
	return []string{types.TraceNoteKeySelectedWindow + "=" + traceQueryDisplaySeconds(stats.Window.StartTs) + ".." + traceQueryDisplaySeconds(stats.Window.EndTs)}
}

// Unavailable families have no rows to carry their caveats. Put just those
// diagnostics ahead of potentially large resource lists, once per query.
func writeIOPairingDiagnostics(b *strings.Builder, stats *tracequery.IOInFlightStats, measured bool) {
	if stats == nil {
		return
	}
	for _, c := range stats.Coverage {
		if _, ok := ioPairingCoverageLabel(c.Status); ok == measured {
			fmt.Fprintf(b, "  - IO pairing coverage: %s; topology_complete=%t; reasons=%s\n",
				traceQueryIOInFlightCoverageSummary(stats, c), c.TopologyComplete, sanitizeForBanner(strings.Join(c.Reasons, ",")))
		}
	}
}

func writeTraceIOInFlight(b *strings.Builder, stats *tracequery.IOInFlightStats) {
	if stats == nil {
		return
	}
	fmt.Fprintf(b, "- io_inflight %s; all_issuers; groups=%d omitted_groups=%d; window_unavailable=%s\n",
		traceQueryIOInFlightBasis(stats), stats.GroupCount, stats.OmittedGroups, sanitizeForBanner(stats.WindowUnavailableReason))
	b.WriteString("  - Clip each pair to the window before union (busy_ms) or sum (request_ms). Count each pair once in the four cells. Keep operation groups separate from their subtotal. " + types.IORequestStateBoundary + " " + ioEndpointTimeBoundary + "\n")
	writeIOPairingDiagnostics(b, stats, true)
	for _, group := range stats.Groups {
		fmt.Fprintf(b, "  - %s source=%s — %s; omitted_segments=%d\n",
			traceQueryIOInFlightGroup(group), sanitizeForBanner(group.SourcePath), traceQueryIOInFlightSummary(stats, group), group.OmittedSegments)
		if note := ioConnectedSpans(group.Values, group.DepthDuration); note != "" {
			fmt.Fprintf(b, "    - %s\n", note)
		}
		if note := ioInFlightEndpointNote(stats, group); note != "" {
			fmt.Fprintf(b, "    - %s\n", note)
		}
		if note := ioResidenceNote(group.FullResidenceMs, group.AcceptedPairCount); note != "" {
			fmt.Fprintf(b, "    - %s\n", note)
		}
		for _, segment := range group.Segments {
			fmt.Fprintf(b, "    - [%s,%s) seconds: %d requests\n", traceQueryDisplaySeconds(segment.StartTs), traceQueryDisplaySeconds(segment.EndTs), segment.Requests)
		}
	}
}

func traceQueryTypedIOInFlightObservations(stats *tracequery.IOInFlightStats, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	if stats == nil {
		return nil
	}
	var out []types.ObservationRecord
	var groupKeys []string
	for i, group := range stats.Groups {
		// The physical source is part of the group identity, not a representative
		// path copied from an arbitrary request or the bundle wrapper.
		groupRef := ref
		groupRef.Path = group.SourcePath
		identity, _ := json.Marshal([]string{group.SourcePath, group.Layer, group.EndpointFamily, group.Dev, group.Operation})
		digest := sha256.Sum256(identity)
		value := ""
		if group.Values != nil {
			value = strconv.Itoa(group.Values.PeakRequests)
		}
		out = append(out, types.ObservationRecord{
			ID:     fmt.Sprintf("trace_query:%s#io_inflight:%d", scope, i+1),
			Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query",
			Role: types.AnswerAggregateRoleSupportingCoverage, GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane: types.ObservationProvenanceArtifactSpan, SourceRef: groupRef,
			ClaimKey: "io_inflight:" + hex.EncodeToString(digest[:]), Subject: group.Layer,
			Predicate: "io_inflight", Object: group.EndpointFamily, Value: value, Unit: "requests",
			Summary: appendTraceQueryIntervalDepthDuration(traceQueryIOInFlightSummary(stats, group), group.DepthDuration), RichNotes: traceQueryIOInFlightNotes(stats, group),
			ObservedAt: at, Confidence: .72,
		})
		if note := traceQueryIOInFlightReceipt(out[len(out)-1], stats, group); note != "" {
			groupKeys = append(groupKeys, out[len(out)-1].ClaimKey)
			out[len(out)-1].RichNotes = append(out[len(out)-1].RichNotes, note)
			if ioInFlightHasEndpointWindow(stats) {
				out[len(out)-1] = types.PublishRuntimeMeasurementQueryWindow(out[len(out)-1], stats.Window.StartTs, stats.Window.EndTs, false)
			}
		}
	}
	if roster, ok := traceQueryIOInFlightGroupRoster(stats, ref, scope, at, groupKeys); ok {
		out = append(out, roster)
	}
	for i, c := range stats.Coverage {
		out = append(out, types.ObservationRecord{
			ID:     fmt.Sprintf("trace_query:%s#io_inflight_coverage:%d", scope, i+1),
			Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query",
			Role: types.AnswerAggregateRoleSupportingCoverage, GroundingPolicy: types.ClaimGroundingHard,
			ProvenanceLane: types.ObservationProvenanceArtifactSpan, SourceRef: ref,
			ClaimKey: "io_inflight_coverage:" + c.Family, Subject: c.Family,
			Predicate: "io_inflight_coverage", Value: c.Status, Unit: "status",
			Summary: traceQueryIOInFlightCoverageSummary(stats, c),
			RichNotes: append(traceQueryTypedKVNotes([][2]string{
				{types.TraceNoteKeyIOInFlightBasis, traceQueryIOInFlightBasis(stats)},
				{types.TraceNoteKeyIOInFlightCoverage, fmt.Sprintf("topology_complete=%t; capture completeness unknown", c.TopologyComplete)},
				{types.TraceNoteKeyIOInFlightScope, "family-wide pairing diagnostics, not per-device exclusions or proof of target blocking"},
				{types.TraceNoteKeyIOInFlightReasons, strings.Join(c.Reasons, "; ")},
			}), traceQueryIOInFlightWindowNotes(stats)...), ObservedAt: at, Confidence: 1,
		})
	}
	return out
}
