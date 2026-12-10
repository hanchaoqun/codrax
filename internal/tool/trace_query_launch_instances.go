package tool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// HMC-04.3 slice 5/6: the launch_instances view on the trace_query tool. The
// engine publishes one typed result; this file adds the schema's selection row
// and the result's field legend (both from the view's single teaching source),
// the input contract, the streamed lane, the observation records (one window
// record plus one record per listed instance, each keyed by the engine's
// launch face), their decoder and the view's text.

const TraceLaunchInstancePredicate = "launch_instance_observation"

const (
	traceLaunchWindowSubject   = "launch instances window"
	traceLaunchInstanceSubject = "launch instance"
)

func traceQueryLaunchInstancesSchema(schema json.RawMessage) json.RawMessage {
	var obj map[string]any
	if json.Unmarshal(schema, &obj) != nil {
		return schema
	}
	properties, _ := obj["properties"].(map[string]any)
	view, _ := properties["view"].(map[string]any)
	if view == nil {
		return schema
	}
	// The selection row states the view's pid once (the launched app's
	// process id, optional); the shared pid field carries no second copy.
	description, _ := view["description"].(string)
	view["description"] = description + " " + tracequery.LaunchInstancesTeaching
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(obj) != nil {
		return schema
	}
	return out.Bytes()
}

// traceQueryLaunchInstancesInput: the view reads a time window and an
// optional process pid only; every other selector is refused with a repair
// instead of being silently ignored.
func traceQueryLaunchInstancesInput(p traceQueryParams) (traceQueryParams, *types.ToolResult) {
	if tracequery.CanonicalViewName(p.View) != tracequery.ViewLaunchInstances {
		return p, nil
	}
	scope := strings.ToLower(strings.TrimSpace(p.TargetScope))
	var fields []string
	if strings.TrimSpace(p.Thread) != "" {
		fields = append(fields, "thread")
	}
	if scope != "" && scope != tracequery.TargetScopeProcess {
		fields = append(fields, "target_scope")
	}
	if p.LineStart.Int() != 0 || p.LineEnd.Int() != 0 {
		fields = append(fields, "line_start", "line_end")
	}
	if strings.TrimSpace(p.Pattern) != "" || len(p.Patterns) > 0 || strings.TrimSpace(p.SpanName) != "" {
		fields = append(fields, "pattern", "patterns", "span_name")
	}
	if len(fields) > 0 {
		hint := "launch_instances reads time_start/time_end and an optional process pid only. Omit thread, line and name selectors; use pid for the launched app's process."
		return p, &types.ToolResult{ToolName: "trace_query", Summary: hint, Timestamp: time.Now(), Repair: &types.ToolRepair{Code: "trace_query_launch_instances_input", Fields: fields, Hint: hint}}
	}
	p.TargetScope = ""
	if p.PID.Int() > 0 {
		p.TargetScope = tracequery.TargetScopeProcess
	}
	return p, nil
}

func (t *TraceQuery) streamLaunchInstances(ctx *types.BusContext, p traceQueryParams, path, sourceLabel, callCaveat string, window traceQueryNormalizedWindow) (types.ToolResult, bool) {
	if tracequery.CanonicalViewName(p.View) != tracequery.ViewLaunchInstances || tracequery.TracePathRequiresCompositeIndex(path) {
		return types.ToolResult{}, false
	}
	q := traceQueryBuildQuery(ctx, p, sourceLabel, path, window.RequestedStart, window.RequestedEnd)
	result, err := tracequery.StreamLaunchInstances(contextFromBus(ctx), path, q)
	if err != nil {
		if traceQueryIsCancellation(err) {
			return traceQueryCancellationResult(p.View, path, err), true
		}
		return types.ToolResult{ToolName: t.Name(), Summary: "Launch instance query failed: " + err.Error(), Timestamp: time.Now()}, true
	}
	traceQueryAppendCallCaveats(&result, callCaveat)
	payload, failure := traceQueryMarshalPayload(t.Name(), result)
	if failure != nil {
		return *failure, true
	}
	payloadRef := StoreBlobArtifact(ctxWorkDir(ctx), t.Name(), "trace-query-result.json", string(payload))
	preview, rawRef := StoreBlob(ctx, t.Name(), traceQuerySummary(result, p, sourceLabel, payloadRef))
	if rawRef == "" {
		rawRef = payloadRef
	}
	now := time.Now()
	return types.ToolResult{ToolName: t.Name(), Success: true, Summary: preview, RawRef: rawRef, Timestamp: now,
		Observations:           traceQueryTypedObservations(result, sourceLabel, payloadRef, rawRef, "", now, q),
		TraceQuerySourceRead:   traceQuerySourceReadCandidate(result),
		TraceQueryWindowReplay: traceQueryIntervalNavigationCandidate(result),
		TraceStatistics:        traceQueryStatisticsCandidate(result),
		TraceEvidenceAuthority: traceQueryEvidenceAuthorityWithSource(result, sourceLabel, payloadRef, rawRef, "", now, q)}, true
}

