package tool

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// RE-B6(a) (HMC378, R-378-3 ④): every instant an own-work row shares with a
// D/IO cause-partition seat of the same thread is declared by a typed
// non-additive relation, on the engine's pair table, on the projection and on
// both delivered faces. No value moves.
//
// Real shape: Douyin device-reboot cold start 5, TID 11105 — 126 class
// verifications (92.026 ms) contain 9.902 ms of D, and the board declared
// 0.072 ms of it. Two causes: the cause-unproven remainder seat's segment list
// passed the 32-segment cap and latched incomplete, and a partition seat whose
// list was complete had no arm in the direction-support resolver.
//
// The synthetic capture below has both shapes. app-100 verifies three classes
// (A, B, C: 80 ms each). Inside them it waits in D 40 times for 0.4 ms with no
// blocked reason (one cause-unproven slice of more than 32 segments) and once
// per class for 1 ms with the blocked-reason caller alpha_wait (a complete
// slice). Outside the classes it waits three more times without a reason and
// twice more on alpha_wait. worker-200 ends the thread's last sleep, so the
// thread is on its own chain.
//
// Fixture arithmetic: the remainder seat is 40 × 0.4 + 3 × 1 = 19 ms, 16 ms of
// it inside the classes; the alpha seat is 3 + 2 = 5 ms, 3 ms inside.
//
// The "fold" variant adds two more named callers (beta_wait, gamma_wait: one
// 1 ms wait inside a class and one outside each) and one single 0.6 ms wait on
// delta_wait inside class C, so the thread's D seats merge into one ×N row on
// the projection, and one of its members is the single-segment shape that
// already paired before (basis single_segment_identity).

const (
	hmc378OwnWorkDIOStart = 10.000
	hmc378OwnWorkDIOEnd   = 10.400
)

func hmc378OwnWorkDIOTrace(variant string) string {
	type event struct {
		ts   float64
		line string
	}
	var events []event
	add := func(ts float64, format string, args ...any) {
		events = append(events, event{ts, fmt.Sprintf(format, args...) + "\n"})
	}
	sw := func(ts float64, prevComm string, prevPID int, prevState, nextComm string, nextPID int) {
		add(ts, " %s-%d (%d) [001] .... %.6f: sched_switch: prev_comm=%s prev_pid=%d prev_prio=120 prev_state=%s ==> next_comm=%s next_pid=%d next_prio=120",
			prevComm, prevPID, prevPID, ts, prevComm, prevPID, prevState, nextComm, nextPID)
	}
	dWait := func(start, ms float64, caller string) {
		end := start + ms/1000
		sw(start, "app", 100, "D", "idle/1", 0)
		if caller != "" {
			add(end, " kworker-400 (400) [000] .... %.6f: sched_blocked_reason: pid=100 iowait=0 caller=%s", end, caller)
		}
		add(end, " kworker-400 (400) [000] .... %.6f: sched_wakeup: comm=app pid=100 prio=120 target_cpu=001", end)
		sw(end+0.00001, "idle/1", 0, "R", "app", 100)
	}
	sw(10.000, "idle/1", 0, "R", "app", 100)
	classes := []struct {
		start float64
		name  string
	}{{10.010, "A"}, {10.110, "B"}, {10.210, "C"}}
	remainderInside := []int{14, 13, 13}
	for i, class := range classes {
		add(class.start, " app-100 (100) [001] .... %.6f: tracing_mark_write: B|100|VerifyClass com.example.%s", class.start, class.name)
		add(class.start+0.080, " app-100 (100) [001] .... %.6f: tracing_mark_write: E|100", class.start+0.080)
		at := class.start + 0.001
		for n := 0; n < remainderInside[i]; n++ {
			dWait(at, 0.4, "")
			at += 0.002
		}
		dWait(class.start+0.050, 1.0, "alpha_wait+0x10/0x20[sysmgr.elf]")
		if variant == "fold" {
			switch class.name {
			case "A":
				dWait(class.start+0.060, 1.0, "beta_wait+0x10/0x20[sysmgr.elf]")
			case "B":
				dWait(class.start+0.060, 1.0, "gamma_wait+0x10/0x20[sysmgr.elf]")
			case "C":
				dWait(class.start+0.060, 0.6, "delta_wait+0x10/0x20[sysmgr.elf]")
			}
		}
	}
	for _, at := range []float64{10.095, 10.195, 10.295} {
		dWait(at, 1.0, "")
	}
	dWait(10.300, 1.0, "alpha_wait+0x10/0x20[sysmgr.elf]")
	dWait(10.310, 1.0, "alpha_wait+0x10/0x20[sysmgr.elf]")
	if variant == "fold" {
		dWait(10.320, 1.0, "beta_wait+0x10/0x20[sysmgr.elf]")
		dWait(10.330, 1.0, "gamma_wait+0x10/0x20[sysmgr.elf]")
	}
	sw(10.350, "app", 100, "S", "idle/1", 0)
	add(10.3799, " idle/2-0 (0) [002] .... 10.379900: sched_switch: prev_comm=idle/2 prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=worker next_pid=200 next_prio=120")
	add(10.3800, " worker-200 (200) [002] .... 10.380000: sched_wakeup: comm=app pid=100 prio=120 target_cpu=001")
	add(10.3801, " worker-200 (200) [002] .... 10.380100: sched_switch: prev_comm=worker prev_pid=200 prev_prio=120 prev_state=S ==> next_comm=idle/2 next_pid=0 next_prio=120")
	sw(10.38001, "idle/1", 0, "R", "app", 100)
	sw(10.399, "app", 100, "S", "idle/1", 0)
	sort.SliceStable(events, func(i, j int) bool { return events[i].ts < events[j].ts })
	var b strings.Builder
	for _, e := range events {
		b.WriteString(e.line)
	}
	return b.String()
}

