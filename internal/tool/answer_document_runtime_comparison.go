package tool

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

func repairRuntimeComparisonSummaries(doc *types.AnswerDocumentV2, view *types.AnswerSemanticView, ctx *types.BusContext) int {
	singleSummary := false
	for _, req := range view.RequiredBlocks {
		if req.Required && req.Kind == types.BlockSummary && req.MaxCount == 1 && len(req.AlternativeKinds) == 0 && len(req.FacetIDs) == 0 {
			singleSummary = true
			break
		}
	}
	if !singleSummary {
		return 0
	}
	lead, additional := -1, false
	for i, b := range doc.Blocks {
		if b.Kind == types.BlockSummary {
			if lead < 0 {
				lead = i
			} else {
				additional = true
			}
		}
	}
	if !additional {
		return 0
	}
	catalog := types.BuildRuntimeComparisonCatalog(ctx)
	moved := moveComparisonSummariesToSections(doc, lead, catalog)
	if moved > 0 {
		markMissingFrameSubmissionComparison(doc, catalog, ctx.Language)
	}
	return moved
}

func moveComparisonSummariesToSections(doc *types.AnswerDocumentV2, lead int, catalog *types.RuntimeComparisonCatalog) int {
	if catalog == nil {
		return 0
	}
	moved := 0
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		if i <= lead || b.Kind != types.BlockSummary || b.RuntimeComparison == nil {
			continue
		}
		selector := b.RuntimeComparison.Clone()
		mixed := false
		for _, op := range []*types.RuntimeComparisonOperand{selector.Baseline, selector.Current} {
			if op != nil && op.MeasurementID != "" && op.StartID != "" && op.EndID != "" {
				op.StartID, op.EndID = "", ""
				mixed = true
			}
		}
		explanation := b.Text
		if mixed {
			// The conflicting endpoint selection gives no authority to
			// attach prose about that interval to the scalar measurements.
			explanation = ""
		}
		fact, err := catalog.Bind(b.ID, explanation, selector)
		if err != nil || (mixed && fact.Status != "available") {
			continue
		}
		b.Kind, b.Text, b.RuntimeComparison = types.BlockSection, explanation, selector
		b.TraceCausalClaimCaliber = ""
		moved++
	}
	return moved
}

func markMissingFrameSubmissionComparison(doc *types.AnswerDocumentV2, catalog *types.RuntimeComparisonCatalog, language string) {
	hasMetric := func(side map[string]types.TraceComparisonMeasurement, metric string) bool {
		for _, m := range side {
			if m.Metric == metric {
				return true
			}
		}
		return false
	}
	if !hasMetric(catalog.Baseline, "Choreographer#doFrame") || !hasMetric(catalog.Current, "Choreographer#doFrame") ||
		(hasMetric(catalog.Baseline, "queueBuffer") && hasMetric(catalog.Current, "queueBuffer")) {
		return
	}
	const metric = "doFrame → queueBuffer"
	id := "frame-submission-evidence"
	for {
		collision := false
		for _, b := range doc.Blocks {
			if b.RuntimeComparison != nil && strings.Contains(b.RuntimeComparison.MissingMetric, "queueBuffer") {
				return
			}
			collision = collision || b.ID == id
		}
		if !collision {
			break
		}
		id += "-status"
	}
	explanation := "Insufficient evidence for the submission interval: the retained measurements do not contain a queueBuffer endpoint on both sides."
	if strings.HasPrefix(strings.ToLower(language), "zh") {
		explanation = "提交链证据不足：保留的测量未覆盖两侧的 queueBuffer 端点。"
	}
	doc.Blocks = append(doc.Blocks, types.AnswerBlock{
		ID: id, Kind: types.BlockSection, Text: explanation,
		SystemGeneratedKind: types.AnswerSystemGeneratedEvidenceSupplement,
		RuntimeComparison:   &types.AnswerRuntimeComparisonReceipt{MissingMetric: metric},
	})
}

type frameSummaryMetricError struct{ error }

func frameSummaryRepair(err error, e *types.TraceFrameComparisonEvidence) *types.ToolRepair {
	return &types.ToolRepair{Code: "paired_frame_evidence", Hint: err.Error(), Fields: []string{"summary.text"}, Metadata: render.FrameMetricReferences(e)}
}