// traceLaunchWindowNote is the window record's typed body: the result with
// its instance list moved to the instance records.
type traceLaunchWindowNote struct {
	tracequery.LaunchInstancesResult
	InstanceIDs []string `json:"instance_ids"`
}

// traceQueryLaunchInstancesObservations: one window record (counts,
// relations, generations, unattributed and comment rows, caveats) and one
// record per listed instance, in the engine's line order. The bodies are
// deterministic functions of the engine result, so two calls with one face
// publish byte-identical records.
func traceQueryLaunchInstancesObservations(p *tracequery.LaunchInstancesResult, ref types.ObservationSourceRef, scope, at string) []types.ObservationRecord {
	if p == nil || !tracequery.ValidLaunchInstances(*p) {
		return nil
	}
	ref.QueryWindowKnown = true
	ref.QueryWindowStartTs, ref.QueryWindowEndTs = p.Window.StartTs, p.Window.EndTs
	window := traceLaunchWindowNote{LaunchInstancesResult: *p}
	window.Instances = []tracequery.LaunchInstanceView{}
	for _, inst := range p.Instances {
		window.InstanceIDs = append(window.InstanceIDs, inst.ID)
	}
	body, err := json.Marshal(window)
	if err != nil {
		return nil
	}
	base := types.ObservationRecord{Origin: types.AnswerEvidenceOriginRuntimeArtifact, Producer: "trace_query", Role: types.AnswerAggregateRoleSupportingCoverage,
		GroundingPolicy: types.ClaimGroundingHard, ProvenanceLane: types.ObservationProvenanceArtifactSpan, SourceRef: ref,
		ClaimKey: TraceLaunchInstancePredicate, Predicate: TraceLaunchInstancePredicate, ObservedAt: at, Confidence: 1}
	w := base
	w.ID = "trace_query:" + scope + "#launch_instances_window"
	w.Span = types.ObservationSpan{StartTs: p.Window.StartTs, EndTs: p.Window.EndTs}
	w.Subject, w.Object = traceLaunchWindowSubject, p.Status
	w.Summary = fmt.Sprintf("Launch instances in the window: %d listed of %d, %d omitted by the display cap; exact protocol records, not a ranking or a cause", p.Counts.ListedInstances, p.Counts.WindowInstances, p.Counts.OmittedInstances)
	w.RichNotes = []string{types.TraceNoteKeyLaunchInstances + "=" + string(body)}
	out := []types.ObservationRecord{w}
	for i, inst := range p.Instances {
		raw, err := json.Marshal(inst)
		if err != nil {
			return nil
		}
		r := base
		r.ID = fmt.Sprintf("trace_query:%s#launch_instance:%d", scope, i+1)
		r.Span = traceLaunchInstanceSpan(inst)
		r.Subject, r.Object = traceLaunchInstanceSubject, inst.ID
		r.Summary = fmt.Sprintf("Launch instance %s (%s), window relation %s; recorded phases and endpoints from exact protocol rows, not a cause", inst.ID, inst.Kind, inst.WindowRelation)
		r.RichNotes = []string{types.TraceNoteKeyLaunchInstance + "=" + string(raw)}
		out = append(out, r)
	}
	return out
}