// hmc378OwnWorkDIODelivery runs the public trace_query entry on the synthetic
// capture and compiles the projection the delivered faces read.
type hmc378OwnWorkDIODelivery struct {
	hmc377UnwalkedDelivery
	projection types.TraceCausalProjection
}

func hmc378DeliverOwnWorkDIO(t *testing.T, variant string) hmc378OwnWorkDIODelivery {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hmc378_own_work_dio_"+variant+".systrace")
	if err := os.WriteFile(path, []byte(hmc378OwnWorkDIOTrace(variant)), 0o644); err != nil {
		t.Fatal(err)
	}
	d := hmc377DeliverWindow(t, path, 100, hmc378OwnWorkDIOStart, hmc378OwnWorkDIOEnd)
	if d.rank == nil {
		t.Fatal("no native ranking")
	}
	bus := newBusForMutationTest()
	bus.ToolResults = d.results
	ledger := types.CompileObservationLedger(types.ObservationLedgerInputFromBusContext(bus, types.ObservationExtractLedgerEvidenceLimit))
	set := types.CompileTraceCausalProjectionSet(ledger)
	if len(set.Projections) != 1 {
		t.Fatalf("one projection expected, got %d", len(set.Projections))
	}
	return hmc378OwnWorkDIODelivery{hmc377UnwalkedDelivery: d, projection: set.Projections[0]}
}

// hmc378OwnWorkDIORows finds the analysed thread's own-work row and its D
// seats by typed identity (type, thread, blocked-reason caller, remainder
// marker).
func hmc378OwnWorkDIORows(t *testing.T, rank *tracequery.RootCauseRankResult) (own *tracequery.RootCauseRankItem, byCause map[string]*tracequery.RootCauseRankItem) {
	t.Helper()
	byCause = map[string]*tracequery.RootCauseRankItem{}
	for i := range rank.Items {
		item := &rank.Items[i]
		if item.Thread.PID != 100 {
			continue
		}
		switch {
		case item.Type == "class_verification" && item.Rank > 0:
			own = item
		case item.Type == "d_state_or_io_wait" && item.Rank > 0 && item.DStateCauseUnprovenRemainder:
			byCause["remainder"] = item
		case item.Type == "d_state_or_io_wait" && item.Rank > 0 && item.BlockedReasonCaller != "":
			byCause[item.BlockedReasonCaller] = item
		}
	}
	if own == nil {
		t.Fatalf("fixture premise: the own-work row is a ranked seat:\n%s", hmc376Board(rank))
	}
	return own, byCause
}

