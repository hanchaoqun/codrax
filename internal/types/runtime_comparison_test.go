package types

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestRuntimeComparisonRetainsOperandsWithoutResolvedFrameMatch(t *testing.T) {
	base, target := int64(11), int64(17)
	catalog := &RuntimeComparisonCatalog{
		UnresolvedFrameSelection: true,
		Baseline:                 map[string]TraceComparisonMeasurement{"b": {ID: "b", Source: "baseline", Metric: "work", Value: &base}},
		Current:                  map[string]TraceComparisonMeasurement{"t": {ID: "t", Source: "target", Metric: "work", Value: &target}},
	}
	selection := &AnswerRuntimeComparisonReceipt{Baseline: &RuntimeComparisonOperand{MeasurementID: "b"}, Current: &RuntimeComparisonOperand{MeasurementID: "t"}}
	fact, err := catalog.Bind("work", "", selection)
	if err != nil || fact.Delta != nil || fact.Status != "not_comparable" || fact.Reason != "unresolved_frame_correspondence" ||
		*fact.Baseline.Value != base || *fact.Current.Value != target {
		t.Fatalf("unresolved selection did not retain independent measurements: %+v %v", fact, err)
	}
}

func TestPairedFrameRetainedPhaseArchiveReplay(t *testing.T) {
	logPath, reportPath := os.Getenv("CODRAX_PAIRED_PHASE_LOG"), os.Getenv("CODRAX_PAIRED_PHASE_REPORT")
	if logPath == "" || reportPath == "" {
		t.Skip("set the paired-frame draft log and retained measurement JSON")
	}
	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	_, raw, ok := strings.Cut(string(log), "tool=emit_answer_document params=")
	draft, _, _ := strings.Cut(raw, "\n")
	var doc AnswerDocumentV2
	if !ok || json.Unmarshal([]byte(draft), &doc) != nil || !strings.Contains(draft, "没有同名的 measure") {
		t.Fatal("archived first draft does not contain the false missing-measure claim")
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatal(err)
	}
	var archive struct {
		Report TraceComparisonReport `json:"comparison_report"`
	}
	if err := json.Unmarshal(data, &archive); err != nil {
		t.Fatal(err)
	}
	catalog := &RuntimeComparisonCatalog{Baseline: map[string]TraceComparisonMeasurement{}, Current: map[string]TraceComparisonMeasurement{}, framePair: &TraceFramePair{}}
	for _, f := range archive.Report.Comparisons {
		if f.Status != "available" || f.Metric != "measure" && f.Metric != "Choreographer#doFrame" {
			continue
		}
		catalog.Baseline[f.Baseline.ID], catalog.Current[f.Current.ID] = *f.Baseline, *f.Current
		if f.Metric == "Choreographer#doFrame" {
			catalog.framePair.Baseline = TraceFrameAnchor{TID: f.Baseline.ThreadID, StartNS: f.Baseline.StartNS, EndNS: f.Baseline.EndNS}
			catalog.framePair.Current = TraceFrameAnchor{TID: f.Current.ThreadID, StartNS: f.Current.StartNS, EndNS: f.Current.EndNS}
		}
	}
	appendFrameComparisonEvidence(&doc, catalog, "zh")
	reconcilePairedFrameReport(&doc)
	if doc.FrameComparisonLead == nil || *doc.FrameComparisonLead.Delta != 22_376_000 {
		t.Fatal("missing exact paired measure difference from archived evidence")
	}
	for _, block := range doc.Blocks {
		if strings.Contains(block.Text, "没有同名的 measure") {
			t.Fatalf("false missing-measure claim remains in %q", block.ID)
		}
	}
}

