package render

import (
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Saved frame intake is a machine-to-machine exchange. Keep the factual
// diagnosis and omit the model's audit of that exchange from the answer.
func publicFrameAnswerBlock(block types.AnswerBlock) (types.AnswerBlock, bool) {
	internal := func(s string) bool {
		s = strings.ToLower(s)
		for _, label := range []string{"预分析", "预判根因", "保存根因", "保存结论", "保存口径", "保存记录", "保存的 scheduler", "根因核验", "根因复核", "内部交接", "preanalysis", "pre-analysis", "saved findings", "saved root cause", "saved record"} {
			if strings.Contains(s, label) {
				return true
			}
		}
		return false
	}
	if internal(block.Title) || slices.ContainsFunc(block.Columns, internal) {
		return block, false
	}
	originalText, originalItems := block.Text, len(block.Items)
	paragraphs := strings.Split(block.Text, "\n\n")
	skipping := false
	for i, paragraph := range paragraphs {
		if strings.HasPrefix(strings.TrimSpace(paragraph), "#") {
			skipping = internal(paragraph)
		}
		if skipping || internal(paragraph) {
			paragraphs[i] = ""
		}
	}
	block.Text = strings.Join(slices.DeleteFunc(paragraphs, func(s string) bool { return s == "" }), "\n\n")
	block.Items = slices.DeleteFunc(slices.Clone(block.Items), func(item types.AnswerBlockItem) bool {
		return internal(item.Label) || internal(item.Text) || slices.ContainsFunc(item.Cells, internal)
	})
	if block.Text == originalText && len(block.Items) == originalItems {
		return block, true
	}
	return block, block.Text != "" || len(block.Items) != 0 || block.Diagram != nil ||
		block.RuntimeMeasurement != nil || block.RuntimeComparison != nil || block.RuntimeWorkRelation != nil
}
