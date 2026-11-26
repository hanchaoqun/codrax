package preview

import (
	"strings"
	"testing"
)

// The table of recorded waits is the sibling of the optimization table: the
// preview gives each its own wrapper of the same presentation, in either
// language, and wraps no other chapter that merely mentions a wait.
func TestRenderMarkdownHTMLWrapsTheTableOfRecordedWaitsLikeItsSibling(t *testing.T) {
	for _, c := range []struct {
		label, markdown string
		wrappers        int
	}{
		{"zh, both tables", "# 报告\n\n## 确定性优化点\n\n导语一。\n\n| 优化点 | 耗时 |\n|---|---|\n| VerifyClass | 4.6ms |\n\n## 已记录的等待\n\n导语二。\n\n| 已记录的等待 | 耗时 |\n|---|---|\n| GC: Wait For Completion Alloc | 9.1ms |\n\n## 其他章节\n\n正文。\n", 2},
		{"zh, only recorded waits, one capture named", "# 报告\n\n## 已记录的等待 — trace-a\n\n导语。\n\n| 已记录的等待 | 耗时 |\n|---|---|\n| GC: Wait For Completion Alloc | 9.1ms |\n", 1},
		{"en, both tables", "# Report\n\n## Deterministic Optimization Points\n\nIntro one.\n\n| Optimization point | Cost |\n|---|---|\n| VerifyClass | 4.6ms |\n\n## Recorded Waits\n\nIntro two.\n\n| Recorded wait | Cost |\n|---|---|\n| GC: Wait For Completion Alloc | 9.1ms |\n", 2},
		{"a chapter that only mentions a wait", "# 报告\n\n## 已记录的等待与其他观察\n\n正文。\n\n## Recorded waits and other notes\n\nBody.\n", 0},
	} {
		got, err := RenderMarkdownHTML([]byte(c.markdown))
		if err != nil {
			t.Fatalf("%s: %v", c.label, err)
		}
		if n := strings.Count(got, `<section class="trace-action-optimization">`); n != c.wrappers {
			t.Errorf("%s: %d wrappers, want %d:\n%s", c.label, n, c.wrappers, got)
		}
		if !strings.Contains(c.markdown, "GC: Wait For Completion Alloc") {
			continue
		}
		at := strings.LastIndex(got, `<section class="trace-action-optimization">`)
		if at < 0 || !strings.Contains(got[at:], "GC: Wait For Completion Alloc") {
			t.Errorf("%s: the last wrapper does not hold the table of recorded waits:\n%s", c.label, got)
		}
	}
}
