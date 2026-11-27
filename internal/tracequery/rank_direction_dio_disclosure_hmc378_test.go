package tracequery

// rank_direction_dio_disclosure_hmc378_test.go — HMC378 L8 (RE-B6(a), R-378-3
// ④, R-378-8): the engine half of the own-work × D/IO overlap disclosure.
//
//   - the ledger close site keeps one complete segment list per D/IO cause
//     slice; the share claims read the capped prefix derived from it, with
//     the same latch as before (no claim resolves that did not before);
//   - a cause-partition seat carries the complete instants of its members for
//     the cross-direction disclosure only, all-or-nothing, admitted by the
//     direction-support resolver as its LAST arm and only under the µs
//     identity with the seat's value;
//   - a seat admitted that way joins the cross-direction pair table and stays
//     out of the same-direction conservation audit (pairOnly).

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// The share claims' view of a slice is the first CriticalBlockingCredentialSegmentCap
// segments with the latch when more exist — byte-for-byte the list the close
// site kept before the list became complete.
func TestHMC378DIOSliceClaimViewIsTheCappedPrefix(t *testing.T) {
	if CriticalBlockingCredentialSegmentCap != 32 {
		t.Fatalf("the table below is written for the 32-segment cap, got %d", CriticalBlockingCredentialSegmentCap)
	}
	for _, n := range []int{0, 1, 32, 33, 47} {
		segments := make([]foldInterval, n)
		for i := range segments {
			start := 10 + float64(i)*0.002
			segments[i] = foldInterval{start: start, end: start + 0.0004, valueMs: 0.4}
		}
		claims, latched := dioStateSliceClaimView(segments)
		want := n
		if want > CriticalBlockingCredentialSegmentCap {
			want = CriticalBlockingCredentialSegmentCap
		}
		if len(claims) != want || latched != (n > CriticalBlockingCredentialSegmentCap) {
			t.Fatalf("n=%d: claims %d latched %v, want %d latched %v", n, len(claims), latched, want, n > CriticalBlockingCredentialSegmentCap)
		}
		if !reflect.DeepEqual(claims, segments[:want]) && want > 0 {
			t.Fatalf("n=%d: the claim view must be the prefix of the complete list", n)
		}
		if want > 0 {
			claims[0].start = -1
			if segments[0].start == -1 {
				t.Fatalf("n=%d: the claim view must not alias the complete list", n)
			}
		}
	}
}

// One member without a complete list that reproduces its account leaves the
// seat without disclosure instants (all-or-nothing).
func TestHMC378DIOSeatDirectionInstantsAreAllOrNothing(t *testing.T) {
	member := func(durMs float64, segments ...foldInterval) dioStateFamilyMember {
		return dioStateFamilyMember{durMs: durMs, directionInstants: segments}
	}
	good := member(2, foldInterval{start: 10.000, end: 10.001}, foldInterval{start: 10.010, end: 10.011})
	other := member(1, foldInterval{start: 10.020, end: 10.021})
	if got := dioStateSeatDirectionInstants([]dioStateFamilyMember{good, other}); len(got) != 3 {
		t.Fatalf("complete members concatenate: got %v", got)
	}
	for name, bad := range map[string]dioStateFamilyMember{
		"empty list":            member(1),
		"malformed segment":     member(1, foldInterval{start: 10.031, end: 10.030}),
		"non-positive start":    member(1, foldInterval{start: 0, end: 0.001}),
		"list short of value":   member(1.5, foldInterval{start: 10.040, end: 10.041}),
		"list beyond the value": member(0.5, foldInterval{start: 10.050, end: 10.051}),
	} {
		if got := dioStateSeatDirectionInstants([]dioStateFamilyMember{good, bad}); got != nil {
			t.Errorf("%s: one incomplete member must leave the seat without disclosure instants, got %v", name, got)
		}
		if got := dioStateSeatDirectionInstants([]dioStateFamilyMember{bad, good}); got != nil {
			t.Errorf("%s (first): one incomplete member must leave the seat without disclosure instants, got %v", name, got)
		}
	}
	if got := dioStateSeatDirectionInstants(nil); got != nil {
		t.Fatalf("no member, no instants: %v", got)
	}
}