func bindAnswerRuntimeComparisons(doc *types.AnswerDocumentV2, ctx *types.BusContext) (error, *types.ToolRepair) {
	var catalog *types.RuntimeComparisonCatalog
	var verified *types.TraceFrameComparisonEvidence
	if ctx != nil && ctx.AnalysisIR != nil {
		if sel := ctx.AnalysisIR.RequestModel.NativeFrameSelection; sel != nil && sel.Workbench != nil && sel.Workbench.Selection.Target.Verified {
			retainPairedFrameLead(doc, sel.Workbench, answerDocumentRequiresChinese(requestedAnswerDocumentLanguage(ctx)))
			if err := checkWorkbenchFrameAnswer(doc, sel.Workbench, ctx); err != nil {
				rememberRejectedAnswerDocumentDraft(ctx, doc)
				code := "selected_frame_evidence"
				if _, paired := frameCallbackComparison(sel.Workbench); paired {
					code = "paired_frame_evidence"
				}
				return err, &types.ToolRepair{Code: code, Hint: "Use emit_answer_document_patch on the retained draft. Edit only the sentences named in the diagnostics; keep measured causes, phase operands, limits of evidence and other blocks intact. " + err.Error()}
			}
		}
		if _, paired := ctx.AnalysisIR.RequestModel.RequestedTraceFramePair(); paired {
			catalog = types.BuildRuntimeComparisonCatalog(ctx)
			verified = catalog.VerifiedFrameComparison()
		}
	}
	loaded := catalog != nil
	if verified != nil {
		for _, block := range doc.Blocks {
			if block.Kind != types.BlockSummary || block.SystemGeneratedKind != "" {
				continue
			}
			if err := validateFrameTotalClaim(block.Text, verified); err != nil {
				rememberRejectedAnswerDocumentDraft(ctx, doc)
				return err, frameSummaryRepair(err, verified)
			}
		}
		if err := bindFramePeerReferences(doc, verified); err != nil {
			rememberRejectedAnswerDocumentDraft(ctx, doc)
			if _, ok := err.(*frameSummaryMetricError); ok {
				return err, frameSummaryRepair(err, verified)
			}
			return err, &types.ToolRepair{Code: "paired_frame_evidence", Hint: err.Error()}
		}
	}
	if err := validatePairedLockWaitClaims(doc, verified); err != nil {
		return err, nil
	}
	for i := range doc.Blocks {
		block := &doc.Blocks[i]
		receipt := block.RuntimeComparison
		if receipt == nil {
			continue
		}
		if block.Kind != types.BlockSummary && block.Kind != types.BlockSection {
			return fmt.Errorf("block %q: runtime_comparison requires a summary or section", block.ID), nil
		}
		if !loaded {
			catalog = types.BuildRuntimeComparisonCatalog(ctx)
			loaded = true
		}
		previous := receipt.Bound
		fact, err := catalog.Bind(block.ID, block.Text, receipt)
		if err != nil && previous != nil {
			// A surviving accepted block can lose an operand when its capture
			// changes before a later patch. An explicitly submitted new selector
			// has no previous binding and must still fail on unknown references.
			fact, err = catalog.Revalidate(block.ID, block.Text, receipt)
		}
		if err != nil {
			var repair *types.ToolRepair
			if operandErr, ok := err.(*types.TraceComparisonOperandError); ok {
				repair = runtimeComparisonOperandRepair(block.ID, catalog, receipt, operandErr.Side)
			}
			return fmt.Errorf("block %q runtime_comparison: %w", block.ID, err), repair
		}
		receipt.Bound = fact
	}
	return nil, nil
}

func runtimeComparisonOperandRepair(id string, catalog *types.RuntimeComparisonCatalog, receipt *types.AnswerRuntimeComparisonReceipt, side string) *types.ToolRepair {
	choices, other := catalog.Baseline, catalog.Current
	operand, counterpart := receipt.Baseline, receipt.Current
	if side == "current" {
		choices, other = catalog.Current, catalog.Baseline
		operand, counterpart = receipt.Current, receipt.Baseline
	}
	markers := operand.StartID != "" || operand.EndID != ""
	var metric types.TraceComparisonMeasurement
	if counterpart != nil && !markers {
		metric = other[counterpart.MeasurementID]
	}
	var candidates []string
	for _, choice := range runtimeComparisonChoices(choices, markers) {
		if metric.ID == "" || choice.Metric == metric.Metric && choice.Caliber == metric.Caliber {
			candidates = append(candidates, describeRuntimeComparisonChoice(choice))
		}
		if len(candidates) == 4 {
			break
		}
	}
	hint := fmt.Sprintf("Repair block %q on the %s side only. Preserve any valid operand and unrelated blocks. Choose a current same-caliber operand or omit the unavailable side.", id, side)
	if len(candidates) > 0 {
		hint += " Current candidates: " + strings.Join(candidates, " | ")
	}
	return &types.ToolRepair{Code: "answer_runtime_comparison_operand", Hint: hint, Fields: []string{"runtime_comparison." + side}, Metadata: map[string]string{"block_id": id, "side": side}}
}

