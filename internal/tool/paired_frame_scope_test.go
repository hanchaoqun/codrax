package tool

import (
	"github.com/hanchaoqun/codrax/internal/types"
	"strings"
	"testing"
)

func TestPairedFramePeerScopes(t *testing.T) {
	w := types.TracePhaseWait{Phase: "input", Object: "Service", Wait: types.ObservationSpan{StartTs: 1, EndTs: 1.03, LineStart: 20}, WakerLocks: []types.TraceWakerLock{{Site: "held", Span: types.ObservationSpan{StartTs: 1.01, EndTs: 1.02, LineStart: 24, LineEnd: 25}}}}
	e := &types.TraceFrameComparisonEvidence{CurrentJoint: &types.TraceFrameJointAnalysis{PhaseWaits: []types.TracePhaseWait{w}}}
	for _, bad := range []string{"[[peer:baseline:20:24]]", "[[peer:target:30:24]]", "[[peer:target:20:35]]"} {
		doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Kind: types.BlockSection, Text: bad}}}
		if bindFramePeerReferences(doc, e) == nil {
			t.Fatal(bad)
		}
	}
	doc := &types.AnswerDocumentV2{Blocks: []types.AnswerBlock{{Kind: types.BlockSection, Text: "[[peer:target:20:24]]"}}}
	if err := bindFramePeerReferences(doc, e); err != nil || !strings.Contains(doc.Blocks[0].Text, "input）Service") || !strings.Contains(doc.Blocks[0].Text, "10.000 ms") {
		t.Fatalf("%v %+v", err, doc)
	}
}
func TestPairedFrameOverviewGroupsExactWindows(t *testing.T) {
	p := types.TraceCausalProjection{ArtifactPath: "a.ftrace", ArtifactLabel: "a", WindowStartTs: 1, WindowEndTs: 2, QuerySourceRef: &types.ObservationSourceRef{QueryTargetPID: 3}}
	q := p
	q.QuerySourceRef = &types.ObservationSourceRef{QueryTargetPID: 4}
	r := p
	r.WindowStartTs += .000001
	s := p
	s.ArtifactPath = "b.ftrace"
	s.ArtifactLabel = "b"
	b := runtimeTraceProjCompareOverviewBlock([]types.TraceCausalProjection{p, p, q, r, s}, types.ObservationLedger{}, "zh", true, runtimeTraceProjUserFocus{})
	if b == nil || len(b.Items) != 4 {
		t.Fatalf("distinct source, thread and exact windows must survive: %+v", b)
	}
}

func TestPairedFrameSignedTotal(t *testing.T) {
	delta := int64(-4234000)
	e := &types.TraceFrameComparisonEvidence{Window: &types.TraceComparisonFact{Delta: &delta}, Pair: types.TraceFramePair{Current: types.TraceFrameAnchor{ID: 8}, Baseline: types.TraceFrameAnchor{ID: 9}}}
	for _, text := range []string{"目标帧 8 比基线帧 9 快 4.23 ms", "目标帧比基线帧的绘制慢 8 ms", "目标帧布局变长，原因仍需核对。"} {
		if err := validateFrameTotalClaim(text, e); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"目标帧 9 比基线帧 8 快 4.234 ms", "目标帧 8 比基线帧 9 慢 4.234 ms", "目标帧比基线帧快 9 毫秒"} {
		if validateFrameTotalClaim(text, e) == nil {
			t.Fatal(text)
		}
	}
}