// The new arm is the last one: a seat that resolves a basis through an
// earlier arm keeps that basis and its instants even when it also carries
// disclosure instants. And the new arm admits the instants only when their
// union equals the seat's value to the µs.
func TestHMC378DIODirectionInstantsAreTheLastArmUnderTheIdentity(t *testing.T) {
	direction := []foldInterval{{start: 20.000, end: 20.004}, {start: 20.010, end: 20.012}} // 6 ms
	seg := []foldInterval{{start: 20.100, end: 20.106}}                                     // 6 ms
	for _, tc := range []struct {
		name  string
		item  RootCauseRankItem
		basis string
	}{
		{"semantic members", RootCauseRankItem{semanticMemberIntervals: seg, ImpactMs: 6}, RootCauseDirectionBasisSemanticMembers},
		{"self running", RootCauseRankItem{selfGapRunningIntervals: seg, ImpactMs: 6}, RootCauseDirectionBasisSelfRunning},
		{"runnable", RootCauseRankItem{runnableIntervals: seg, ImpactMs: 6}, RootCauseDirectionBasisRunnable},
		{"whole-group D/IO segments", RootCauseRankItem{dioSegmentIntervals: seg, ImpactMs: 6}, RootCauseDirectionBasisDioSegments},
		{"family segments", RootCauseRankItem{familyMemberIntervals: seg, MemberFoldCaliber: RootCauseMemberFoldCaliberIntervalUnion, ImpactMs: 6}, RootCauseDirectionBasisFamilySegments},
		{"occurrence windows", RootCauseRankItem{OccurrenceWindows: []WakeupCausalOccurrence{{Window: TimeWindow{StartTs: 20.100, EndTs: 20.106}, DominantImpactMs: 6}}, ImpactMs: 6}, RootCauseDirectionBasisOccurrences},
		{"single segment", RootCauseRankItem{StartTs: 20.100, EndTs: 20.106, ImpactMs: 6}, RootCauseDirectionBasisSingleSegment},
	} {
		item := tc.item
		item.dioDirectionInstants = direction
		got, basis := rootCauseItemDirectionSupport(&item)
		if basis != tc.basis {
			t.Errorf("%s: an earlier arm keeps its basis, got %q want %q", tc.name, basis, tc.basis)
			continue
		}
		if reflect.DeepEqual(got, direction) {
			t.Errorf("%s: the earlier arm's own instants, never the disclosure instants", tc.name)
		}
	}
	plain := RootCauseRankItem{dioDirectionInstants: direction, ImpactMs: 6}
	if got, basis := rootCauseItemDirectionSupport(&plain); basis != RootCauseDirectionBasisDioSegments || !reflect.DeepEqual(got, direction) {
		t.Fatalf("a partition seat whose instants reproduce its value enters with them: %v %q", got, basis)
	}
	if !rootCauseDirectionSeatPairOnly(&plain, RootCauseDirectionBasisDioSegments) {
		t.Fatal("a seat admitted through its disclosure instants is pair-only")
	}
	whole := RootCauseRankItem{dioSegmentIntervals: seg, ImpactMs: 6}
	if rootCauseDirectionSeatPairOnly(&whole, RootCauseDirectionBasisDioSegments) {
		t.Fatal("a whole-group D/IO seat keeps its place in the conservation audit")
	}
	for name, value := range map[string]float64{"value clipped below the instants": 4.5, "value above the instants": 6.5} {
		clipped := RootCauseRankItem{dioDirectionInstants: direction, ImpactMs: value}
		if got, basis := rootCauseItemDirectionSupport(&clipped); got != nil || basis != "" {
			t.Errorf("%s: the instants of a former account never enter (got %v %q)", name, got, basis)
		}
	}
	within := RootCauseRankItem{dioDirectionInstants: direction, ImpactMs: 6.0004}
	if _, basis := rootCauseItemDirectionSupport(&within); basis != RootCauseDirectionBasisDioSegments {
		t.Fatalf("within the µs tolerance the instants enter, got %q", basis)
	}
}