func projectAnswerRuntimeComparison(raw json.RawMessage, ctx *types.BusContext, arrays ...string) json.RawMessage {
	catalog := types.BuildRuntimeComparisonCatalog(ctx)
	if catalog == nil {
		return raw
	}
	operandSchema := func(operands map[string]types.TraceComparisonMeasurement) map[string]any {
		describe := func(items []types.TraceComparisonMeasurement) (string, []string) {
			rows, ids := make([]string, 0, len(items)), make([]string, 0, len(items))
			for _, m := range items {
				ids = append(ids, m.ID)
				rows = append(rows, describeRuntimeComparisonChoice(m))
			}
			return strings.Join(rows, "; "), ids
		}
		one, scalarIDs := describe(runtimeComparisonChoices(operands, false))
		points, pointIDs := describe(runtimeComparisonChoices(operands, true))
		props := map[string]any{}
		if len(scalarIDs) > 0 {
			props["measurement_id"] = map[string]any{"type": "string", "enum": scalarIDs, "description": one}
		}
		if len(pointIDs) > 0 {
			props["start_id"] = map[string]any{"type": "string", "enum": pointIDs, "description": points}
			props["end_id"] = map[string]any{"type": "string", "enum": pointIDs}
		}
		return map[string]any{"type": "object", "additionalProperties": false, "properties": props}
	}
	var root map[string]any
	if json.Unmarshal(raw, &root) != nil {
		return raw
	}
	props, _ := root["properties"].(map[string]any)
	comparison := map[string]any{"type": "object", "additionalProperties": false,
		"description": "Use a section for a standalone quantitative Trace comparison. Put the explanation in block.text and omit items and other structured payloads from that block. Preserve the existing measurement IDs when repairing block shape. Select the same metric and business role on both sides. Each side uses one measurement_id or two ordered marker IDs on the same thread. Omit a missing side. If both sides lack the requested metric, provide missing_metric alone. The renderer displays both values and the difference. Do not repeat unbound comparison numbers in prose. A comparison alone does not establish a cause.",
		"properties":  map[string]any{"baseline": operandSchema(catalog.Baseline), "current": operandSchema(catalog.Current), "missing_metric": map[string]any{"type": "string", "maxLength": 192}}}
	for _, name := range arrays {
		array, _ := props[name].(map[string]any)
		items, _ := array["items"].(map[string]any)
		fields, _ := items["properties"].(map[string]any)
		if fields != nil {
			fields["runtime_comparison"] = comparison
			if kind, ok := fields["kind"].(map[string]any); ok {
				if kinds, ok := kind["enum"].([]any); ok && !slices.Contains(kinds, any("section")) {
					kind["enum"] = append(kinds, "section")
				}
			}
		}
	}
	out, err := json.Marshal(root)
	if err != nil {
		return raw
	}
	return out
}

func runtimeComparisonChoices(operands map[string]types.TraceComparisonMeasurement, markers bool) []types.TraceComparisonMeasurement {
	choices := make([]types.TraceComparisonMeasurement, 0, len(operands))
	for _, item := range operands {
		if item.Caliber != types.TracePhaseStateCaliber && (item.Value == nil) == markers {
			choices = append(choices, item)
		}
	}
	sort.Slice(choices, func(i, j int) bool {
		a, b := choices[i], choices[j]
		rankA, rankB := runtimeComparisonChoiceRank(a.Metric), runtimeComparisonChoiceRank(b.Metric)
		if rankA != rankB {
			return rankA < rankB
		}
		if a.StartNS != b.StartNS {
			return a.StartNS < b.StartNS
		}
		return a.ID < b.ID
	})
	return choices[:min(48, len(choices))]
}

func runtimeComparisonChoiceRank(metric string) int {
	switch {
	case metric == "measure":
		return 0
	case strings.HasPrefix(metric, "Choreographer#doFrame"),
		strings.HasPrefix(metric, "DrawFrames"),
		strings.HasPrefix(metric, "draw-VRI"),
		strings.Contains(metric, "reportDrawFinished"),
		strings.Contains(metric, "queueBuffer"),
		metric == "traversal", metric == "layout":
		return 1
	default:
		return 2
	}
}