func traceLaunchInstanceSpan(inst tracequery.LaunchInstanceView) types.ObservationSpan {
	var span types.ObservationSpan
	a := inst.Anchor
	if a.Begin != nil {
		span.LineStart, span.StartTs = a.Begin.Line, a.Begin.Ts
	}
	if a.End != nil {
		span.LineEnd, span.EndTs = a.End.Line, a.End.Ts
	}
	if a.Begin == nil && a.End != nil {
		span.LineStart, span.StartTs = a.End.Line, a.End.Ts
	}
	if a.End == nil && a.Begin != nil {
		span.LineEnd, span.EndTs = a.Begin.Line, a.Begin.Ts
	}
	return span
}

// traceLaunchRecordShapeValid is the typed producer shape both record kinds
// share.
func traceLaunchRecordShapeValid(r types.ObservationRecord) bool {
	ref := r.SourceRef
	return !r.Negative && r.Predicate == TraceLaunchInstancePredicate && r.ClaimKey == r.Predicate &&
		r.Origin == types.AnswerEvidenceOriginRuntimeArtifact && types.RuntimeObservationProducerIsDeterministicQuery(r.Producer) &&
		r.Role == types.AnswerAggregateRoleSupportingCoverage && r.GroundingPolicy == types.ClaimGroundingHard &&
		r.ProvenanceLane == types.ObservationProvenanceArtifactSpan && ref.Kind == types.ObservationSourceRuntimeArtifact &&
		ref.Path != "" && ref.QueryScopeID != "" && ref.PayloadRef != "" && ref.QueryWindowKnown
}

func traceLaunchUniqueNote(r types.ObservationRecord, key string) (json.RawMessage, bool) {
	var raw json.RawMessage
	count := 0
	for _, note := range r.RichNotes {
		if value, ok := strings.CutPrefix(note, key+"="); ok {
			raw = json.RawMessage(value)
			count++
		}
	}
	return raw, count == 1 && len(raw) <= 256<<10 && traceRootCauseReportHasUniqueNestedKeys(raw)
}

// IsTraceLaunchInstanceRecord reports a launch_instances producer record
// (typed predicate and producer shape; never text).
func IsTraceLaunchInstanceRecord(r types.ObservationRecord) bool {
	return traceLaunchRecordShapeValid(r)
}

// IsTraceLaunchWindowRecord reports the window record of one call.
func IsTraceLaunchWindowRecord(r types.ObservationRecord) bool {
	return traceLaunchRecordShapeValid(r) && r.Subject == traceLaunchWindowSubject
}