func TestRuntimeComparisonBinding(t *testing.T) {
	ptr := func(n int64) *int64 { return &n }
	baseline := TraceComparisonMeasurement{ID: "b", Source: "baseline.trace", Metric: "thread.runnable_wall_time", Caliber: "target_thread_state_partition", Value: ptr(15)}
	current := TraceComparisonMeasurement{ID: "c", Source: "current.trace", Metric: baseline.Metric, Caliber: baseline.Caliber, Value: ptr(40)}
	c := &RuntimeComparisonCatalog{Baseline: map[string]TraceComparisonMeasurement{"b": baseline}, Current: map[string]TraceComparisonMeasurement{"c": current}}
	b, r := &RuntimeComparisonOperand{MeasurementID: "b"}, &RuntimeComparisonOperand{MeasurementID: "c"}
	receipt := &AnswerRuntimeComparisonReceipt{Baseline: b, Current: r}
	assert := func(want int64) {
		t.Helper()
		f, err := c.Bind("test", "explanation", receipt)
		if err != nil || f.Delta == nil || *f.Delta != want || f.CausalStatus != "unresolved" {
			t.Fatalf("bad comparison: %+v, %v", f, err)
		}
		receipt.Bound = f
	}
	assert(25)
	current.Value = ptr(15)
	c.Current["c"] = current
	assert(0)
	current.Value = ptr(10)
	c.Current["c"] = current
	assert(-5)
	baseline.Value = ptr(0)
	c.Baseline["b"] = baseline
	assert(10)
	if receipt.Bound.RelativeChange != nil || receipt.Bound.RelativeReason != "baseline_is_zero" {
		t.Fatal("zero baseline had relative change")
	}
	delete(c.Current, "c")
	if _, err := c.Bind("test", "explanation", receipt); err == nil {
		t.Fatal("fresh selector accepted an unknown ID")
	}
	f, err := c.Revalidate("test", "explanation", receipt)
	if err != nil || f.Delta != nil || f.Baseline.Value == nil || f.Current.Value != nil {
		t.Fatalf("bad stale projection: %+v %v", f, err)
	}
	receipt.Current = nil
	missing, err := c.Bind("test", "explanation", receipt)
	if err != nil || missing.Delta != nil || missing.Reason != "current_measurement_unavailable" {
		t.Fatalf("bad missing projection: %+v %v", missing, err)
	}
	clone := receipt.Clone()
	*clone.Bound.Delta = 99
	if *receipt.Bound.Delta != 10 {
		t.Fatal("comparison draft aliases accepted delta")
	}
}

func TestRuntimeComparisonEndpointOwnership(t *testing.T) {
	catalog := map[string]TraceComparisonMeasurement{
		"a": {ID: "a", Source: "trace", Generation: "v", ThreadID: 7, Metric: "a", Caliber: "marker_begin", StartLine: 10, StartNS: 10},
		"b": {ID: "b", Source: "trace", Generation: "v", ThreadID: 7, Metric: "b", Caliber: "marker_begin", StartLine: 20, StartNS: 35},
	}
	operand := &RuntimeComparisonOperand{StartID: "a", EndID: "b"}
	value, err := comparisonOperand(operand, catalog)
	if err != nil || *value.Value != 25 || value.StartLine != 10 || value.EndLine != 20 {
		t.Fatalf("bad marker interval: %+v %v", value, err)
	}
	bad := catalog["b"]
	bad.ThreadID = 8
	catalog["b"] = bad
	if _, err := comparisonOperand(operand, catalog); err == nil {
		t.Fatal("cross-thread interval accepted")
	}
}

func TestRuntimeComparisonRepairsMixedMainAndRenderThreadOperands(t *testing.T) {
	const metric = "thread.running_wall_time"
	baseline := TraceFrameAnchor{TID: 10536, StartNS: 150_787_067_000, EndNS: 150_789_427_000}
	current := TraceFrameAnchor{TID: 11469, StartNS: 154_244_691_000, EndNS: 154_245_677_000}
	account := func(id, path string, anchor TraceFrameAnchor, tid int, value int64) TraceComparisonMeasurement {
		return TraceComparisonMeasurement{
			ID: id, Source: path, Metric: metric, Caliber: "target_thread_state_partition", Coverage: "complete",
			ThreadID: tid, StartLine: 10, EndLine: 100, StartNS: anchor.StartNS, EndNS: anchor.EndNS,
			QueryStartNS: &anchor.StartNS, QueryEndNS: &anchor.EndNS, Value: &value,
		}
	}
	catalog := &RuntimeComparisonCatalog{
		framePair: &TraceFramePair{Baseline: baseline, Current: current},
		Baseline: map[string]TraceComparisonMeasurement{
			"base-main":   account("base-main", "baseline", baseline, 10536, 1_646_000),
			"base-render": account("base-render", "baseline", baseline, 10860, 1_023_000),
		},
		Current: map[string]TraceComparisonMeasurement{"current-main": account("current-main", "current", current, 11469, 586_000)},
	}
	receipt := &AnswerRuntimeComparisonReceipt{
		Baseline: &RuntimeComparisonOperand{MeasurementID: "base-render"},
		Current:  &RuntimeComparisonOperand{MeasurementID: "current-main"},
	}
	fact, err := catalog.Bind("running", "基线主线程运行时间更长。", receipt)
	if err != nil || fact.Delta == nil || *fact.Delta != -1_060_000 || fact.Baseline.ID != "base-main" {
		t.Fatalf("comparison did not use the locked main threads: %+v %v", fact, err)
	}
	receipt.Bound = fact
	delete(catalog.Baseline, "base-main")
	fact, err = catalog.Revalidate("running", "", receipt)
	if err != nil || fact.Delta != nil || fact.Baseline.Status != "unavailable" {
		t.Fatalf("missing main-thread evidence must not compare against the render thread: %+v %v", fact, err)
	}
	clipped := account("base-main", "baseline", baseline, baseline.TID, 1_646_000)
	outside := baseline.StartNS - 1
	clipped.QueryStartNS = &outside
	catalog.Baseline[clipped.ID] = clipped
	receipt.Baseline.MeasurementID = clipped.ID
	fact, err = catalog.Bind("running", "", receipt)
	if err != nil || fact.Delta != nil || fact.Baseline.Status != "unavailable" {
		t.Fatalf("an exact coordinate from a different acquisition window is not a frame receipt: %+v %v", fact, err)
	}
}