func describeRuntimeComparisonChoice(m types.TraceComparisonMeasurement) string {
	detail := fmt.Sprintf("%s %s tid=%d line=%d @%.6fs", m.ID, m.Metric, m.ThreadID, m.StartLine, float64(m.StartNS)/1e9)
	if m.Value != nil {
		detail += fmt.Sprintf("–%.6fs %.3f ms", float64(m.EndNS)/1e9, float64(*m.Value)/1e6)
	}
	return detail
}

// RenderRuntimeComparisonChoices preserves a bounded set of current, side-bound
// measurements in the required part of the Finalize prompt. It uses the same
// selector roster as the schema, and leaves business-role alignment to the model.
func RenderRuntimeComparisonChoices(ctx *types.AgentContext) (text string, hasPairedWork bool) {
	catalog := types.BuildRuntimeComparisonCatalog(agentBusContextForAnswerPatchScope(ctx))
	if catalog == nil {
		return "", false
	}
	evidence := catalog.VerifiedFrameComparison()
	work := render.RenderFrameCostDifference(evidence)
	return renderRuntimeComparisonPrompt(catalog, evidence, work), work != ""
}

func renderRuntimeComparisonChoices(catalog *types.RuntimeComparisonCatalog) string {
	evidence := catalog.VerifiedFrameComparison()
	return renderRuntimeComparisonPrompt(catalog, evidence, render.RenderFrameCostDifference(evidence))
}

