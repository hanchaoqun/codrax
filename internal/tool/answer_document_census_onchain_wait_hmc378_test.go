package tool

import (
	"regexp"
	"strings"
	"testing"
)

// The overview counts the seatless semantic rows the ◎ board leaves out on one
// row per channel and stance: recorded waits apart from executed work. On the
// chain channel too: an on-chain classified marker that records a wait and
// holds no seat is counted on its own ⛓ row, and the row of executed work
// counts and prices only the work.
func TestHMC378OverviewCountsAnOnChainSeatlessRecordedWaitOnItsOwnRow(t *testing.T) {
	projection := elimBoardProjection()
	wait := elimSemanticSeatlessNode("E-wait", "HeapTaskDaemon-41", "gc_pause", "on_chain", 3.000, 430)
	wait.SpanName = hmc378WaitMarker
	work := elimSemanticSeatlessNode("E-work", "HeapTaskDaemon-42", "gc_pause", "on_chain", 1.500, 440)
	work.SpanName = hmc378WorkMarker
	projection.SemanticSpans = append(projection.SemanticSpans, wait, work)
	for _, face := range []struct {
		zh         bool
		wait, work *regexp.Regexp
		label      string
	}{
		{true,
			regexp.MustCompile(`(?m)^· 已记录的等待 +⛓ 1 行\(GC暂停1,最大 3\.000ms \[E\d+\]\)见主树语义行$`),
			regexp.MustCompile(`(?m)^· 语义优化 +⛓ 1 行\(GC暂停1,最大 1\.500ms \[E\d+\]\)见主树语义行$`), "zh"},
		{false,
			regexp.MustCompile(`(?m)^· recorded waits +⛓ 1 row\(s\) \(GC pause 1; largest 3\.000ms \[E\d+\]\) — see the semantic rows$`),
			regexp.MustCompile(`(?m)^· semantic leads +⛓ 1 row\(s\) \(GC pause 1; largest 1\.500ms \[E\d+\]\) — see the semantic rows$`), "en"},
	} {
		_, fence := elimRenderOverview(t, projection, face.zh)
		census := strings.Join(regexp.MustCompile(`(?m)^· .*⛓.*$`).FindAllString(fence, -1), "\n")
		if !face.wait.MatchString(fence) {
			t.Errorf("%s: the on-chain seatless recorded wait must be counted on its own ⛓ row; got\n%s", face.label, census)
		}
		if !face.work.MatchString(fence) {
			t.Errorf("%s: the ⛓ row of executed work counts one row and prices it at its own 1.500ms; got\n%s", face.label, census)
		}
	}
}