// hmc378OverlapToward returns the entries of from that point at the line
// envelope of to.
func hmc378OverlapToward(from, to *tracequery.RootCauseRankItem) []tracequery.RootCauseCrossDirectionOverlap {
	var out []tracequery.RootCauseCrossDirectionOverlap
	for _, o := range from.CrossDirectionOverlaps {
		if o.LineStart == to.LineStart && o.LineEnd == to.LineEnd {
			out = append(out, o)
		}
	}
	return out
}

// The engine's pair table: the own-work row and each D seat declare exactly
// the D instants inside the class verifications, on both rows, and the seats
// leave the population caveat. Nothing else on the board moves: same values,
// ranks and seats as before (pinned below by the values).
func TestHMC378OwnWorkDisclosesDStateInsideItsMembers(t *testing.T) {
	d := hmc378DeliverOwnWorkDIO(t, "plain")
	own, seats := hmc378OwnWorkDIORows(t, d.rank)
	remainder, alpha := seats["remainder"], seats["alpha_wait"]
	if remainder == nil || alpha == nil {
		t.Fatalf("fixture premise: a cause-unproven remainder seat and an alpha_wait seat:\n%s", hmc376Board(d.rank))
	}
	if !hmc376Near(own.EffectiveImpactMs, 240) || !hmc376Near(remainder.ImpactMs, 19) || !hmc376Near(alpha.ImpactMs, 5) {
		t.Fatalf("values do not move: own work 240, remainder 19, alpha 5:\n%s", hmc376Board(d.rank))
	}
	for _, tc := range []struct {
		name string
		seat *tracequery.RootCauseRankItem
		want float64
	}{
		{"remainder (segment list past the cap)", remainder, 16},
		{"alpha_wait (complete segment list)", alpha, 3},
	} {
		forward := hmc378OverlapToward(own, tc.seat)
		back := hmc378OverlapToward(tc.seat, own)
		if len(forward) != 1 || len(back) != 1 {
			t.Errorf("%s: one entry on each row expected, own→seat %+v, seat→own %+v", tc.name, forward, back)
			continue
		}
		if math.Abs(forward[0].OverlapMs-tc.want) > 0.001 || math.Abs(back[0].OverlapMs-tc.want) > 0.001 {
			t.Errorf("%s: the declared overlap is the D time inside the class verifications, %.3f ms: own→seat %.3f, seat→own %.3f",
				tc.name, tc.want, forward[0].OverlapMs, back[0].OverlapMs)
		}
		if forward[0].Basis != tracequery.RootCauseDirectionBasisDioSegments || back[0].Basis != tracequery.RootCauseDirectionBasisSemanticMembers {
			t.Errorf("%s: each entry names the partner's support (D segments / class members): own→seat %q, seat→own %q",
				tc.name, forward[0].Basis, back[0].Basis)
		}
	}
	for _, caveat := range d.rank.Caveats {
		if strings.HasPrefix(caveat, "cross_direction_population:") && strings.Contains(caveat, "d_state_or_io_wait") {
			t.Errorf("the D seats resolve their segment instants and leave the population caveat: %s", caveat)
		}
		if strings.HasPrefix(caveat, "direction_conservation:") {
			t.Errorf("the D seats join the pair table only, never the same-direction audit: %s", caveat)
		}
	}
	// The projection carries the same entries on the same rows.
	var ownNode *types.TraceCausalProjectionNode
	for i := range d.projection.RankedSeats {
		if d.projection.RankedSeats[i].Rank == own.Rank {
			ownNode = &d.projection.RankedSeats[i]
		}
	}
	if ownNode == nil {
		t.Fatalf("no projection seat for the own-work row")
	}
	got := map[string]float64{}
	for _, o := range ownNode.CrossDirectionOverlaps {
		got[fmt.Sprintf("%d..%d", o.LineStart, o.LineEnd)] += o.OverlapMS
	}
	for _, seat := range []*tracequery.RootCauseRankItem{remainder, alpha} {
		want := map[*tracequery.RootCauseRankItem]float64{remainder: 16, alpha: 3}[seat]
		if v := got[fmt.Sprintf("%d..%d", seat.LineStart, seat.LineEnd)]; math.Abs(v-want) > 0.001 {
			t.Errorf("projection own-work node: %.3f ms toward the seat at lines %d..%d, want %.3f: %+v", v, seat.LineStart, seat.LineEnd, want, ownNode.CrossDirectionOverlaps)
		}
	}
}