func hmc378DIOSeat(rank int, ms float64, instants []foldInterval, whole bool) RootCauseRankItem {
	item := RootCauseRankItem{
		Rank: rank, Tier: "secondary", Type: "d_state_or_io_wait",
		Thread:   ThreadRef{Comm: "app", PID: 100},
		ImpactMs: ms, ProjectedImpactMs: ms, CumulativeImpactMs: ms, EffectiveImpactMs: ms,
		LineStart: 100 * rank, LineEnd: 100*rank + 50,
		Source:    "window_stats",
		Causality: "on_wakeup_chain", ChainRelevance: "on_chain",
		DominantState: "d_sleep", DStateMs: ms,
	}
	if whole {
		item.dioSegmentIntervals = instants
	} else {
		item.dioDirectionInstants = instants
	}
	return item
}

// pairOnly: two partition seats of one thread and direction whose instants
// together exceed the window stay out of the conservation audit (no
// direction_conservation caveat or finding), and still pair with a seat of
// another direction on the pair table. The same seats with the whole-group
// carrier stay in the audit (the narrow scope of pairOnly).
func TestHMC378DIOPartitionSeatsArePairOnly(t *testing.T) {
	a := []foldInterval{{start: 30.000, end: 30.006}} // 6 ms
	b := []foldInterval{{start: 30.002, end: 30.008}} // 6 ms, overlapping a
	work := RootCauseRankItem{
		Rank: 1, Tier: "primary", Type: "class_verification",
		Thread:   ThreadRef{Comm: "app", PID: 100},
		ImpactMs: 4, ProjectedImpactMs: 4, CumulativeImpactMs: 4, EffectiveImpactMs: 4,
		LineStart: 10, LineEnd: 90, Source: "trace_semantic_span",
		Causality: RootCauseCausalitySelfDeterministic, ChainRelevance: "on_chain",
		OnChainBasis: RootCauseOnChainBasisSelfDeterministicSpan, SemanticClass: "class_verification", MemberCount: 2,
		semanticMemberIntervals: []foldInterval{{start: 30.001, end: 30.003}, {start: 30.005, end: 30.007}},
	}
	rank := func(whole bool) RootCauseRankResult {
		return RootCauseRankResult{
			Target: ThreadRef{Comm: "app", PID: 100},
			Window: TimeWindow{StartTs: 30.000, EndTs: 30.010},
			Items:  []RootCauseRankItem{work, hmc378DIOSeat(2, 6, a, whole), hmc378DIOSeat(3, 6, b, whole)},
		}
	}
	partition := rank(false)
	stampRootCauseFixDirections(&partition)
	stampCrossDirectionDisclosureAndConservation(&partition)
	for _, caveat := range partition.Caveats {
		if strings.HasPrefix(caveat, "direction_conservation:") {
			t.Fatalf("partition seats never enter the same-direction audit: %s", caveat)
		}
	}
	for i, item := range partition.Items {
		if item.DirectionConservationExcess != nil {
			t.Fatalf("item %d carries a conservation finding: %+v", i, item.DirectionConservationExcess)
		}
	}
	if len(partition.Items[0].CrossDirectionOverlaps) != 2 || len(partition.Items[1].CrossDirectionOverlaps) != 1 || len(partition.Items[2].CrossDirectionOverlaps) != 1 {
		t.Fatalf("partition seats still pair with the work row: %+v / %+v / %+v",
			partition.Items[0].CrossDirectionOverlaps, partition.Items[1].CrossDirectionOverlaps, partition.Items[2].CrossDirectionOverlaps)
	}
	for _, entry := range partition.Items[0].CrossDirectionOverlaps {
		if entry.Basis != RootCauseDirectionBasisDioSegments || math.Abs(entry.OverlapMs-3) > 1e-6 {
			t.Errorf("the work row's entry toward a partition seat: %+v (want 3 ms, %s)", entry, RootCauseDirectionBasisDioSegments)
		}
	}
	whole := rank(true)
	stampRootCauseFixDirections(&whole)
	stampCrossDirectionDisclosureAndConservation(&whole)
	found := false
	for _, caveat := range whole.Caveats {
		found = found || strings.HasPrefix(caveat, "direction_conservation:")
	}
	if !found {
		t.Fatalf("whole-group seats that double-bill the window keep the audit's finding: %v", whole.Caveats)
	}
}

