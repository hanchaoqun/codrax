package tool

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The own-work × D overlap on two complete original captures no evaluation
// case reads (opt-in; skipped without the variable, failing when the file is
// not the pinned original), through the public trace_query entry, on the
// engine row, the projection and the reader face in both languages.
//
// Expected figures are the standalone raw oracle's (the thread's own B/E
// class-verification markers and its sched_switch D intervals in the ftrace
// text, never this engine): the D time inside the class verifications is
// 3.437 ms on Honeybird device-reboot cold start 5 (TID 10566, 3.372 ms with no
// reported caller + 0.065 ms in fusion_page_load) and 6.534 ms on Yuanbao
// device-reboot cold start 2 (TID 10500, all with no reported caller). The
// reader face states each pair once with that total, on both rows and on the
// ∩ line, never a part.
type hmc378WholeDIOWindow struct {
	name, env, sha256 string
	size              int64
	tid               int
	start, end        float64
	oracle            float64
	parts             []float64
}

var hmc378WholeDIOWindows = []hmc378WholeDIOWindow{
	{"honeybird_reboot5_10566", "CODRAX_HMC377_HONEYBIRD_REBOOT", "54405241db707b901057b41a5c94e69a3fc233425fdf7a1f745e43585cf248d4", 124269104,
		10566, 162.372184, 163.616645, 3.437, []float64{3.372, 0.065}},
	{"yuanbao_reboot2_10500", "CODRAX_HMC377_YUANBAO_REBOOT2", "6bdca58a1a7cefd4d33c0d9cc0f9e5b7a7591b15c69644714c31d5f78a466b2c", 78415317,
		10500, 158.534971, 159.728532, 6.534, nil},
}

func TestHMC378WholeOriginalOwnWorkDOverlapOnTheReaderFace(t *testing.T) {
	for _, w := range hmc378WholeDIOWindows {
		t.Run(w.name, func(t *testing.T) {
			path := hmc376Original(t, w.env, w.sha256, w.size)
			d := hmc377DeliverWindow(t, path, w.tid, w.start, w.end)
			if d.rank == nil {
				t.Fatal("no ranking was published")
			}
			// Engine: the own-work row's D entries add up to the oracle, and
			// each D seat states its part back.
			own := hmc377OwnRow(d.rank, w.tid, "class_verification")
			if own == nil {
				t.Fatalf("the own class verification is not a ranked cause:\n%s", hmc376Board(d.rank))
			}
			sum := 0.0
			for _, entry := range own.CrossDirectionOverlaps {
				if entry.Direction != "io_dependency" {
					continue
				}
				sum += entry.OverlapMs
				var seat *tracequery.RootCauseRankItem
				for i := range d.rank.Items {
					item := &d.rank.Items[i]
					if item.Thread.PID == w.tid && item.LineStart == entry.LineStart && item.LineEnd == entry.LineEnd && item.Type == "d_state_or_io_wait" {
						seat = item
					}
				}
				back := 0.0
				if seat != nil {
					for _, o := range hmc378OverlapToward(seat, own) {
						back += o.OverlapMs
					}
				}
				if seat == nil || math.Abs(back-entry.OverlapMs) > 0.0005 {
					t.Errorf("the D seat at lines %d..%d states its %.3f ms back (got %.3f)", entry.LineStart, entry.LineEnd, entry.OverlapMs, back)
				}
			}
			if math.Abs(sum-w.oracle) > 0.0005 {
				t.Errorf("engine: the own-work row declares %.3f ms of D inside its members, oracle %.3f: %+v", sum, w.oracle, own.CrossDirectionOverlaps)
			}

			// Projection: the own-work seat and the merged D row state the
			// oracle toward each other.
			bus := newBusForMutationTest()
			bus.ToolResults = d.results
			set := types.CompileTraceCausalProjectionSet(types.CompileObservationLedger(types.ObservationLedgerInputFromBusContext(bus, types.ObservationExtractLedgerEvidenceLimit)))
			if len(set.Projections) != 1 {
				t.Fatalf("one projection expected, got %d", len(set.Projections))
			}
			suffix := fmt.Sprintf("-%d", w.tid)
			var work, merged *types.TraceCausalProjectionNode
			for i := range set.Projections[0].RankedSeats {
				node := &set.Projections[0].RankedSeats[i]
				if !strings.HasSuffix(node.Subject, suffix) {
					continue
				}
				switch {
				case node.Object == "class_verification":
					work = node
				case node.Object == "d_state_or_io_wait" && node.MergedCount > 1:
					merged = node
				}
			}
			if work == nil || merged == nil {
				t.Fatalf("premise: the own-work seat and a merged D seat on the rank board")
			}
			toward := func(from, to *types.TraceCausalProjectionNode) float64 {
				total := 0.0
				for _, entry := range from.CrossDirectionOverlaps {
					if entry.LineStart == to.LineStart && entry.LineEnd == to.LineEnd && entry.Direction == to.FixDirection {
						total += entry.OverlapMS
					}
				}
				return total
			}
			if a, b := toward(work, merged), toward(merged, work); math.Abs(a-w.oracle) > 0.0005 || math.Abs(b-w.oracle) > 0.0005 {
				t.Errorf("projection: own-work → merged D %.3f ms, merged D → own-work %.3f ms, oracle %.3f", a, b, w.oracle)
			}

			// Reader face: both rows' mutual sentences and the ∩ line state
			// the oracle; no part is stated as the pair.
			figure := regexp.QuoteMeta(fmt.Sprintf("%.3fms", w.oracle))
			tag := `\[E[0-9]+(\(\+[0-9]+\))?\]`
			faces := map[string][]*regexp.Regexp{
				"zh": {
					regexp.MustCompile(`与` + tag + `\(修向 IO/内核/依赖\)同段重叠 ` + figure),
					regexp.MustCompile(`与` + tag + `\(修向 自身工作量\)同段重叠 ` + figure),
					regexp.MustCompile(`· ∩ 重叠对 +` + tag + `∩` + tag + ` ` + figure + ` · `),
				},
				"en": {
					regexp.MustCompile(`IO / kernel / dependency\) by ` + figure),
					regexp.MustCompile(`overlaps ` + tag + ` \(fix-direction own workload\) by ` + figure),
					regexp.MustCompile(`· ∩ overlap +` + tag + `∩` + tag + ` ` + figure + ` · `),
				},
			}
			for language, face := range map[string]string{"zh": d.zh, "en": d.en} {
				joined := hmc377Joined(face)
				for _, re := range faces[language] {
					if !re.MatchString(joined) && !re.MatchString(face) {
						t.Errorf("%s reader face: %s missing", language, re)
					}
				}
				for _, part := range w.parts {
					for _, stated := range []string{fmt.Sprintf("同段重叠 %.3fms", part), fmt.Sprintf("by %.3fms", part), fmt.Sprintf("] %.3fms ·", part)} {
						if strings.Contains(joined, stated) {
							t.Errorf("%s reader face states a part of the pair as a pair: %q", language, stated)
						}
					}
				}
			}
			if !strings.Contains(d.zh, "同一时间段若同时属于不同修复方向，行内会相互标出重叠量且收益不能相加") {
				t.Errorf("the legend sentence explains the mutual sentences")
			}
		})
	}
}