// The reader faces state the pairs (R-378-8 ①③): the own-work row and each D
// row it shares instants with carry the mutual sentence, with one figure per
// row pair. In the fold variant the D seats are one ×4 row on the projection
// and the pair is the members' total — 16 + 3 + 1 ms of D-segment support and
// 0.6 ms of single-segment support, 20.600 ms, never a part.
func TestHMC378OwnWorkOverlapReachesTheReaderFace(t *testing.T) {
	for _, tc := range []struct {
		variant string
		pairs   []float64
		parts   []float64
	}{
		{"plain", []float64{16, 3}, nil},
		{"fold", []float64{20.6}, []float64{20, 0.6}},
	} {
		t.Run(tc.variant, func(t *testing.T) {
			d := hmc378DeliverOwnWorkDIO(t, tc.variant)
			zh, en := rspaFenceJoined(d.zh), rspaFenceJoined(d.en)
			for _, value := range tc.pairs {
				for _, want := range []string{
					fmt.Sprintf("(修向 自身工作量)同段重叠 %.3fms", value),
					fmt.Sprintf("(修向 IO/内核/依赖)同段重叠 %.3fms", value),
				} {
					if !strings.Contains(zh, want) {
						t.Errorf("zh reader face: %q missing", want)
					}
				}
				if n := strings.Count(en, fmt.Sprintf("by %.3fms", value)); n < 2 {
					t.Errorf("en reader face: both rows state %.3f ms (got %d)", value, n)
				}
			}
			for _, part := range tc.parts {
				if strings.Contains(zh, fmt.Sprintf("同段重叠 %.3fms", part)) || strings.Contains(en, fmt.Sprintf("by %.3fms", part)) {
					t.Errorf("a part of the pair (%.3f ms) is stated as a pair", part)
				}
			}
			if !strings.Contains(zh, "同一时间段若同时属于不同修复方向，行内会相互标出重叠量且收益不能相加") {
				t.Errorf("the legend sentence explains the mutual sentences")
			}
			if tc.variant != "fold" {
				return
			}
			var work, merged *types.TraceCausalProjectionNode
			for i := range d.projection.RankedSeats {
				node := &d.projection.RankedSeats[i]
				switch {
				case node.FixDirection == "self_workload":
					work = node
				case node.FixDirection == "io_dependency" && node.MergedCount > 1:
					merged = node
				}
			}
			if work == nil || merged == nil {
				t.Fatalf("fixture premise: a ranked own-work seat and a ranked ×N D seat: %+v", d.projection.RankedSeats)
			}
			// Both rows of the pair state the members' total toward each
			// other (summed here independently of the product's reading).
			toward := func(from, to *types.TraceCausalProjectionNode) float64 {
				sum := 0.0
				for _, entry := range from.CrossDirectionOverlaps {
					if entry.LineStart == to.LineStart && entry.LineEnd == to.LineEnd && entry.Direction == to.FixDirection {
						sum += entry.OverlapMS
					}
				}
				return sum
			}
			if a, b := toward(work, merged), toward(merged, work); math.Abs(a-20.6) > 0.0005 || math.Abs(b-20.6) > 0.0005 {
				t.Fatalf("one pair figure on the projection: own-work %.3f merged %.3f\nwork %+v\nmerged %+v", a, b, work.CrossDirectionOverlaps, merged.CrossDirectionOverlaps)
			}
		})
	}
}
