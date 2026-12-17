package render

import (
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestFrameIntakeReviewStaysOutOfPublishedReport(t *testing.T) {
	doc := &types.AnswerDocumentV2{HideFrameIntakeReview: true, Blocks: []types.AnswerBlock{
		{ID: "lead", Kind: types.BlockSummary, Text: "主线程等待 20 ms。\n\n预分析曾猜测旧线程。"},
		{ID: "audit", Kind: types.BlockSection, Title: "根因核验", Text: "旧线程身份没有证据。"},
		{ID: "metrics", Kind: types.BlockSection, Title: "窗口与保存口径核验", Text: "旧报告与实测相符。"},
		{ID: "cause", Kind: types.BlockSection, Title: "对端", Text: "RenderThread 运行 18 ms。"},
	}}
	got := RenderAnswerDocument(doc, "zh")
	for _, text := range []string{"预分析", "根因核验", "旧线程", "保存口径", "旧报告"} {
		if strings.Contains(got, text) {
			t.Fatalf("internal intake reached report: %s", got)
		}
	}
	for _, text := range []string{"主线程等待 20 ms", "RenderThread 运行 18 ms"} {
		if !strings.Contains(got, text) {
			t.Fatalf("supported diagnosis was lost: %s", got)
		}
	}
}