// hmc378DIOCapTrace: app-100 waits in D 40 times for 0.4 ms with no blocked
// reason (one cause-unproven slice past the 32-segment cap) and three times
// for 1 ms on alpha_wait (a second, complete slice), inside one CPU bucket;
// worker-200 ends the thread's last sleep.
func hmc378DIOCapTrace() string {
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
	at := 10.010
	for n := 0; n < 40; n++ {
		dWait(at, 0.4, "")
		at += 0.002
	}
	for _, start := range []float64{10.200, 10.220, 10.240} {
		dWait(start, 1.0, "alpha_wait+0x10/0x20[sysmgr.elf]")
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

// The real ledger: the cause-unproven slice keeps all 40 segments; its seat's
// share-claim carrier stays empty exactly as before (the capped view latched),
// while its disclosure instants are complete and reproduce its account. The
// complete slice carries both.
func TestHMC378DIOCapSliceKeepsCompleteDisclosureInstantsAndLatchedClaims(t *testing.T) {
	idx := buildTraceIndex(t, "hmc378_dio_cap.systrace", hmc378DIOCapTrace())
	q := Query{PID: 100, TimeStart: 10.0, TimeEnd: 10.4, TimeStartSet: true, TimeEndSet: true,
		MaxDepth: 4, MinDurationMs: 0.05, TraceFlavorHint: TraceFlavorHarmonyHitrace, Limit: 32}
	stats := ComputeWindowStats(idx, ensureQueryFlavor(idx, Query{View: "root_cause_rank", PID: 100, TimeStart: 10.0, TimeEnd: 10.4,
		TimeStartSet: true, TimeEndSet: true, MaxDepth: 4, MinDurationMs: .05, TraceFlavorHint: TraceFlavorHarmonyHitrace, Limit: 32}))
	longest := 0
	for _, td := range stats.dstateCensus {
		if td.Thread.PID != 100 {
			continue
		}
		for _, slice := range td.causeSlices {
			if len(slice.intervals) > longest {
				longest = len(slice.intervals)
			}
			if !rspaWithinTol(rspaFoldLengthMs(slice.intervals), slice.durMs) {
				t.Fatalf("a slice's complete list reproduces its account: %.3f vs %.3f", rspaFoldLengthMs(slice.intervals), slice.durMs)
			}
		}
	}
	if longest <= CriticalBlockingCredentialSegmentCap {
		t.Fatalf("fixture premise: one slice passes the cap (longest %d)", longest)
	}
	rank := BuildRootCauseRank(idx, q)
	pool := append(append([]RootCauseRankItem(nil), rank.preTruncationItems...), rank.Items...)
	var remainder, alpha *RootCauseRankItem
	for i := range pool {
		it := &pool[i]
		if it.Thread.PID != 100 || it.Type != "d_state_or_io_wait" || !strings.HasPrefix(it.Source, "window_stats") || it.ChainAnchorFullMs != 0 {
			continue
		}
		switch {
		case it.DStateCauseUnprovenRemainder && remainder == nil:
			remainder = it
		case strings.HasPrefix(it.BlockedReasonCaller, "alpha_wait") && alpha == nil:
			alpha = it
		}
	}
	if remainder == nil || alpha == nil {
		t.Fatalf("fixture premise: a remainder partition seat and an alpha_wait partition seat:\n%s", hmc378DIOBoard(pool))
	}
	if remainder.dioPartitionInstants != nil {
		t.Fatalf("the share claims of the slice past the cap stay windowless (latched view), got %d instants", len(remainder.dioPartitionInstants))
	}
	if len(remainder.dioDirectionInstants) != 40 || !rspaWithinTol(rspaFoldLengthMs(remainder.dioDirectionInstants), remainder.ImpactMs) {
		t.Fatalf("the slice past the cap discloses its complete instants: %d segments, %.3f ms vs %.3f",
			len(remainder.dioDirectionInstants), rspaFoldLengthMs(remainder.dioDirectionInstants), remainder.ImpactMs)
	}
	if len(alpha.dioPartitionInstants) != 3 || !reflect.DeepEqual(alpha.dioPartitionInstants, alpha.dioDirectionInstants) {
		t.Fatalf("a complete slice carries the same instants on both carriers: claims %v, disclosure %v", alpha.dioPartitionInstants, alpha.dioDirectionInstants)
	}
}

func hmc378DIOBoard(items []RootCauseRankItem) string {
	var b strings.Builder
	for _, it := range items {
		fmt.Fprintf(&b, "  rank=%d type=%s pid=%d impact=%.3f caller=%q remainder=%v source=%s claims=%d disclosure=%d\n",
			it.Rank, it.Type, it.Thread.PID, it.ImpactMs, it.BlockedReasonCaller, it.DStateCauseUnprovenRemainder, it.Source,
			len(it.dioPartitionInstants), len(it.dioDirectionInstants))
	}
	return b.String()
}

// The two partition carriers have the readers their contracts name: the
// disclosure instants are written at the seat mint, cleared with the
// partition identity and read only by the direction-support resolver; the
// share-claim instants keep exactly their present readers.
func TestHMC378DIODisclosureInstantsHaveOneReader(t *testing.T) {
	refs := hmc378FieldReferences(t, "dioDirectionInstants")
	want := map[string]int{
		"mintRootCauseDIOStateSeat":     1,
		"rspaMintUnwalkedSeat":          1,
		"rootCauseItemDirectionSupport": 3,
	}
	if !reflect.DeepEqual(refs, want) {
		t.Fatalf("dioDirectionInstants references by function: %v, want %v", refs, want)
	}
	claims := hmc378FieldReferences(t, "dioPartitionInstants")
	wantClaims := map[string]int{
		"mintRootCauseDIOStateSeat":        1,
		"rspaMintUnwalkedSeat":             1,
		"reanchorOnChainStateSeatsCarried": 1,
	}
	if !reflect.DeepEqual(claims, wantClaims) {
		t.Fatalf("dioPartitionInstants references by function: %v, want %v", claims, wantClaims)
	}
}

// hmc378FieldReferences counts the selector references to one field in the
// package's production files, keyed by the enclosing top-level function.
func hmc378FieldReferences(t *testing.T, field string) map[string]int {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), field) {
			continue
		}
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				if sel, ok := node.(*ast.SelectorExpr); ok && sel.Sel.Name == field {
					out[fn.Name.Name]++
				}
				return true
			})
		}
	}
	return out
}