func renderRuntimeComparisonPrompt(catalog *types.RuntimeComparisonCatalog, evidence *types.TraceFrameComparisonEvidence, paired string) string {
	if catalog == nil {
		return ""
	}
	if catalog.UnresolvedFrameSelection {
		return "## Trace frame correspondence\n\nThe native selector did not establish a baseline frame. Report each capture's supported observations separately and state that a frame difference is unavailable.\n\n"
	}
	baseline := runtimeComparisonChoices(catalog.Baseline, false)
	current := runtimeComparisonChoices(catalog.Current, false)
	metricKey := func(m types.TraceComparisonMeasurement) [2]string { return [2]string{m.Metric, m.Caliber} }
	matchingChoices := func(side, other []types.TraceComparisonMeasurement) []string {
		keys := make(map[[2]string]bool, len(other))
		for _, m := range other {
			keys[metricKey(m)] = true
		}
		rows := make([]string, 0, 12)
		for _, m := range side {
			if keys[metricKey(m)] {
				rows = append(rows, "- "+describeRuntimeComparisonChoice(m))
				if len(rows) == cap(rows) {
					break
				}
			}
		}
		return rows
	}
	b, c := matchingChoices(baseline, current), matchingChoices(current, baseline)
	var verified strings.Builder
	if pair, _, active := catalog.FramePairState(); active && pair.Baseline.HasWindow() && pair.Current.HasWindow() {
		fmt.Fprintf(&verified, "## Selected Trace frames\n\nBaseline: %s. Current: %s.\n", pair.Baseline, pair.Current)
		if pair.SelectionStatus != "" {
			fmt.Fprintf(&verified, "Native selection grade: %s. If the grade is reference_only, describe the comparison as a reference and leave equivalence unconfirmed.\n", pair.SelectionStatus)
		}
		verified.WriteString("These identities supersede preanalysis frame suggestions. Refer to the target and baseline by role in the analysis. The report publishes the frame IDs, threads, windows and verified differences directly from these receipts. Use only exact selected-window measurements for whole-frame totals.\n")
		if evidence != nil {
			fmt.Fprintf(&verified, "- %s\n", evidence.Window.Summary)
			if paired != "" {
				verified.WriteString("The report renders these measured differences and an evidence appendix. Use your own summary. Emit a concise section with id pair_cause explaining supported changes or why attribution remains open. Consider one-sided operations without assuming zero on the other side. Do not infer regression from total cost or optimization rank. Explain the matched inner calls, lock sites, peer work or CPU cost; never infer dependency from wakeup alone. Use an optional section pair_offset for distinct offsets if material. Each section must have one short paragraph in text. Keep wait owners separate: one parent wait per peer claim. A peer lock outside that exact wait cannot explain it. Never move an unscoped wait into a named phase. Distinguish all markers from those with waits. Avoid repeating generic state totals. Keep the summary, sections and appendix free of internal verification or preanalysis history. Keep inventories in other blocks. Do not reproduce the table. Use verified numbers only. Never label a shader cache hit as compilation. Use the measured hit duration only; wrapper remainder is unknown. Respect distinct marker counts. Multiple sleep segments can share one marker. Explain same-count changes via longest waits or per-operation cost, without claiming more calls. Never mix parent deltas with child averages. State unresolved mechanisms once, with their precise scope. The summary must be just one sentence. The appendix already contains both measured inventories.\n" + paired)
				verified.WriteString("\nScoped metric references (target minus baseline). For durations in the summary use ONLY these exact tokens or qualitative prose. Each expands to the complete scope, label and signed ms difference. Do not add numbers, units or your own labels around tokens. Use them also for state deltas in sections. Never add a phase and a state. Never transfer a phase state delta to the whole frame. Keep the interpretation in your own words.\n")
				metrics := render.FrameMetricReferences(evidence)
				for _, key := range slices.Sorted(maps.Keys(metrics)) {
					fmt.Fprintf(&verified, "%s %s\n", key, metrics[key])
				}
				peers := framePeerReferences(evidence)
				if len(peers) > 0 {
					verified.WriteString("For waker locks use only the exact reference below as a standalone sentence in section text. The renderer expands it with the bound caller and interval. Do not paraphrase a site, amount or owner in another phase. No reference proves causality.\n")
					for _, key := range slices.Sorted(maps.Keys(peers)) {
						fmt.Fprintf(&verified, "%s %s\n", key, peers[key])
					}
				}
			} else {
				verified.WriteString("Explain the leading work or dependency behind the following state changes. Show opposing changes as offsets.\n")
			}
			for _, state := range evidence.States {
				fmt.Fprintf(&verified, "- %s\n", state.Summary)
			}
		}
		verified.WriteString("\n")
	}
	verified.WriteString(renderRequiredPairedLockWaits(evidence))
	if evidence != nil && (paired == "" || evidence.CurrentWideJoint != nil) {
		verified.WriteString(render.RenderFrameExclusiveRunning(evidence.RunningDeltas, evidence.BaselineRunning, evidence.CurrentRunning, ""))
		verified.WriteString(render.RenderFrameWaitEvidence(evidence.WaitEvidence, ""))
		verified.WriteString(render.RenderPairedFrameJointAnalysis(evidence.BaselineJoint, evidence.CurrentJoint, evidence.CurrentWideJoint, ""))
	}
	if evidence != nil && len(evidence.Phases) > 0 {
		verified.WriteString("## Verified phase differences\n\nUse internal phases to locate the main scheduler state changes. Distinguish phase states from whole-window states. The report automatically publishes these native facts. Nested phases share time. Wakeups and overlaps alone leave frame causality and the wait dependency unproven.\n")
		for _, phase := range evidence.Phases[:min(3, len(evidence.Phases))] {
			fmt.Fprintf(&verified, "- %s\n", phase.Duration.Summary)
			for _, state := range phase.States {
				if *state.Delta != 0 {
					fmt.Fprintf(&verified, "  - Within %s: %s\n", phase.Duration.Metric, state.Summary)
				}
			}
			if len(phase.Missing) > 0 {
				fmt.Fprintf(&verified, "  - Within-phase state breakdown incomplete: %s.\n", strings.Join(phase.Missing, ", "))
			}
		}
		verified.WriteString("\n")
	}
	if len(b) == 0 || len(c) == 0 {
		return verified.String()
	}
	return verified.String() + "## Bound Trace comparison measurements\n\n" +
		"Open with the user's scenario and the main finding. Use quantitative evidence where it supports that finding. " +
		"For an additional quantitative difference that the report does not already publish, select the matching baseline and current measurement_id in runtime_comparison on a section block. Preserve the measurement IDs and move the comparison to a section if a summary count repair is needed. " +
		"Use measurements of the same business phase within the relevant frame on each side. Matching names alone do not establish frame correspondence or causality. " +
		"The renderer computes the difference. For a frame comparison, if the submission interval lacks a verified endpoint or an admitted interval on either side, report insufficient evidence without a numeric delta. Use missing_metric alone when neither side can bind the interval.\n\n" +
		"### Baseline\n" + strings.Join(b, "\n") + "\n\n### Current\n" + strings.Join(c, "\n") + "\n\n"
}
