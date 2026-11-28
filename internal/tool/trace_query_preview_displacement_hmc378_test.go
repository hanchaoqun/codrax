package tool

// trace_query_preview_displacement_hmc378_test.go — HMC378 L8 (R-378-8 ④):
// the own-work pair entries lengthen rank preview rows of the root_cause_rank
// summary, and on two real windows that moved one state_drilldown line from the
// end of the bounded preview's head behind its truncation marker. The preview
// budget stays as it is; what must hold is that the displaced line is counted,
// never silent: the marker states the exact number of bytes between the head
// and the tail, the displaced line lies inside those bytes, and the stored
// summary the marker points at carries it.

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC378PreviewLineDisplacedByLongerRowsIsCountedBehindTheMarker(t *testing.T) {
	const drill = "- state_drilldown drill_rank=4 thread=worker-7 state=d_sleep impact=12.500ms total=12.500ms total_scope=single_state source=top_d_state\n"
	row := func(entries string) string {
		return "- root_cause_rank_preview_row board_order=1 rank=1 type=class_verification effective_impact=92.026ms cross_direction_overlaps=" + entries + "\n"
	}
	const before = "79.961@103025..208327@frequency_thermal@self_running_intervals"
	const after = before + ",9.830@103351..207931@io_dependency@dio_segment_intervals,0.072@103351..207931@io_dependency@single_segment_identity"
	body := func(n int) string {
		var b strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&b, "- body_line index=%06d value=%06d\n", i, i*7)
		}
		return b.String()
	}
	// The drill line is the last whole line of the head before the row grows:
	// head budget minus the row, the drill line and a pad line of exact size.
	header := "# Trace Query: root_cause_rank\n" + row(before)
	const section = "## State drilldown\n"
	line := len(body(1))
	room := previewHeadBytes - len(header) - len(section) - len(drill)
	fill := room / line
	pad := room - fill*line - 1 // the pad line's own newline
	if pad < 1 {
		fill--
		pad += line
	}
	prefix := header + body(fill) + strings.Repeat("p", pad) + "\n" + section
	if len(prefix)+len(drill) != previewHeadBytes {
		t.Fatalf("fixture precondition: the drill line ends exactly at the head budget (%d of %d B)", len(prefix)+len(drill), previewHeadBytes)
	}
	tail := body(3 * (MaxInlineBytes + previewTailBytes) / line)
	summaryBefore := prefix + drill + tail
	summaryAfter := strings.Replace(summaryBefore, row(before), row(after), 1)

	marker := regexp.MustCompile(`\n…\[truncated (\d+) bytes\. Full content at (\S+) — `)
	ctx := &types.BusContext{WorkDir: t.TempDir()}
	previewBefore, _ := StoreBlob(ctx, "trace_query", summaryBefore)
	previewAfter, ref := StoreBlob(ctx, "trace_query", summaryAfter)
	at := marker.FindStringSubmatchIndex(previewAfter)
	if at == nil || ref == "" {
		t.Fatalf("both summaries are previewed with a stored full content:\n%.400s", previewAfter)
	}
	headBefore := previewBefore[:strings.Index(previewBefore, "\n…[truncated ")]
	if !strings.HasSuffix(headBefore, drill) {
		t.Fatalf("fixture precondition: the drill line ends the head before the row grows")
	}
	head := previewAfter[:at[0]]
	if strings.Contains(head, drill) {
		t.Fatalf("fixture precondition: the longer row moves the drill line out of the head")
	}
	counted, err := strconv.Atoi(previewAfter[at[2]:at[3]])
	if err != nil {
		t.Fatal(err)
	}
	// The tail is what follows the marker's closing line.
	rest := previewAfter[at[1]:]
	tailShown := rest[strings.Index(rest, "]…\n")+len("]…\n"):]
	if !strings.HasPrefix(summaryAfter, head) || !strings.HasSuffix(summaryAfter, tailShown) {
		t.Fatalf("the preview is a head and a tail of the summary")
	}
	if counted != len(summaryAfter)-len(head)-len(tailShown) {
		t.Fatalf("the marker counts exactly the bytes it does not show: %d against %d", counted, len(summaryAfter)-len(head)-len(tailShown))
	}
	if pos := strings.Index(summaryAfter, drill); pos < len(head) || pos+len(drill) > len(summaryAfter)-len(tailShown) {
		t.Fatalf("the displaced line lies inside the counted bytes (at %d, head %d B, tail %d B)", pos, len(head), len(tailShown))
	}
	if full, err := os.ReadFile(ref); err != nil || string(full) != summaryAfter {
		t.Fatalf("the stored summary the marker points at is the whole summary (err=%v)", err)
	}
	if previewAfter[at[4]:at[5]] != ref {
		t.Fatalf("the marker points at the stored summary: %q against %q", previewAfter[at[4]:at[5]], ref)
	}
	// The budget is the same: the head is never longer than before.
	if len(head) > previewHeadBytes || len(head) >= len(headBefore) {
		t.Fatalf("the head budget does not grow with the row (%d B after, budget %d B)", len(head), previewHeadBytes)
	}
}