// The silent on-chain measurement reads the same support resolver: a
// partition seat admitted only through its disclosure instants (pair-only)
// stays outside its population (no typed inventory, no numbers), exactly as
// before the disclosure instants existed; the same seat with the whole-group
// carrier is measured as before.
func TestHMC378DIOPartitionSeatKeepsTheMeasurementPopulation(t *testing.T) {
	instants := []foldInterval{{start: 30.000, end: 30.006}}
	ctx := &p3MeasureContext{targetPID: 999, anchors: map[int][]TimeWindow{100: {{StartTs: 30.000, EndTs: 30.010}}}}
	partition := hmc378DIOSeat(2, 6, instants, false)
	if _, basis := rootCauseItemDirectionSupport(&partition); basis != RootCauseDirectionBasisDioSegments {
		t.Fatalf("fixture premise: the partition seat resolves its disclosure instants, got %q", basis)
	}
	p3mMeasureSeat(&partition, ctx)
	if partition.P3MDisposition != p3mDispositionNoTypedInventory || partition.P3MCounterfactualValidMs != 0 ||
		partition.P3MCounterfactualInvalidMs != 0 || partition.P3MEdgeWitnessedMs != 0 {
		t.Fatalf("a pair-only partition seat is not measured: %q valid=%.3f invalid=%.3f witnessed=%.3f",
			partition.P3MDisposition, partition.P3MCounterfactualValidMs, partition.P3MCounterfactualInvalidMs, partition.P3MEdgeWitnessedMs)
	}
	whole := hmc378DIOSeat(2, 6, instants, true)
	p3mMeasureSeat(&whole, ctx)
	if whole.P3MDisposition != p3mDispositionSegmentJoin || math.Abs(whole.P3MCounterfactualValidMs-6) > 1e-9 {
		t.Fatalf("a whole-group seat keeps its measurement: %q valid=%.3f", whole.P3MDisposition, whole.P3MCounterfactualValidMs)
	}
}

