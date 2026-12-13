package preview

import (
	"strings"
	"testing"
)

func TestFrameStandaloneReportTitles(t *testing.T) {
	source := []byte("# 帧对比\n\n| 线程 | 等待 |\n| --- | --- |\n| 主线程 | 3 ms |\n")
	page, err := PrepareStandaloneMarkdownHTML(source)
	if err != nil {
		t.Fatal(err)
	}
	first, second := page("archive.md"), page("reader.html")
	if !strings.Contains(first, "archive.md") || !strings.Contains(second, "<table") ||
		strings.ReplaceAll(first, "archive.md", "reader.html") != second || page("archive.md") != first {
		t.Fatal("report bodies differ or title escaped its delivery")
	}
}