// DecodeTraceLaunchInstances reassembles one call's published view from its
// window record and its instance records (same query scope and payload).
// Any missing, extra, duplicated or inconsistent record refuses the whole
// call; no partial view is returned.
func DecodeTraceLaunchInstances(window types.ObservationRecord, records []types.ObservationRecord) (tracequery.LaunchInstancesResult, bool) {
	var note traceLaunchWindowNote
	if !traceLaunchRecordShapeValid(window) || window.Subject != traceLaunchWindowSubject {
		return note.LaunchInstancesResult, false
	}
	raw, ok := traceLaunchUniqueNote(window, types.TraceNoteKeyLaunchInstances)
	if !ok || json.Unmarshal(raw, &note) != nil {
		return tracequery.LaunchInstancesResult{}, false
	}
	p := note.LaunchInstancesResult
	ref := window.SourceRef
	if p.SourcePath != ref.Path || p.Status != window.Object || p.Window.StartTs != ref.QueryWindowStartTs || p.Window.EndTs != ref.QueryWindowEndTs ||
		p.Window.StartTs != window.Span.StartTs || p.Window.EndTs != window.Span.EndTs || p.TargetPID != ref.QueryTargetPID || len(note.InstanceIDs) != p.Counts.ListedInstances {
		return tracequery.LaunchInstancesResult{}, false
	}
	byID := map[string]tracequery.LaunchInstanceView{}
	for _, r := range records {
		if !traceLaunchRecordShapeValid(r) || r.Subject != traceLaunchInstanceSubject || r.SourceRef.Path != ref.Path || r.SourceRef.QueryScopeID != ref.QueryScopeID || r.SourceRef.PayloadRef != ref.PayloadRef {
			continue
		}
		raw, ok := traceLaunchUniqueNote(r, types.TraceNoteKeyLaunchInstance)
		var inst tracequery.LaunchInstanceView
		if !ok || json.Unmarshal(raw, &inst) != nil || inst.ID != r.Object {
			return tracequery.LaunchInstancesResult{}, false
		}
		if old, dup := byID[inst.ID]; dup {
			a, _ := json.Marshal(old)
			b, _ := json.Marshal(inst)
			if !bytes.Equal(a, b) {
				return tracequery.LaunchInstancesResult{}, false
			}
		}
		byID[inst.ID] = inst
	}
	p.Instances = make([]tracequery.LaunchInstanceView, 0, len(note.InstanceIDs))
	for _, id := range note.InstanceIDs {
		inst, ok := byID[id]
		if !ok {
			return tracequery.LaunchInstancesResult{}, false
		}
		p.Instances = append(p.Instances, inst)
	}
	if len(byID) != len(note.InstanceIDs) || !tracequery.ValidLaunchInstances(p) {
		return tracequery.LaunchInstancesResult{}, false
	}
	return p, true
}

func launchMs(v *float64) string {
	if v == nil {
		return "未知"
	}
	return fmt.Sprintf("%.3fms", *v)
}

func launchPoint(p *tracequery.LaunchPointView) string {
	if p == nil {
		return "未记录"
	}
	return fmt.Sprintf("行%d@%.6f秒", p.Line, p.Ts)
}

func launchRecordLine(r tracequery.LaunchRecordView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q", r.Record)
	for _, kv := range [][2]string{{"package", r.Package}, {"class", r.Class}, {"bundle", r.Bundle}, {"ability", r.AbilityName}, {"reported_type", r.ReportedType}, {"text", r.SourceText}} {
		if kv[1] != "" {
			fmt.Fprintf(&b, " %s=%q", kv[0], kv[1])
		}
	}
	fmt.Fprintf(&b, "；TID=%d 进程=%d；begin=%s end=%s；completion=%s；时长=%s；窗口关系=%s 窗口内=%s", r.TID, r.HostPID, launchPoint(r.Begin), launchPoint(r.End), r.Completion, launchMs(r.DurationMs), r.WindowRelation, launchMs(r.InWindowMs))
	return b.String()
}

// launchTargetPIDText states in plain words how the query's pid selected a
// host process; the typed identity basis itself is a machine value and is
// never printed.
func launchTargetPIDText(p tracequery.LaunchInstancesResult) string {
	switch p.MembershipAuthority {
	case tracequery.LaunchPIDBasisHostProcess:
		return "按宿主进程号匹配"
	case tracequery.LaunchPIDBasisHostProcessSliceOnly:
		return "按宿主进程号匹配；全采集的进程身份事实不可得，只核对了已加载的片段"
	case tracequery.LaunchPIDBasisContainerPIDUnique:
		return fmt.Sprintf("容器内进程号，属于唯一的宿主进程=%d", p.TargetHostPID)
	case tracequery.LaunchPIDBasisContainerPIDAmbiguous:
		return "容器内进程号，属于多个宿主进程，未按进程列出"
	}
	return fmt.Sprintf("宿主进程=%d", p.TargetHostPID)
}

// launchRefPoint renders one bounding side of a derived phase: the bounding
// record's protocol text when it has one, then its row or "not recorded".
func launchRefPoint(record string, p *tracequery.LaunchPointView) string {
	if record == "" {
		return launchPoint(p)
	}
	return fmt.Sprintf("%q %s", record, launchPoint(p))
}