func TestRuntimeComparisonAddsUniqueFrameMeasure(t *testing.T) {
	span := func(id, source, metric string, tid, from, to int) TraceComparisonMeasurement {
		value := int64(to - from)
		return TraceComparisonMeasurement{
			ID: id, Source: source, Generation: "capture", Metric: metric,
			Caliber: "closed_sync_span", ThreadID: tid, StartLine: from, EndLine: to,
			StartNS: int64(from), EndNS: int64(to), Value: &value,
		}
	}
	bFrame := span("bf", "baseline", "Choreographer#doFrame", 1, 10, 100)
	tFrame := span("tf", "target", "Choreographer#doFrame", 2, 200, 300)
	bMeasure := span("bm", "baseline", "measure", 1, 20, 30)
	tMeasure := span("tm", "target", "measure", 2, 210, 240)
	catalog := &RuntimeComparisonCatalog{
		Baseline: map[string]TraceComparisonMeasurement{
			"bf": bFrame, "bm": bMeasure,
			"earlier": span("earlier", "baseline", "measure", 1, 3, 8),
		},
		Current: map[string]TraceComparisonMeasurement{
			"tf": tFrame, "tm": tMeasure,
			"other-thread": span("other-thread", "target", "measure", 3, 212, 250),
		},
	}
	receipt := &AnswerRuntimeComparisonReceipt{
		Baseline: &RuntimeComparisonOperand{MeasurementID: bFrame.ID},
		Current:  &RuntimeComparisonOperand{MeasurementID: tFrame.ID},
	}
	var err error
	receipt.Bound, err = catalog.Bind("frame", "", receipt)
	if err != nil {
		t.Fatal(err)
	}
	newDoc := func() *AnswerDocumentV2 {
		return &AnswerDocumentV2{Blocks: []AnswerBlock{{ID: "frame", Kind: BlockSection, RuntimeComparison: receipt}}}
	}
	doc := newDoc()
	appendFrameComparisonEvidence(doc, catalog, "zh-CN")
	appendFrameComparisonEvidence(doc, catalog, "zh-CN")
	if len(doc.Blocks) != 3 {
		t.Fatalf("want one measure and one submission evidence block, got %d blocks", len(doc.Blocks))
	}
	measure, submission := doc.Blocks[1].RuntimeComparison.Bound, doc.Blocks[2].RuntimeComparison.Bound
	if measure.Baseline.ID != "bm" || measure.Current.ID != "tm" || *measure.Delta != 20 || measure.CausalStatus != "unresolved" {
		t.Fatalf("unexpected frame measure: %+v", measure)
	}
	if doc.FrameComparisonLead != measure {
		t.Fatal("the lead must reference the exact published measure comparison")
	}
	catalog.framePair = &TraceFramePair{
		Baseline: TraceFrameAnchor{TID: bFrame.ThreadID, StartNS: bFrame.StartNS, EndNS: bFrame.EndNS},
		Current:  TraceFrameAnchor{TID: tFrame.ThreadID, StartNS: tFrame.StartNS, EndNS: tFrame.EndNS},
	}
	lockedOnly := &AnswerDocumentV2{Blocks: []AnswerBlock{{Kind: BlockSummary, Text: "基线没有同名 measure 阶段可供相减。"}}}
	appendFrameComparisonEvidence(lockedOnly, catalog, "zh-CN")
	reconcilePairedFrameReport(lockedOnly)
	if lockedOnly.FrameComparisonLead == nil || *lockedOnly.FrameComparisonLead.Delta != 20 || lockedOnly.Blocks[0].Text != "" {
		t.Fatalf("locked frame did not publish its unique phase or suppressed the measured phase: %+v", lockedOnly)
	}
	if submission.Status != "unavailable" || submission.Delta != nil {
		t.Fatalf("unexpected submission result: %+v", submission)
	}
	catalog.Current["second"] = span("second", "target", "measure", 2, 250, 260)
	doc = newDoc()
	appendFrameComparisonEvidence(doc, catalog, "zh-CN")
	if len(doc.Blocks) != 2 || doc.Blocks[1].RuntimeComparison.Bound.Status != "unavailable" || doc.FrameComparisonLead != nil {
		t.Fatal("ambiguous on-frame measure should not produce a duration comparison")
	}
}