// The unwalked seat holds the thread's share inside the unwalked waits,
// never one partition's: it keeps none of the template partition's
// disclosure instants (nor its claims' instants).
func TestHMC378UnwalkedSeatDropsThePartitionsDisclosureInstants(t *testing.T) {
	from := hmc378DIOSeat(4, 6, []foldInterval{{start: 30.000, end: 30.006}}, false)
	from.dioPartitionInstants = []foldInterval{{start: 30.000, end: 30.006}}
	seat := rspaMintUnwalkedSeat(from, &rspaUnwalkedPart{thread: from.Thread, dio: true, unwalkedMs: 2, unwalkedDMs: 2,
		piecesD: []foldInterval{{start: 30.001, end: 30.003}}})
	if seat.dioDirectionInstants != nil || seat.dioPartitionInstants != nil {
		t.Fatalf("the unwalked seat keeps a partition's instants: direction %v, claims %v", seat.dioDirectionInstants, seat.dioPartitionInstants)
	}
	if !seat.ChainAnchorUnwalkedSeat {
		t.Fatalf("fixture premise: an unwalked seat was minted")
	}
}

// A whole-group member's disclosure instants are its group's segments, i.e.
// its slices' segments together (every D/IO segment closes into exactly one
// slice), in cause-key order; the seat built from it is complete when they
// reproduce the group's account.
func TestHMC378WholeGroupMemberCarriesItsSlicesInstants(t *testing.T) {
	td := ThreadDuration{DurationMs: 5, causeSlices: map[string]offCPUCauseSlice{
		"zeta":  {durMs: 2, intervals: []foldInterval{{start: 40.010, end: 40.012}}},
		"alpha": {durMs: 3, intervals: []foldInterval{{start: 40.000, end: 40.001}, {start: 40.004, end: 40.006}}},
	}}
	member := dioStateMemberFromTd("d_sleep", td, "")
	want := []foldInterval{{start: 40.000, end: 40.001}, {start: 40.004, end: 40.006}, {start: 40.010, end: 40.012}}
	if len(member.directionInstants) != len(want) {
		t.Fatalf("the member's instants are its slices' segments: %v", member.directionInstants)
	}
	for i := range want {
		if member.directionInstants[i].start != want[i].start || member.directionInstants[i].end != want[i].end {
			t.Fatalf("the member's instants are its slices' segments in cause-key order: %v", member.directionInstants)
		}
	}
	if got := dioStateSeatDirectionInstants([]dioStateFamilyMember{member}); len(got) != 3 {
		t.Fatalf("a whole-group member whose slices reproduce its account gives the seat its instants: %v", got)
	}
}