// TraceLaunchInstancesText renders one published view without the field
// legend: the answer-stage handoff states the legend once per section and
// then each shown query's text. Instance and list limits are the engine's;
// this renderer cuts nothing else.
func TraceLaunchInstancesText(p tracequery.LaunchInstancesResult) string {
	return traceLaunchInstancesText(p, "")
}

// TraceLaunchInstancesToolText is the view's text in the trace_query tool
// result: the field legend (with the async pairing rule) once, right under
// the view heading, then the same listing as TraceLaunchInstancesText. One
// result states one view, so the legend is written once per result.
func TraceLaunchInstancesToolText(p tracequery.LaunchInstancesResult) string {
	return traceLaunchInstancesText(p, tracequery.LaunchInstancesResultTeaching)
}

// traceLaunchInstancesHeading opens the view's text; in a tool result the
// legend block (the result teaching and a blank line) follows it.
const traceLaunchInstancesHeading = "## 启动实例（launch_instances）\n"

// traceLaunchInstancesLegendSpan is the byte range of the legend block in a
// trace_query summary: found by the exact heading-plus-legend text at a line
// start, nothing else. The legend moved to the result from the tool schema
// (U-391-2 ④), so StoreBlob charges it to neither budget: a result is inline
// exactly when its text without the legend is, and a preview's head keeps
// every listing line it would keep without the legend.
func traceLaunchInstancesLegendSpan(summary string) (blobSpan, bool) {
	block := tracequery.LaunchInstancesResultTeaching + "\n\n"
	at := strings.Index(summary, traceLaunchInstancesHeading+block)
	if at < 0 || at > 0 && summary[at-1] != '\n' {
		return blobSpan{}, false
	}
	start := at + len(traceLaunchInstancesHeading)
	return blobSpan{start: start, end: start + len(block)}, true
}

