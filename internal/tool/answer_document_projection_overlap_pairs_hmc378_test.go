package tool

// answer_document_projection_overlap_pairs_hmc378_test.go — HMC378 L8
// (RE-B6(a), R-378-8 ③): the reader face's cross-direction mutual sentences
// state one figure per row pair (the pair total the model's relation roster
// reads too) and count the entries the presentation fold left unlisted.

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func hmc378OverlapFence(t *testing.T, projection types.TraceCausalProjection, zh bool) (*runtimeTraceProjTreeModel, string) {
	t.Helper()
	model := buildRuntimeTraceProjTreeModel(projection, newRuntimeTraceCausalProjectionEvidenceIndex(), zh)
	return &model, rspaFenceJoined(runtimeTraceProjTreeFence(model, zh))
}

func hmc378OverlapTags(t *testing.T, model *runtimeTraceProjTreeModel) (run, fam string) {
	t.Helper()
	runRow := xlane2FindRowByEvidenceID(model, "axv2-running")
	famRow := xlane2FindRowByEvidenceID(model, "axv2-sem-fam")
	if runRow == nil || famRow == nil || strings.TrimSpace(runRow.EvidenceTag) == "" || strings.TrimSpace(famRow.EvidenceTag) == "" {
		t.Fatal("fixture drifted: both seats render with tags")
	}
	return strings.TrimSpace(runRow.EvidenceTag), strings.TrimSpace(famRow.EvidenceTag)
}

// Entries of different support bases toward one partner are parts of one
// pair: the reader states their total once, on both rows and in the ◎
// overview, never the parts.
func TestHMC378MutualSentenceStatesThePairTotal(t *testing.T) {
	projection := axiomv2CrossDirectionProjection()
	projection.OnChainCauses = append([]types.TraceCausalProjectionNode(nil), projection.OnChainCauses...)
	running := &projection.OnChainCauses[0]
	running.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		{OverlapMS: 9.000, LineStart: 40424, LineEnd: 40925, Direction: "self_workload", Basis: "semantic_member_intervals"},
		{OverlapMS: 0.586, LineStart: 40424, LineEnd: 40925, Direction: "self_workload", Basis: "single_segment_identity"},
	}
	for _, zh := range []bool{true, false} {
		model, fence := hmc378OverlapFence(t, projection, zh)
		runTag, famTag := hmc378OverlapTags(t, model)
		total := "同段重叠 9.586ms"
		parts := []string{"同段重叠 9.000ms", "同段重叠 0.586ms", "∩[" + famTag + "] 9.000ms"}
		if !zh {
			total = "by 9.586ms"
			parts = []string{"by 9.000ms", "by 0.586ms"}
		}
		if n := strings.Count(fence, total); n < 2 {
			t.Fatalf("zh=%v: both rows state the pair total %q (got %d):\n%s", zh, total, n, fence)
		}
		for _, part := range parts {
			if strings.Contains(fence, part) {
				t.Fatalf("zh=%v: a part of the pair is stated as a pair %q:\n%s", zh, part, fence)
			}
		}
		if zh {
			_, overview := elimRenderOverview(t, projection, true)
			if !strings.Contains(overview, "["+famTag+"]∩["+runTag+"] 9.586ms") && !strings.Contains(overview, "["+runTag+"]∩["+famTag+"] 9.586ms") {
				t.Fatalf("the ◎ pair line states the total:\n%s", overview)
			}
			if strings.Contains(overview, " 9.000ms ·") || strings.Contains(overview, " 0.586ms ·") {
				t.Fatalf("the ◎ pair line never states a part:\n%s", overview)
			}
		}
	}
	// Two sides that disagree keep the per-entry reading (no invented total).
	projection.SemanticSpans = append([]types.TraceCausalProjectionNode(nil), projection.SemanticSpans...)
	projection.SemanticSpans[0].CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		{OverlapMS: 9.000, LineStart: 26424, LineEnd: 61077, Direction: "frequency_thermal", Basis: "self_running_intervals"},
	}
	_, fence := hmc378OverlapFence(t, projection, true)
	if strings.Contains(fence, "同段重叠 9.586ms") || !strings.Contains(fence, "同段重叠 9.000ms") {
		t.Fatalf("a pair whose sides disagree is read per entry:\n%s", fence)
	}
}

// The entries the presentation fold left unlisted are counted on the row.
func TestHMC378OmittedOverlapsAreCountedOnTheReaderFace(t *testing.T) {
	for _, tc := range []struct {
		omitted int
		zh, en  string
	}{
		{2, "另有 2 项跨修复方向同段重叠未列出", "2 more cross-direction overlaps of this row are not listed"},
		{1, "另有 1 项跨修复方向同段重叠未列出", "1 more cross-direction overlap of this row is not listed"},
	} {
		projection := axiomv2CrossDirectionProjection()
		projection.SemanticSpans = append([]types.TraceCausalProjectionNode(nil), projection.SemanticSpans...)
		projection.SemanticSpans[0].CrossDirectionOverlapsOmitted = tc.omitted
		_, zh := hmc378OverlapFence(t, projection, true)
		_, en := hmc378OverlapFence(t, projection, false)
		if strings.Count(zh, tc.zh) != 1 || strings.Count(en, tc.en) != 1 {
			t.Fatalf("omitted=%d: counted once on the row\nzh:\n%s\nen:\n%s", tc.omitted, zh, en)
		}
	}
	_, plain := hmc378OverlapFence(t, axiomv2CrossDirectionProjection(), true)
	if strings.Contains(plain, "未列出") && strings.Contains(plain, "跨修复方向同段重叠") {
		t.Fatalf("nothing omitted, nothing said:\n%s", plain)
	}
}

// R9 (L8 review, R-378-9 item 4): a row pair stated through two parts of
// different bases is ONE sentence on each row: the fence carries the pair
// total exactly twice (once per row), and the row one chip per partner.
func TestHMC378PairTotalIsOneSentencePerRow(t *testing.T) {
	projection := axiomv2CrossDirectionProjection()
	projection.OnChainCauses = append([]types.TraceCausalProjectionNode(nil), projection.OnChainCauses...)
	running := &projection.OnChainCauses[0]
	running.CrossDirectionOverlaps = []types.TraceCausalProjectionCrossDirectionOverlap{
		{OverlapMS: 9.000, LineStart: 40424, LineEnd: 40925, Direction: "self_workload", Basis: "semantic_member_intervals"},
		{OverlapMS: 0.586, LineStart: 40424, LineEnd: 40925, Direction: "self_workload", Basis: "single_segment_identity"},
	}
	for _, zh := range []bool{true, false} {
		model, fence := hmc378OverlapFence(t, projection, zh)
		_, famTag := hmc378OverlapTags(t, model)
		total := "同段重叠 9.586ms"
		chip := "·∩[" + famTag + "]"
		if !zh {
			total = "by 9.586ms"
		}
		if n := strings.Count(fence, total); n != 2 {
			t.Fatalf("zh=%v: one sentence per row (want 2, got %d):\n%s", zh, n, fence)
		}
		if zh && strings.Count(fence, chip) > 1 {
			t.Fatalf("one chip per partner on the row (got %d):\n%s", strings.Count(fence, chip), fence)
		}
	}
}
