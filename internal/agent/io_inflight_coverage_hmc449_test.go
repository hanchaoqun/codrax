package agent

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/hitraceconv"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC449MeasuredFamilyZero(t *testing.T) {
	ctx, _, stats := ioInFlightPublicContext(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, "")
	if stats == nil || stats.GroupCount != 4 || len(stats.Coverage) != 2 || stats.Coverage[1].Status != "available" {
		t.Fatal("fixture needs a complete storage index")
	}
	for _, r := range answerDocObservationLedger(ctx).Records {
		if r.Subject == "storage" && r.Predicate == "io_inflight_coverage" {
			if !strings.Contains(r.Summary, "storage available: pairs=0") || strings.Contains(strings.Join(r.RichNotes, " "), "groups=4") {
				t.Errorf("measured zero missing or borrowed block counts: %s %v", r.Summary, r.RichNotes)
			}
			return
		}
	}
	t.Fatal("known zero family lost")
}

// Bounded block projection preserves pairs from the physical file. Its
// groups cannot establish a census in a different, unavailable family.
func TestHMC449FamilyWithoutRows(t *testing.T) {
	src := os.Getenv("CODRAX_REAL_RQ_GZIP_INPUT")
	if src == "" {
		t.Skip("set CODRAX_REAL_RQ_GZIP_INPUT to the pinned reference trace")
	}
	tmp := t.TempDir()
	prepared, err := hitraceconv.PrepareGzipTraceText(t.Context(), hitraceconv.Options{
		InputPath: src, OutputPath: filepath.Join(tmp, "decoded.systrace"), RuntimeAnchor: filepath.Join(tmp, "runtime"),
	})
	if err != nil || prepared.DecodedSHA256 != "f9d1e3a77441e38eaf659272d7430f5227cb1434ef4251c2425b213d3069b572" {
		t.Fatalf("missing or changed original: %v", err)
	}
	ctx, result, stats := ioInFlightPublicWindow(t, "zh", types.RuntimeQuestionScopeBoundedFactSet, prepared.DecodedPath, 170438.570, 170438.575)
	if stats == nil || stats.GroupCount != 4 || len(stats.Coverage) != 2 || stats.Coverage[1].Status != "unavailable" {
		t.Fatal("expected four block groups and no storage measurement")
	}
	before := string(hmc218CausalProjection(t, ctx))
	ledger := answerDocObservationLedger(ctx)
	prompt := (&answerDocumentEvaluator{}).BuildInitialInstruction(ctx, nil)
	view := types.BuildAnswerSemanticViewForAgentContext(ctx)
	sel, _ := hmc364RefsFor(t, ctx, types.RuntimeIOInFlightGroupsPredicate, types.RuntimeMeasurementDistribution)
	if len(sel) != 1 || !types.BindRuntimeMeasurementReceipt(&sel[0], view.RuntimeMeasurementContract) {
		t.Fatal("missing original endpoint distribution")
	}
	for surface, text := range map[string]string{
		"query":  result.Summary,
		"table":  strings.Join(sel[0].BoundTable.Notes, " "),
		"prompt": prompt,
	} {
		if !strings.Contains(text, "窗前发起→窗内完成：WCHS×1；窗内发起→窗末或以后完成：RS×1、WCHS×1。") {
			t.Errorf("%s: crossing directions do not identify their operations", surface)
		}
		if !strings.Contains(text, "单笔完整驻留最短见明细第1行，最长见明细第2行（1=WCHS、2=FS）") {
			t.Errorf("%s: WCHS and FS full residence extrema lost their rows", surface)
		}
		if !strings.Contains(text, "在途并集分10段，最长连续0.705999991624 ms；本组空档9段。") {
			t.Errorf("%s: full-domain continuity lost or inferred from peak depth", surface)
		}
		if !strings.Contains(text, "合并峰值中仅一种操作在途") || !strings.Contains(text, "多种操作同时在途") {
			t.Errorf("%s: missing merged peak composition", surface)
		}
	}
	review := types.ProjectObservationPromptRecords(ledger.Records, &ctx.AnalysisIR.RequestModel, nil, types.SemanticReviewObservationPromptProjectionOptions(types.ObservationPromptRecordLimit))
	for _, r := range ledger.Records {
		if r.Predicate != "io_inflight_coverage" || r.Subject != "storage" {
			continue
		}
		var short string
		for _, view := range review {
			if view.ID == r.ID {
				short = view.Summary
			}
		}
		line := ioInFlightPublicAllPromptRows(prompt, r.ID)
		for surface, text := range map[string]string{"query": result.Summary, "observation": r.Summary, "review": short, "final": line} {
			if !strings.Contains(text, "storage unavailable: 仅诊断，非实测") || strings.Contains(text, "storage unavailable: pairs=0") {
				t.Errorf("%s: missing distinction between unavailable and measured zero (bytes=%d, review=%d/%d): %.350s", surface, len(text), len(review), len(ledger.Records), text)
			}
		}
		if !strings.Contains(line, "value=`unavailable`") || strings.Contains(line, "unavailablestatus") ||
			strings.Contains(line, "groups=4") || !strings.Contains(line, "pairing_topology_incomplete") {
			t.Errorf("storage inherited query counts or lost status/reasons: %s", line)
		}
		// The same request can ask for issue-to-complete residence. Keep
		// the pairing limitation visible, not a new issuer wait claim.
		rm := ctx.AnalysisIR.RequestModel
		rm.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{
			Scope:        types.RuntimeQuestionScopeBoundedFactSet,
			FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactIOLatency, types.RuntimeQuestionFactCountOrDuration},
		}
		residence := types.ProjectObservationPromptRecords(ledger.Records, &rm, nil, types.SemanticReviewObservationPromptProjectionOptions(types.ObservationPromptRecordLimit))
		if !slices.ContainsFunc(residence, func(row types.ObservationPromptRecord) bool {
			return row.ID == r.ID && strings.Contains(row.Summary, "仅诊断，非实测")
		}) {
			t.Error("missing storage limitation in bounded IO residence review")
		}
		if before != string(hmc218CausalProjection(t, ctx)) {
			t.Fatal("diagnostic projection changed causal facts")
		}
		return
	}
	t.Fatal("no coverage record for unavailable family")
}