func traceLaunchInstancesText(p tracequery.LaunchInstancesResult, legend string) string {
	var b strings.Builder
	b.WriteString(traceLaunchInstancesHeading)
	if legend != "" {
		b.WriteString(legend + "\n\n")
	}
	fmt.Fprintf(&b, "查询窗口=[%.6f,%.6f]秒；来源=%q；状态=%s", p.Window.StartTs, p.Window.EndTs, p.SourcePath, p.Status)
	if p.Status != "available" {
		fmt.Fprintf(&b, "；原因=%s\n", p.Reason)
		return b.String()
	}
	if p.TargetPID > 0 {
		fmt.Fprintf(&b, "；目标进程pid=%d（%s）", p.TargetPID, launchTargetPIDText(p))
	}
	fmt.Fprintf(&b, "；采集范围=[%.6f,%.6f]秒；complete=%t。\n", p.Capture.StartTs, p.Capture.EndTs, p.Complete)
	c := p.Counts
	fmt.Fprintf(&b, "实例：全采集=%d，目标范围=%d（其中窗口外=%d），窗口内=%d，列出=%d，按上限省略=%d。\n", c.CaptureInstances, c.TargetInstances, c.OutsideWindow, c.WindowInstances, c.ListedInstances, c.OmittedInstances)
	if len(p.Hosts) > 0 {
		b.WriteString("各进程窗口内实例数：")
		for i, h := range p.Hosts {
			if i > 0 {
				b.WriteString("，")
			}
			fmt.Fprintf(&b, "%d=%d", h.HostPID, h.Instances)
		}
		fmt.Fprintf(&b, "（省略进程=%d）。\n", c.OmittedHosts)
	}
	for _, inst := range p.Instances {
		fmt.Fprintf(&b, "- 实例 %s；类型=%s；进程=%d 第%d代 序号=%d；列出依据=%s；窗口关系=%s", inst.ID, inst.Kind, inst.HostPID, inst.ProcessGeneration, inst.Ordinal, inst.ListedBy, inst.WindowRelation)
		for _, kv := range [][2]string{{"package", inst.Package}, {"class", inst.Class}, {"bundle", inst.Bundle}, {"reported_type", inst.ReportedType}, {"reported_type_basis", inst.ReportedTypeBasis}, {"vendor_cold_app_start", inst.VendorColdAppStart}, {"process_phases_at", inst.GenerationPhases}, {"parent", inst.ParentID}} {
			if kv[1] != "" {
				fmt.Fprintf(&b, "；%s=%s", kv[0], kv[1])
			}
		}
		if inst.ProcessCreationOffsetMs != nil {
			fmt.Fprintf(&b, "；进程创建相对本次启动=%s", launchMs(inst.ProcessCreationOffsetMs))
		}
		if inst.PreActivityFrameCallbacks > 0 {
			fmt.Fprintf(&b, "；首个activity前帧回调=%d", inst.PreActivityFrameCallbacks)
		}
		fmt.Fprintf(&b, "。\n  启动记录：%s。\n", launchRecordLine(inst.Anchor))
		for _, ph := range inst.Phases {
			fmt.Fprintf(&b, "  阶段：%s。\n", launchRecordLine(ph))
		}
		if inst.OmittedPhases > 0 {
			fmt.Fprintf(&b, "  另省略阶段=%d。\n", inst.OmittedPhases)
		}
		for _, d := range inst.DerivedPhases {
			fmt.Fprintf(&b, "  派生阶段 %s：status=%s", d.Phase, d.Status)
			if d.BeginRecord != "" || d.EndRecord != "" || d.Begin != nil || d.End != nil {
				fmt.Fprintf(&b, "；起=%s；止=%s；时长=%s", launchRefPoint(d.BeginRecord, d.Begin), launchRefPoint(d.EndRecord, d.End), launchMs(d.DurationMs))
			}
			if d.WindowRelation != "" {
				fmt.Fprintf(&b, "；窗口关系=%s 窗口内=%s", d.WindowRelation, launchMs(d.InWindowMs))
			}
			b.WriteString("。\n")
		}
		for _, g := range inst.Gaps {
			fmt.Fprintf(&b, "  记录间隔（%s）：%s→%s，时长=%s，窗口内=%s。\n", g.Attribution, launchPoint(&g.Begin), launchPoint(&g.End), launchMs(g.DurationMs), launchMs(g.InWindowMs))
		}
		if inst.OmittedGaps > 0 {
			fmt.Fprintf(&b, "  另省略间隔=%d。\n", inst.OmittedGaps)
		}
		for _, ep := range inst.Endpoints {
			fmt.Fprintf(&b, "  端点 %s：%s；依据=%s", ep.Kind, ep.Status, ep.Basis)
			if ep.Order != "" {
				fmt.Fprintf(&b, "；顺序=%s", ep.Order)
			}
			if ep.At != nil {
				fmt.Fprintf(&b, "；位置=%s；窗口关系=%s", launchPoint(ep.At), ep.WindowRelation)
			}
			if ep.Witness != nil {
				fmt.Fprintf(&b, "；记录=%q TID=%d 进程=%d", ep.Witness.Record, ep.Witness.TID, ep.Witness.HostPID)
			}
			b.WriteString("。\n")
		}
		if inst.OmittedEndpoints > 0 {
			fmt.Fprintf(&b, "  另省略端点=%d。\n", inst.OmittedEndpoints)
		}
		for _, ob := range inst.Observations {
			fmt.Fprintf(&b, "  关联记录：%s。\n", launchRecordLine(ob))
		}
		if inst.OmittedObservations > 0 {
			fmt.Fprintf(&b, "  另省略关联记录=%d。\n", inst.OmittedObservations)
		}
	}
	for _, g := range p.Generations {
		fmt.Fprintf(&b, "- 进程 %d 第%d代：start_kind=%s（%s）start=%s", g.HostPID, g.ProcessGeneration, g.StartKind, g.StartBasis, launchPoint(g.Start))
		if g.CreatorTID > 0 || g.CreatorPID > 0 {
			fmt.Fprintf(&b, " creator_tid=%d creator_pid=%d", g.CreatorTID, g.CreatorPID)
		}
		fmt.Fprintf(&b, " specialization=%s；end_kind=%s end=%s；", launchPoint(g.Specialization), g.EndKind, launchPoint(g.End))
		if g.NamespacePID > 0 {
			fmt.Fprintf(&b, "namespace_pid=%d（%s）", g.NamespacePID, g.NamespaceBasis)
		} else {
			fmt.Fprintf(&b, "namespace_pid=未发布（%s）", g.NamespaceBasis)
		}
		if len(g.Names) > 0 {
			fmt.Fprintf(&b, "；名称=%s", strings.Join(g.Names, "/"))
		}
		if g.OmittedNames > 0 {
			fmt.Fprintf(&b, "（另省略名称=%d）", g.OmittedNames)
		}
		b.WriteString("。\n")
		for _, d := range g.Intervals {
			fmt.Fprintf(&b, "  进程区间 %s：status=%s；%s→%s；时长=%s", d.Phase, d.Status, launchPoint(d.Begin), launchPoint(d.End), launchMs(d.DurationMs))
			if d.WindowRelation != "" {
				fmt.Fprintf(&b, "；窗口内=%s", launchMs(d.InWindowMs))
			}
			b.WriteString("。\n")
		}
		for _, ph := range g.Phases {
			fmt.Fprintf(&b, "  进程阶段：%s。\n", launchRecordLine(ph))
		}
		for _, ev := range g.Events {
			fmt.Fprintf(&b, "  进程事件：%s。\n", launchRecordLine(ev))
		}
		if g.OmittedPhases+g.OmittedEvents+g.EventsBeyondKept > 0 {
			fmt.Fprintf(&b, "  另省略进程阶段=%d、进程事件=%d、超出保留的进程事件=%d。\n", g.OmittedPhases, g.OmittedEvents, g.EventsBeyondKept)
		}
	}
	for _, r := range p.Relations {
		fmt.Fprintf(&b, "- 关系 %s（exact=%t）：%s → %s", r.Relation, r.Exact, r.From, r.To)
		if r.Note != "" {
			fmt.Fprintf(&b, "；%s", r.Note)
		}
		b.WriteString("。\n")
	}
	fmt.Fprintf(&b, "关系：窗口内=%d，列出=%d，按上限省略=%d。\n", c.WindowRelations, c.ListedRelations, c.OmittedRelations)
	for _, r := range p.Unattributed {
		fmt.Fprintf(&b, "- 未归属记录：%s", launchRecordLine(r))
		if r.ReportedPID > 0 {
			fmt.Fprintf(&b, "；报告pid=%d", r.ReportedPID)
		}
		b.WriteString("。\n")
	}
	fmt.Fprintf(&b, "未归属记录：窗口内=%d，列出=%d，省略=%d。\n", c.WindowUnattributed, c.ListedUnattributed, c.OmittedUnattributed)
	for _, s := range p.SourceComments {
		fmt.Fprintf(&b, "- 来源表注释行（visibility=%s）：table=%s row_id=%d", s.Visibility, s.Table, s.RowID)
		for _, kv := range [][2]string{{"name", s.Name}, {"owner_issue", s.OwnerIssue}} {
			if kv[1] != "" {
				fmt.Fprintf(&b, " %s=%q", kv[0], kv[1])
			}
		}
		if s.OwnerPID > 0 {
			fmt.Fprintf(&b, " owner_pid=%d", s.OwnerPID)
		}
		fmt.Fprintf(&b, " start_ns=%d end_ns=%d 窗口关系=%s。\n", s.StartNS, s.EndNS, s.WindowRelation)
	}
	if c.WindowSourceComments+c.OwnerUnknownComments > 0 {
		fmt.Fprintf(&b, "来源表注释行：窗口内=%d，列出=%d，省略=%d，归属进程未知=%d；注释行不是启动实例。\n", c.WindowSourceComments, c.ListedSourceComments, c.OmittedSourceComments, c.OwnerUnknownComments)
	}
	for _, caveat := range p.Caveats {
		fmt.Fprintf(&b, "- %s\n", caveat)
	}
	return b.String()
}
