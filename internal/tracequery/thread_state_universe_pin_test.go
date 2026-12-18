package tracequery

// thread_state_universe_pin_test.go — TSH batch bidirectional ThreadState pin
// (memory reaudit P1-1; NEW-7 dynamic-legend model: emit points ⊆ registry AND
// registry ⊆ producible set).
//
//   - TestThreadStateUniverseGolden: the universe list, the const block in
//     types.go and the hardcoded wire golden must be the SAME closed set;
//     the dominant-lane sub-universe is pinned in priority order.
//   - TestThreadStateProductionWitness: every universe member has a witnessed
//     production point (stateFromPrevState code table + live timeline probes
//     for the running interval mint and the D→io_wait blocked-reason
//     reclassification). A member nobody can produce is a phantom — red.
//   - TestThreadStateSwitchConsumerCoverage: every switch in this package
//     whose case list names ThreadState members must cover the universe,
//     carry an explicit default, or declare its fall-through members in
//     threadStateSwitchFallthroughLedger with a rationale — the mechanical
//     form of "adding a state class must visit every consumer" (§7.11 B-1
//     shipped StateStopped/StateDead by hand-patching each switch; one missed
//     copy would have been a silent misclassification). The site golden also
//     pins the handled sets of default-carrying switches, so deleting a case
//     is red even where a default would swallow it.
//   - TestThreadStateComparisonConsumerCoverage (TSH review F3b): the SECOND
//     consumer lane — every ==/!= comparison against a ThreadState member
//     (bare State* ident or string(State*) conversion) in this package's
//     non-test files, aggregated per function into a literal golden (member
//     set + comparison count). The if-comparison surface is as real as the
//     switch surface (the reopen-guard twins lived here) and was previously
//     outside the pin; tampering one member of one comparison is now a
//     golden drift. matched==0 fatals, same as the sister pins in
//     internal/types / internal/tool.
//   - TestComputeSupplyMintProductionWitness (TSH review F4): the compute-
//     supply mint sites (add(td, string(State*)) in computeSupplySummaries)
//     mint dominant-lane wire tokens only, and computeSupplyDominantState
//     passes each minted lane word through verbatim — the path that reaches
//     RootCauseRankItem.DominantState via the root_cause_rank compute-supply
//     lane, so a raw or off-universe mint literal goes red here.
//
// Precise signals only: typed constants, AST case-expression identifiers,
// exact set equality. Test files are excluded from the scan (they carry
// fixture literals on purpose), same policy as the NKR/causal-token pins.

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

func TestThreadStateUniverseGolden(t *testing.T) {
	golden := []ThreadState{
		StateRunning,
		StateRunnable,
		StateSSleep,
		StateDSleep,
		StateIOWait,
		StateStopped,
		StateDead,
		StateUnknown,
	}
	if !reflect.DeepEqual(threadStateUniverse, golden) {
		t.Fatalf("threadStateUniverse drifted from the golden member list:\n got %v\nwant %v", threadStateUniverse, golden)
	}
	wire := []string{"running", "runnable", "s_sleep", "d_sleep", "io_wait", "stopped", "dead", "unknown"}
	for i, member := range golden {
		if string(member) != wire[i] {
			t.Errorf("universe member %d wire value drifted: got %q want %q (renaming a ThreadState is a wire-format change)", i, member, wire[i])
		}
	}

	// AST parity: the const block in types.go and the universe list must name
	// the same closed set — a constant added without a universe entry (or the
	// reverse) is exactly the "human memory sync" failure this pin removes.
	constValues := threadStateConstWireValues(t)
	sortedWire := append([]string(nil), wire...)
	sort.Strings(constValues)
	sort.Strings(sortedWire)
	if !reflect.DeepEqual(constValues, sortedWire) {
		t.Fatalf("types.go ThreadState const block and threadStateUniverse diverged:\n consts %v\n universe %v", constValues, sortedWire)
	}

	// Dominant-lane sub-universe: exact members AND exact priority order (the
	// order IS the tie-break of the shared dominant pick).
	expectedLanes := []ThreadState{StateIOWait, StateDSleep, StateRunnable, StateSSleep, StateRunning}
	if !reflect.DeepEqual(threadStateDominantLanes, expectedLanes) {
		t.Fatalf("threadStateDominantLanes drifted (members or PRIORITY ORDER):\n got %v\nwant %v", threadStateDominantLanes, expectedLanes)
	}
	if !reflect.DeepEqual(ThreadStateDominantLaneUniverse(), expectedLanes) {
		t.Fatalf("ThreadStateDominantLaneUniverse must expose the same lanes")
	}
}

// threadStateConstWireValues extracts the string values of every ThreadState
// constant declared in types.go.
func threadStateConstWireValues(t *testing.T) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "types.go", nil, 0)
	if err != nil {
		t.Fatalf("parse types.go: %v", err)
	}
	var out []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			typeIdent, ok := vs.Type.(*ast.Ident)
			if !ok || typeIdent.Name != "ThreadState" {
				continue
			}
			for _, value := range vs.Values {
				lit, ok := value.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				raw, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatalf("unquote ThreadState const value %s: %v", lit.Value, err)
				}
				out = append(out, raw)
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no ThreadState constants found in types.go — the parity pin is checking nothing")
	}
	return out
}

func TestThreadStateProductionWitness(t *testing.T) {
	produced := map[ThreadState]bool{}

	// Parse-face production: the prev_state code table (§7.11 B-1 single-char
	// extensions included). Golden per code family; drift here is a parse-face
	// behavior change, not a test refresh.
	codeGolden := map[string]ThreadState{
		"D":   StateDSleep,
		"D|K": StateDSleep,
		"S":   StateSSleep,
		"R":   StateRunnable,
		"R+":  StateRunnable,
		"I":   StateSSleep, // TASK_IDLE books to the interruptible-sleep family
		"I|K": StateSSleep,
		"T":   StateStopped,
		"t":   StateStopped,
		"X":   StateDead,
		"Z":   StateDead,
		"":    StateUnknown,
		"??":  StateUnknown,
	}
	for code, want := range codeGolden {
		got := stateFromPrevState(code)
		if got != want {
			t.Errorf("stateFromPrevState(%q) = %q, want %q", code, got, want)
		}
		produced[got] = true
	}

	// Interval-face production: StateRunning is minted by the timeline
	// builders (never by stateFromPrevState) and StateIOWait by the
	// blocked-reason D→io_wait reclassification — witness both live.
	idx := buildTraceIndex(t, "thread_state_production.systrace", `
        svc-9 (    9) [000] .... 1.000000: sched_switch: prev_comm=svc prev_pid=9 prev_prio=120 prev_state=S ==> next_comm=app next_pid=100 next_prio=120
        app-100 (  100) [000] .... 1.010000: sched_switch: prev_comm=app prev_pid=100 prev_prio=120 prev_state=D ==> next_comm=svc next_pid=9 next_prio=120
        svc-9 (    9) [000] .... 1.012000: sched_blocked_reason: pid=100 iowait=1 caller=blkdev_issue_rw
        svc-9 (    9) [000] .... 1.020000: sched_wakeup: comm=app pid=100 prio=120 target_cpu=000
        svc-9 (    9) [000] .... 1.030000: sched_switch: prev_comm=svc prev_pid=9 prev_prio=120 prev_state=S ==> next_comm=app next_pid=100 next_prio=120
        app-100 (  100) [000] .... 1.040000: sched_switch: prev_comm=app prev_pid=100 prev_prio=120 prev_state=S ==> next_comm=svc next_pid=9 next_prio=120
	`)
	tl := ThreadTimeline(idx, Query{PID: 100})
	var sawRunning, sawIOWait bool
	for _, iv := range tl.Intervals {
		produced[iv.State] = true
		switch iv.State {
		case StateRunning:
			sawRunning = true
		case StateIOWait:
			sawIOWait = true
		}
	}
	if !sawRunning {
		t.Fatalf("fixture drift: the timeline must mint a StateRunning interval: %+v", tl.Intervals)
	}
	if !sawIOWait {
		t.Fatalf("fixture drift: the D interval with an iowait=1 sched_blocked_reason must reclassify to StateIOWait: %+v", tl.Intervals)
	}

	for _, member := range threadStateUniverse {
		if !produced[member] {
			t.Errorf("universe member %q has NO witnessed production point — a state class nobody can produce is a phantom; add a parse/interval witness or remove the member", member)
		}
	}
}

// threadStateSwitchSite is one consumer switch whose case list names
// ThreadState members.
type threadStateSwitchSite struct {
	key        string // file:enclosingFunc#ordinal
	pos        string
	handled    map[ThreadState]bool
	hasDefault bool
}

// threadStateFallthroughDecl is one no-default switch's EXPLICIT declaration
// of the universe members it deliberately lets fall through, with rationale.
// This is the typed escape lane (§1.6): silence is red, a declared skip is
// green and reviewable.
type threadStateFallthroughDecl struct {
	missing string // comma-joined member names in universe order
	why     string
}

var threadStateSwitchFallthroughLedger = map[string]threadStateFallthroughDecl{
	"dependency_mechanisms.go:measureGCDependencyWork#1": {
		missing: "running,runnable,stopped,dead,unknown",
		why:     "GC dependency admission requires a qualifying marker overlapping an observed sleep, not merely a scheduled or terminal state.",
	},
	"frame_delay_account.go:FrameDelaySections#1": {
		missing: "stopped,dead,unknown",
		why:     "The five measured lanes are subtracted from phase duration; the remainder stays in UnknownMs.",
	},
	"frame_lock_work.go:measureLockWorkInstance#1": {
		missing: "s_sleep,d_sleep,io_wait,stopped,dead,unknown",
		why:     "Only running and runnable measure CPU demand. Other known states contribute scheduler coverage only; unknown is skipped upstream.",
	},
	"frame_operations.go:frameOperations#1": {
		missing: "runnable,stopped,dead,unknown",
		why:     "Operation wall time includes these intervals but none is running, sleeping or blocked.",
	},
	"paired_frame_spans.go:measurePairedFrameLockWait#1": {
		missing: "running,runnable,stopped,dead,unknown",
		why:     "Only scheduler sleeps are counted as blocked lock time. Coverage is checked separately and excludes unknown.",
	},
	"paired_frame_spans.go:measurePairedFrameLockWait#2": {
		missing: "stopped,dead,unknown",
		why:     "Holder state totals cover the five measured lanes only; terminal states add coverage but no work or wait, unknown is excluded upstream.",
	},
	"storage_sync.go:measureStorageSync#1": {
		missing: "running,runnable,stopped,dead,unknown",
		why:     "Storage call wall time is not itself a wait; only an intersecting scheduler sleep qualifies.",
	},
	"wait_contribution.go:dependencyWaitAccount#1": {
		missing: "running,runnable,stopped,dead,unknown",
		why:     "The denominator is the union of target sleeps, not all off-CPU or elapsed time.",
	},
	"wait_contribution.go:dependencyWaitAccount#2": {
		missing: "stopped,dead,unknown",
		why:     "Only the five measured peer lanes can cover a target wait; absent evidence must remain uncovered.",
	},
	// AUD-04(b) (§14.5, 2026-07-25): the pacing idle-cadence admission —
	// S-sleep admits directly, d_sleep only through the timer closed-set
	// credential; every OTHER state is deliberately ineligible: io_wait and
	// non-timer D must never wear the cadence words (D fail-close red line —
	// the pre-fix binder-write-off bypass let them), and running/runnable/
	// stopped/dead/unknown are not sleep segments (the node-population skip
	// above already excludes them; the switch default is defense in depth).
	"query.go:findBinderWaitsForChain#1": {
		missing: "running,runnable,io_wait,stopped,dead,unknown",
		why:     "idle-cadence admission: S direct, D only via timer closed-set credential; io_wait/non-timer-D never (AUD-04(b) single-source ruling), on-CPU/no-lane states excluded upstream",
	},
	"query.go:computeOffCPUStats#1": {
		missing: "running,stopped,dead,unknown",
		why:     "off-CPU wait lanes only: running is on-CPU by definition; stopped/dead/unknown own no lane (§7.11 B-1)",
	},
	"query.go:computeOffCPUStats#2": {
		missing: "running,stopped,dead,unknown",
		why:     "same off-CPU lane booking as #1 (switch-in close path)",
	},
	"query.go:computeOffCPUStats#3": {
		missing: "running,stopped,dead,unknown",
		why:     "same off-CPU lane booking as #1 (window-end flush path)",
	},
	"query.go:computeOffCPUStats#4": {
		missing: "running,stopped,dead,unknown",
		why:     "window-head checkpoint seeds only the four off-CPU wait lanes; running is seeded through the CPU lane and stopped/dead/unknown own no aggregate wait lane",
	},
	"query.go:addStateChurnInterval#1": {
		missing: "stopped,dead,unknown",
		why:     "churn five-lane accumulator; stopped/dead/unknown never open a segment (stateChurnOpenIneligible upstream, §7.11 B-1 sequel)",
	},
	"query.go:applySemanticTraceSpanState#1": {
		missing: "stopped,dead,unknown",
		why:     "semantic-span state attribution rides the five published per-state ms fields only",
	},
	"query.go:summarizeThreadStateBreakdown#1": {
		missing: "stopped,dead,unknown",
		why:     "五-lane peer breakdown: stopped/dead intervals still book TotalMs/fragments honestly but own no per-state lane (§7.11 B-1)",
	},
	"query.go:summarizeWakeupCausalImpact#1": {
		missing: "stopped,dead,unknown",
		why:     "five-lane causal-impact accumulation; stopped/dead intervals book TotalMs/fragments only (§7.11 B-1)",
	},
	"state_account_identity.go:rootCauseRankStateIntervals#1": {
		missing: "running,s_sleep,stopped,dead,unknown",
		why:     "B7-T2 exact one-seat join admits runnable and the all-or-nothing D/IO close-site inventories; unsupported states fail open rather than joining on equal values or hulls",
	},
	"state_account_identity.go:rootCauseRankStateAccountValue#1": {
		missing: "running,s_sleep,stopped,dead,unknown",
		why:     "same B7-T2 admission matrix as the interval inventory; runnable/D/IO use their exact lane scalar, every unsupported state deliberately publishes no join credential",
	},
	"state_account_identity.go:rootCauseRankMeasuredStateAccountIdentity#1": {
		missing: "stopped,dead,unknown",
		why:     "HMC376 measured-account identity reads the five accounting lanes; stopped/dead/unknown publish no scheduler-state account, so no identity is minted for them",
	},
	"stream_search.go:addStreamStateClusterInterval#1": {
		missing: "stopped,dead,unknown",
		why:     "streaming twin of addStateChurnInterval — same five-lane booking, same upstream open gate",
	},
	"thread_state_universe.go:stateChurnOpenIneligible#1": {
		missing: "running,runnable,s_sleep,d_sleep,io_wait",
		why:     "the five active lanes ARE eligible (return false); only unknown/stopped/dead are rejected",
	},
	"thread_state_universe.go:dominantStateFromLanes#1": {
		missing: "stopped,dead,unknown",
		why:     "dominant pick reads the five lane accumulators; stopped/dead/unknown own no lane (§7.11 B-1)",
	},
	"thread_state_universe.go:dominantStateIsDStateOrIOWait#1": {
		missing: "running,runnable,s_sleep,stopped,dead,unknown",
		why:     "membership test for the uninterruptible/IO blocking family only",
	},
	"wakeup_aggregate_overlap.go:addWakeupAggregateStateValue#1": {
		missing: "stopped,dead,unknown",
		why:     "actual aggregate wire has only the five accountable duration buckets; stopped/dead/unknown own no numeric lane",
	},
	"wakeup_aggregate_overlap.go:addWakeupAggregateStateValue#2": {
		missing: "stopped,dead,unknown",
		why:     "projected aggregate wire has only the five accountable duration buckets; stopped/dead/unknown own no numeric lane",
	},
}

// threadStateSwitchSiteGolden pins every consumer switch's handled member set
// (universe order) and default marker: "<members>" or "<members>|default".
// Deleting a case is red HERE even when the switch carries a default.
var threadStateSwitchSiteGolden = map[string]string{
	// Frame, dependency and paired-workbench views. The two explicit
	// defaults leave unaccounted time outside measured states.
	"dependency_mechanisms.go:measureGCDependencyWork#1":             "s_sleep,d_sleep,io_wait",
	"frame_blocking_diagnosis.go:MeasureFrameBlockingDiagnosis#1":    "running,runnable,s_sleep,d_sleep,io_wait|default",
	"frame_delay_account.go:FrameDelaySections#1":                    "running,runnable,s_sleep,d_sleep,io_wait",
	"frame_lock_work.go:measureLockWorkInstance#1":                   "running,runnable",
	"frame_operations.go:frameOperations#1":                          "running,s_sleep,d_sleep,io_wait",
	"paired_frame_spans.go:measurePairedFrameLockWait#1":             "s_sleep,d_sleep,io_wait",
	"paired_frame_spans.go:measurePairedFrameLockWait#2":             "running,runnable,s_sleep,d_sleep,io_wait",
	"storage_sync.go:measureStorageSync#1":                           "s_sleep,d_sleep,io_wait",
	"wait_contribution.go:dependencyWaitAccount#1":                   "s_sleep,d_sleep,io_wait",
	"wait_contribution.go:dependencyWaitAccount#2":                   "running,runnable,s_sleep,d_sleep,io_wait",
	"workbench_frame_difference.go:MeasureWorkbenchPairedEvidence#1": "running,runnable,s_sleep,d_sleep,io_wait|default",

	// Profile groups only waiting states; all other states remain in the
	// shared complete state account, never reclassified as sleeps.
	"process_profile.go:processProfileSleepGroups#1":      "s_sleep,d_sleep,io_wait|default",
	"process_profile_validation.go:ValidProcessProfile#1": "s_sleep,d_sleep,io_wait|default",
	// Business-instance state integration handles every known physical lane;
	// unknown intervals explicitly remain in the unclassified remainder.
	"trace_marker_tree_states.go:owner#1": "running,runnable,s_sleep,d_sleep,io_wait,stopped,dead,unknown",
	// IO-CAL-1 (2026-08-17): an exact request-completion wake may price a
	// response wait only when the issuer actually switched out in an S/D
	// scheduler state. Runnable/running and terminal/unknown states are not
	// IO-wait admission signals; the default arm rejects them fail-closed.
	"block_pairing.go:blockIOIssuerWaitState#1": "s_sleep,d_sleep|default",
	"query.go:computeOffCPUStats#1":             "runnable,s_sleep,d_sleep,io_wait",
	"query.go:computeOffCPUStats#2":             "runnable,s_sleep,d_sleep,io_wait",
	"query.go:computeOffCPUStats#3":             "runnable,s_sleep,d_sleep,io_wait",
	"query.go:computeOffCPUStats#4":             "runnable,s_sleep,d_sleep,io_wait",
	"query.go:threadTimelineForTarget#1":        "running|default",
	"query.go:addStateChurnInterval#1":          "running,runnable,s_sleep,d_sleep,io_wait",
	"query.go:stateChurnNextStep#1":             "running,runnable,s_sleep,d_sleep,io_wait|default",
	"query.go:stateChurnNextStepKind#1":         "running,runnable,s_sleep,d_sleep,io_wait|default",
	"query.go:stateDrilldownRecommendedViews#1": "running,runnable,s_sleep,d_sleep,io_wait|default",
	"query.go:stateDrilldownNeedsWakeupChain#1": "s_sleep,d_sleep,io_wait|default",
	"query.go:applySemanticTraceSpanState#1":    "running,runnable,s_sleep,d_sleep,io_wait",
	"query.go:actualAggregateBlockingMs#1":      "running,runnable,s_sleep,d_sleep,io_wait|default",
	// Scheduling inversion gating applies only to runnable/running. D/IO
	// aggregates keep their full typed blocking caliber.
	"query.go:aggregateRootCauseIsPrioritySensitive#1": "running,runnable|default",
	"query.go:stateChurnRootCauseType#1":               "running,runnable,s_sleep,d_sleep,io_wait|default",
	"query.go:computeSupplyDominantState#1":            "running,runnable|default",
	// GAP-B2 (§13.3(b), 2026-07-25): the VS-1 admission switch — s_sleep arm
	// unchanged, d_sleep arm gated on the members' timer closed-set callers,
	// every other dominant state returns (default arm).
	"query.go:detectPeriodicWakeupSource#1": "s_sleep,d_sleep|default",
	// AUD-04(b) (§14.5, 2026-07-25): the pacing admission if-chain became a
	// two-case switch (S direct / D∧timer only); the ineligible states ride
	// the fall-through ledger declaration.
	"query.go:findBinderWaitsForChain#1":           "s_sleep,d_sleep",
	"query.go:rootCauseItemHasDStateOrIO#1":        "d_sleep,io_wait|default",
	"query.go:rootCauseItemHasRunnableOrRunning#1": "running,runnable|default",
	// B7-T2 exact cross-publication identity admits runnable plus D/IO seats
	// whose rank carrier holds the validated all-or-nothing close-site segment
	// inventory. Running/S remain fail-open; equal scalar/hull evidence is
	// insufficient.
	"state_account_identity.go:rootCauseRankStateIntervals#1":    "runnable,d_sleep,io_wait",
	"state_account_identity.go:rootCauseRankStateAccountValue#1": "runnable,d_sleep,io_wait",
	// HMC376: the measured-account identity is price-independent, so it reads
	// all five accounting lanes (the copied wakeup-impact inventory covers
	// running/S too); the hash itself still refuses any inexact inventory.
	"state_account_identity.go:rootCauseRankMeasuredStateAccountIdentity#1": "running,runnable,s_sleep,d_sleep,io_wait",
	"query.go:summarizeThreadStateBreakdown#1":                              "running,runnable,s_sleep,d_sleep,io_wait",
	// ANSWERFACE-1 件2 (§29.140 G6, 2026-07-19): the boundary-fold lane-token
	// mapping — stopped/dead/unknown own no account lane (§7.11 B-1) and fall
	// through the default "" arm (a boundary segment in those states is never
	// disclosed as a lane fold because the account never booked it).
	"target_window_state_account.go:windowStateAccountLane#1": "running,runnable,s_sleep,d_sleep,io_wait|default",
	// B1607a: independent full-target S/D/IO inventory. Running/runnable
	// provide a measurable non-sleep control, not a sleep row. The default
	// preserves stopped/dead/unknown as outside this five-state account;
	// an otherwise unavailable timeline must not manufacture measured zero.
	"target_window_sleep_inventory.go:buildTargetWindowSleepInventory#1": "running,runnable,s_sleep,d_sleep,io_wait|default",
	"query.go:expandChain#1":                         "running,runnable,s_sleep,d_sleep,io_wait|default",
	"query.go:summarizeWakeupCausalImpact#1":         "running,runnable,s_sleep,d_sleep,io_wait",
	"query.go:actualCausalImpactBlockingMs#1":        "running,runnable,s_sleep,d_sleep,io_wait|default",
	"query.go:WakeupCausalImpactEffectiveImpactMs#1": "running,runnable,s_sleep,d_sleep,io_wait|default",
	// Aggregate closed-matrix projection mirrors the participating lanes. A
	// non-periodic s_sleep aggregate is ordinary dependency context, so the
	// default arm deliberately returns zero for it.
	"query.go:WakeupCausalAggregateEffectiveImpactMs#1":          "running,runnable,d_sleep,io_wait|default",
	"query.go:interestingIntervals#1":                            "running,runnable,s_sleep,d_sleep,io_wait|default",
	"stream_search.go:addStreamStateClusterInterval#1":           "running,runnable,s_sleep,d_sleep,io_wait",
	"thread_state_universe.go:stateChurnOpenIneligible#1":        "stopped,dead,unknown",
	"thread_state_universe.go:dominantStateFromLanes#1":          "running,runnable,s_sleep,d_sleep,io_wait",
	"thread_state_universe.go:dominantStateIsDStateOrIOWait#1":   "d_sleep,io_wait",
	"thread_state_universe.go:rootTypeForDominantState#1":        "running,runnable,s_sleep,d_sleep,io_wait|default",
	"wakeup_aggregate_overlap.go:addWakeupAggregateStateValue#1": "running,runnable,s_sleep,d_sleep,io_wait",
	"wakeup_aggregate_overlap.go:addWakeupAggregateStateValue#2": "running,runnable,s_sleep,d_sleep,io_wait",
	// RSPA (§29.61.10, 2026-07-14): the chain-lane seat-presence fork of the
	// re-anchoring pass — runnable vs D-family presence decides the case A/B
	// migration form; every other dominant state is no chain seat (default).
	"rank_chain_anchor_rspa.go:rspaChainSeatPresenceByPID#1": "runnable,d_sleep,io_wait|default",
	// RNB-1 D1 修复轮 (2026-07-14): the published-twin summary re-verification
	// — same family split as the presence map (runnable vs D/IO); running and
	// s_sleep dominants never mint bipartition halves, so the default arms
	// are structural no-ops.
	// WAKE-CENSUS-D 2A (§29.58.4, 2026-07-13): the census exit-state
	// classifier — sleep vs D-family exits get their typed split columns;
	// every other member (running/runnable/stopped/dead/unknown) folds into
	// the honest other/unclassified bucket via the default arm.
	"wakeup_edge_census.go:wakeupExitStateBucket#1": "s_sleep,d_sleep,io_wait|default",
	// ONCHAIN-3c (2026-07-19): the bare-census-edge D/IO seat admission fork —
	// only D-family dominants are D/IO state seats; every other dominant on a
	// d_state_or_io_wait/io_wait-typed row is a shape this pass must not
	// touch (default = skip, fail closed). HMC377 E2: the per-seat conversion
	// moved into its own function (same fork, same members).
	"rank_share_claims.go:rspaChainSeatFamily#1":                         "runnable,d_sleep,io_wait|default",
	"rank_state_edge_anchor.go:anchorStateSeatInsideDependencyWindows#1": "d_sleep,io_wait|default",
	// HMC377 E2 (owner ruling 2026-11-18): the target's typed waits that can
	// be ended by another thread's wakeup — S sleep, D and IO wait. Running /
	// ready / stopped / dead / unknown intervals close no wait (default = no
	// dependency window).
	"target_wait_dependency.go:attachTargetWaitDependencyWindows#1": "s_sleep,d_sleep,io_wait|default",
}

func TestThreadStateSwitchConsumerCoverage(t *testing.T) {
	sites := collectThreadStateSwitchSites(t)
	if len(sites) == 0 {
		t.Fatal("no ThreadState consumer switches matched — the pin is checking nothing; update the scan alongside the refactor")
	}

	// Golden direction: exact handled-set + default-marker parity.
	got := map[string]string{}
	for _, site := range sites {
		got[site.key] = renderThreadStateMembers(site.handled) + map[bool]string{true: "|default", false: ""}[site.hasDefault]
	}
	if !reflect.DeepEqual(got, threadStateSwitchSiteGolden) {
		var lines []string
		for key, value := range got {
			lines = append(lines, fmt.Sprintf("\t%q: %q,", key, value))
		}
		sort.Strings(lines)
		t.Errorf("consumer switch sites drifted from threadStateSwitchSiteGolden — review EVERY change (a lost case is a silent misclassification), then update the golden. Current scan:\n%s", strings.Join(lines, "\n"))
	}

	// Universe direction: every no-default switch must handle or explicitly
	// ledger every universe member.
	for _, site := range sites {
		decl, hasDecl := threadStateSwitchFallthroughLedger[site.key]
		if site.hasDefault {
			if hasDecl {
				t.Errorf("%s (%s): has an explicit default AND a fall-through ledger entry — remove the stale ledger row", site.key, site.pos)
			}
			continue
		}
		declared := map[ThreadState]bool{}
		if hasDecl {
			for _, name := range strings.Split(decl.missing, ",") {
				member := ThreadState(strings.TrimSpace(name))
				if !threadStateUniverseHas(member) {
					t.Errorf("%s: ledger declares unknown member %q", site.key, name)
					continue
				}
				if site.handled[member] {
					t.Errorf("%s (%s): ledger declares %q as fall-through but the switch HANDLES it — stale ledger row", site.key, site.pos, member)
				}
				declared[member] = true
			}
		}
		for _, member := range threadStateUniverse {
			if site.handled[member] || declared[member] {
				continue
			}
			t.Errorf("%s (%s): universe member %q is neither handled nor declared as deliberate fall-through — add the case or a threadStateSwitchFallthroughLedger declaration with rationale", site.key, site.pos, member)
		}
	}

	// Ledger hygiene: no orphan entries for vanished sites.
	known := map[string]bool{}
	for _, site := range sites {
		known[site.key] = true
	}
	for key := range threadStateSwitchFallthroughLedger {
		if !known[key] {
			t.Errorf("threadStateSwitchFallthroughLedger entry %q matches no scanned switch — remove or rekey it", key)
		}
	}
}

func threadStateUniverseHas(member ThreadState) bool {
	for _, m := range threadStateUniverse {
		if m == member {
			return true
		}
	}
	return false
}

func renderThreadStateMembers(handled map[ThreadState]bool) string {
	var parts []string
	for _, member := range threadStateUniverse {
		if handled[member] {
			parts = append(parts, string(member))
		}
	}
	return strings.Join(parts, ",")
}

// threadStateMemberFromExpr extracts the ThreadState named by one expression:
// a bare State* identifier or a string(State*) conversion. Shared by the
// switch-case lane, the comparison lane and the compute-supply mint witness.
func threadStateMemberFromExpr(expr ast.Expr) (ThreadState, bool) {
	identToState := map[string]ThreadState{
		"StateRunning":  StateRunning,
		"StateRunnable": StateRunnable,
		"StateSSleep":   StateSSleep,
		"StateDSleep":   StateDSleep,
		"StateIOWait":   StateIOWait,
		"StateStopped":  StateStopped,
		"StateDead":     StateDead,
		"StateUnknown":  StateUnknown,
	}
	switch e := expr.(type) {
	case *ast.Ident:
		state, ok := identToState[e.Name]
		return state, ok
	case *ast.CallExpr:
		fn, ok := e.Fun.(*ast.Ident)
		if !ok || fn.Name != "string" || len(e.Args) != 1 {
			return "", false
		}
		arg, ok := e.Args[0].(*ast.Ident)
		if !ok {
			return "", false
		}
		state, ok := identToState[arg.Name]
		return state, ok
	}
	return "", false
}

func collectThreadStateSwitchSites(t *testing.T) []threadStateSwitchSite {
	t.Helper()
	caseExprState := threadStateMemberFromExpr

	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	sort.Strings(names)
	var sites []threadStateSwitchSite
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ordinal := 0
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				sw, ok := n.(*ast.SwitchStmt)
				if !ok {
					return true
				}
				handled := map[ThreadState]bool{}
				hasDefault := false
				for _, stmt := range sw.Body.List {
					clause, ok := stmt.(*ast.CaseClause)
					if !ok {
						continue
					}
					if clause.List == nil {
						hasDefault = true
						continue
					}
					for _, expr := range clause.List {
						if state, ok := caseExprState(expr); ok {
							handled[state] = true
						}
					}
				}
				if len(handled) == 0 {
					return true
				}
				ordinal++
				sites = append(sites, threadStateSwitchSite{
					key:        fmt.Sprintf("%s:%s#%d", name, fn.Name.Name, ordinal),
					pos:        fset.Position(sw.Pos()).String(),
					handled:    handled,
					hasDefault: hasDefault,
				})
				return true
			})
		}
	}
	return sites
}

// ---- comparison lane (TSH review F3b) --------------------------------------

// threadStateComparisonSite aggregates, per enclosing function, every ==/!=
// comparison whose operand names a ThreadState member.
type threadStateComparisonSite struct {
	key     string // file:enclosingFunc
	pos     string // first comparison position
	members map[ThreadState]bool
	count   int // number of ==/!= expressions naming a member
}

// threadStateComparisonSiteGolden pins the per-function comparison surface:
// "<members in universe order>#<comparison count>". Registered from the real
// AST scan (comments are invisible here — the review's grep count included a
// doc-comment line, TSH F8); tampering one member or adding/removing a
// comparison is a drift that must be reviewed against §7.11 B-1 semantics.
var threadStateComparisonSiteGolden = map[string]string{
	// Frame and dependency filters distinguish sleep-only handoff, full
	// wait classes, and execution on a known CPU. Pin each predicate set.
	"buffer_wait.go:collectBufferWaits":                            "s_sleep,d_sleep,io_wait#3",
	"frame_blocking_work.go:blockingWaitMarker":                    "running#2",
	"frame_joint_analysis.go:frameDelegatedSleep":                  "s_sleep#1",
	"frame_joint_analysis.go:frameJointCandidates":                 "s_sleep#1",
	"frame_joint_analysis.go:jointStateTotals":                     "unknown#1",
	"frame_lock_work.go:CollectFrameLockWork":                      "s_sleep,d_sleep,io_wait#3",
	"frame_lock_work.go:measureLockWorkInstance":                   "unknown#1",
	"harmony_fine_render.go:harmonyFineRenderMarkers":              "running,runnable,s_sleep,d_sleep,io_wait#5",
	"network_mechanisms.go:measureNetworkMechanisms":               "running,s_sleep,d_sleep,io_wait#4",
	"paired_frame_spans.go:measurePairedFrameLockWait":             "io_wait,unknown#3",
	"scheduler_mechanisms.go:measureSchedulerMechanisms":           "running#1",
	"wait_contribution.go:shortWaitPeerImpacts":                    "s_sleep#1",
	"workbench_frame_difference.go:MeasureWorkbenchPairedEvidence": "d_sleep#1",

	"cpu_occupancy.go:computeIdleRunnableMismatchMs": "runnable#1",
	// §29.27② (COV-4, 2026-07-11): the four-state account's deterministic-
	// running intersection selects the target's RUNNING intervals only —
	// semantic-span wall clock outside running never counts as 确定性工作.
	// 复核 A-1 (2026-07-11): + the S-opened selection of the SleepIOWaitMs
	// refinement (S sleeps pairing iowait>0 blocked_reason markers; the
	// interval stays S — single attribution, no lane reclassifies).
	"target_window_state_account.go:buildTargetWindowStateAccount": "running,s_sleep#2",
	// B766 (2026-08-13): the target-owned per-CPU roster selects only RUNNING
	// intervals from the already-built target timeline.  Runnable/off-CPU and
	// every sleep family remain outside CPU occupancy by construction.
	"target_window_state_account.go:stampTargetWindowCPURunningRoster": "running#1",
	// EVAL-B1-R10 (2026-07-30): the typed target-window occurrence roster
	// publishes only the two blocking lanes plus Harmony's S+iowait overlay.
	// This is an evidence carrier, not a second state-account calculation.
	"target_window_state_account.go:targetWindowWaitOccurrences": "s_sleep,d_sleep,io_wait#3",
	// B1607b's independent Binder account enumerates the existing S/D/IO
	// population without assigning a new scheduler state. A closure additionally
	// requires the physical opening switch-out to carry S or D; IO remains the
	// original D-derived refinement, never a newly inferred state from Binder.
	"target_window_binder_wait_inventory.go:binderInventorySleep":            "s_sleep,d_sleep,io_wait#3",
	"target_window_binder_wait_inventory.go:binderInventoryClosedOccurrence": "s_sleep,d_sleep#2",
	// P0-E §20 merge caliber + §20.2 deficit attribution (2026-07-07): the
	// exported effective helpers now use exhaustive state switches pinned by
	// the switch-site census; the remaining explicit comparisons stay below.
	// B1638b2a (2026-09-09): the second comparison records whether the
	// already-booked native contribution is IO in its source descriptor.
	// It does not reclassify a state or change duration/summary eligibility;
	// the existing D -> IO marker judgement and five-state sums are unchanged.
	"query.go:addStateChurnInterval": "d_sleep,io_wait#2",
	// A1 bounded continuation (§12.3-5): the peer's own dominant state gates
	// whether it was itself sleep-blocked (→ name its single direct blocker).
	"query.go:buildCriticalBlockingPeerChain": "s_sleep#1",
	// RSPA (§29.61.10, 2026-07-14): the M-D one-seat closure predicate
	// (rspaSuppressChainDIOSeat) gates on the two D-family dominant states —
	// only a migrated pid's chain-lane D/IO rank seat yields to the clipped
	// §29.50.5 partition seats; every other dominant state keeps minting.
	// ELIM-SELF-FIX 件1 (2026-07-15): renamed to the cache-aware body; the
	// fourth comparison is the ORD single-seat closure's depth-0 running arm.
	"query.go:buildRootCauseRankFromWithCache": "running,d_sleep,io_wait#4",
	// ELIM-SELF-FIX 件1: the self running fold seat filters the target's
	// window timeline to RUNNING intervals before the R5 fold.
	"rank_self_running_fold.go:mintSelfRunningSupplyFoldDeficitSeat": "running#1",
	// HMC377 own-work pricing: a chain window that is the analysed thread
	// itself RUNNING is its own execution, never an overlap that prices its
	// own span; and the own-work on-CPU share reads the thread's RUNNING
	// intervals from the same timeline as the self running seat.
	"rank_family_fold.go:semanticChainWindowIsTargetExecution": "running#1",
	"rank_own_work.go:targetRunningIntervalsForRank":           "running#1",
	"query.go:buildStateDrilldownPlanForTarget":                "s_sleep#1",
	// Runnable rank rows now carry their exact segment inventory. Chain-lane
	// admission intersects that inventory, never a multi-segment hull.
	"query.go:chainContextForRootCauseItem": "runnable#1",
	// Exact sched_migrate_task handling splits only an open RUNNABLE wait;
	// sleeping/d-state lanes cannot acquire CPU attribution from migration.
	// The eighth runnable comparison stamps the exact interval inventory at
	// the same close site. Cross-source heads now fail closed as a whole before
	// this consumer, so no extra runnable-only provenance branch remains.
	// HULL-CRED (§29.104 终判③, 2026-07-17): comparisons 9-10 route the D/IO
	// buckets' exact segment inventory at the SAME ledger close site
	// (ThreadDuration.dioIntervals — the keep-⛓ credential input; runnable's
	// inventory precedent, one comparison per D-family state).
	"query.go:computeOffCPUStats": "runnable,s_sleep,d_sleep,io_wait#10",
	// GAP-B2 (§13.3(b), 2026-07-25): detectPeriodicWakeupSource left this
	// golden — its former `!=s_sleep` comparison became the two-case
	// admission switch pinned in threadStateSwitchSiteGolden (s_sleep arm
	// unchanged; d_sleep arm gated on the members' timer closed-set callers).
	// Opening-side blocked_reason provenance may cross a time-window head only
	// while the checkpoint proves that the same typed D slice remains open.
	"query.go:blockedReasonHeadCarryCaveats": "d_sleep#1",
	"query.go:blockedReasonHeadCarryEvents":  "d_sleep#1",
	// Blocked-reason identity is audited for both D intervals (direct state
	// refinement) and S intervals (target-window IO-wait overlay). Only D can
	// be reclassified; the second D comparison is the explicit mutation gate.
	"query.go:enrichBlockedReasonIntervalsWithSelection": "s_sleep,d_sleep#3",
	"query.go:enrichRootCauseRankWithScheduler":          "running,runnable#3",
	"query.go:enrichStateChurnWithCPUPressure":           "runnable#1",
	// P9 (§29.42 案1, 2026-07-12): the write-off audit selects the SAME
	// sleep-family node population findBinderWaitsForChain scans — the two
	// predicates are deliberately byte-identical (a node the audit skips
	// could never be a binder-wait candidate).
	"binder_attribution.go:buildBinderAttributionAudit": "s_sleep,d_sleep,io_wait#3",
	// GAP-B2 (§13.3(a), 2026-07-25): comparisons 4-5 are the decoupled pacing
	// admission — s_sleep segments are directly eligible, d_sleep segments
	// only through the timer closed-set credential; io_wait and non-timer D
	// keep the legacy binder-write-off-only route (the audit twin above
	// still scans the same three-state node population).
	// AUD-04(b) (§14.5, 2026-07-25) evolution: the two pacing-admission
	// comparisons moved into the two-case switch (switch-site golden twin);
	// the remaining three comparisons are the sleep-family node population
	// skip the audit twin above scans byte-identically.
	"query.go:findBinderWaitsForChain": "s_sleep,d_sleep,io_wait#3",
	// AUD-04(a) (§14.5, 2026-07-25): the pacing-credential discount stamps
	// d_sleep impacts only (one membership comparison; io_wait and every
	// other state keep their bytes).
	"query.go:applyPacingTimerDiscounts": "d_sleep#1",
	"query.go:interestingIntervals":      "running#1",
	"query.go:isFragmentedSleepChurn":    "s_sleep#1",
	// CHAIN-BUDGET (user ruling 2026-07-18, 候选域钉死): the extra-expansion
	// candidate domain is the node window's typed S-sleep segment set —
	// wakeup edges terminate sleep by definition; running/runnable never
	// recurse (no inbound edge), D state is the FIX-3b closed-credential
	// scope. One S-sleep membership comparison, same predicate family as the
	// isIntermediateSleep* trio.
	"query.go:registerExtraCandidates":      "s_sleep#1",
	"query.go:isIntermediateSleepAggregate": "s_sleep#1",
	"query.go:isIntermediateSleepImpact":    "s_sleep#1",
	"query.go:offCPUIntervalsFromState":     "runnable#1",
	// R5 (§29.88.3/§29.88.12 单基准, 2026-07-15): the gated lane's running
	// component is the unified conversion deficit handed in by the caller;
	// the function itself only sums RUNNABLE intervals in full (one
	// comparison — the former running/runnable switch retired with the
	// downstream-consumer algorithm).
	"query.go:priorityInversionGatedMs": "runnable#1",
	// DSTATE-REFINE arm a (CAL-1 件③, 2026-07-12): the D-family segment
	// verdict moved into offCPUDStateVerdictForQuery (one lookup returning
	// isIOWait + marker coverage + caller); offCPUStateIsIOWait delegates
	// and no longer compares states itself.
	"query.go:offCPUDStateVerdictForQuery": "d_sleep,io_wait#2",
	// Formal WindowStats D/IO ownership partitions mutually-exclusive IOWait
	// and non-IO D-state members before folding one per-thread account.
	// 件③: the refined-D proof scans the D-ledger members (state==d_sleep)
	// for coverage/caller aggregation beside the two IOWait partitions.
	// §29.50.5 (v5 P1 批 件②, 2026-07-13): the per-seat mint body factored
	// into mintRootCauseDIOStateSeat so one thread can mint cause seats +
	// remainder — the three comparisons moved with it verbatim (the outer
	// grouping in rootCauseDIOStateFamilyItems no longer compares states).
	// ONCHAIN-3c (2026-07-19): +1 — the true-segment pushdown partitions the
	// SAME validated segments by owning ledger state (iowait vs D bucket) for
	// the per-state edge-boundary bisection carriers (exact split, 禁摊派).
	"query.go:mintRootCauseDIOStateSeat": "d_sleep,io_wait#4",
	// The closed aggregate effective accessor now owns one former duplicated
	// running-state branch; the constructor retains only its raw-display case.
	"query.go:rootCauseItemFromCausalImpactRole": "running#2",
	// RSPA (§29.61.10, 2026-07-14): the re-anchoring pass gates the
	// scheduler_latency/low_frequency satellite arm on the runnable dominant
	// state (one comparison; the formal-seat arms fork on the type token).
	// HMC377 fix round 4 (2026-11-19): the pass body moved unchanged into
	// reanchorOnChainStateSeatsCarried (the rank build carries the
	// unwalked-share decisions between its two passes); the stand-alone
	// reanchorOnChainStateSeats wrapper compares no state.
	"rank_chain_anchor_rspa.go:reanchorOnChainStateSeatsCarried": "runnable#1",
	// XLANE-1 件1 (§29.104.2, 2026-07-15): the chain-lane runnable-seat
	// interval collector keys on the SAME runnable dominant-state
	// discriminator as rspaChainSeatPresenceByPID (reviewed: a satellite's
	// physical-intersection witness reads only runnable-family chain seats).
	"rank_chain_anchor_rspa.go:rspaChainRunnableSeatWindowsByPID": "runnable#1",
	// HMC377 R-377-4 (2026-11-19): the represented-account owner index reads
	// the SAME runnable dominant-state discriminator as
	// rspaChainSeatPresenceByPID (reviewed: only a runnable-family chain seat
	// can represent a thread's ready time inside its dependency windows).
	"rank_chain_anchor_rspa.go:rspaChainRunnableSeatIndexByPID": "runnable#1",
	// HMC377 fix round 3 (2026-11-19): the unwalked-share ledger's family
	// predicate — the ready family (runnable) and the blocked family
	// (d_sleep, io_wait) of a row's published value channels, the same
	// partition rspaChainSeatPresenceByPID keys on (reviewed: one owner per
	// thread and state family; it replaces the round-2 satellite witness
	// rspaInsideWaitRunnableSeatWindowsByPID, retired with its snapshot).
	"rank_chain_anchor_unwalked_wait.go:rspaUnwalkedFamilyRow": "runnable,d_sleep,io_wait#3",
	// LEVELMERGE-1 件2 (2026-07-18): the gated-share split selects the
	// NON-inversion runnable chain aggregate as the claimed-against seat on
	// the same runnable dominant-state discriminator (one comparison; the
	// claimant arm forks on the priority_inversion_candidate type token).
	"rank_levelmerge_split.go:splitAggregateGatedRunnableShare": "runnable#1",
	// ONCHAIN-3c (2026-07-19): the bare-census-edge runnable-seat admission
	// and the R4-mirror inversion arm each read the runnable dominant-state
	// discriminator once (the D/IO arm forks on the dominant-state switch
	// pinned in the switch golden). HMC377 E2: moved with the per-seat
	// conversion into its own function.
	"rank_state_edge_anchor.go:anchorStateSeatInsideDependencyWindows": "runnable#2",
	"query.go:rootCauseItemIsRunnableCaliber":                          "runnable#2",
	"query.go:rootCauseItemIsRunningCaliber":                           "running#2",
	"query.go:schedulerHeadCoverageForWindow":                          "dead,unknown#2",
	"query.go:stateDrilldownNeedsRecursiveChainForSource":              "runnable#1",
	"query.go:stateDrilldownNeedsWakeupChainForSource":                 "s_sleep#1",
	"query.go:stateDrilldownRecommendedViewsForSource":                 "s_sleep#1",
	// Priority-point authority separately filters relation-qualified RUNNING
	// and RUNNABLE slices before feeding their existing impact formulas. These
	// six comparisons are typed state dispatch, not heuristic admission.
	// GAP-B2 (§13.7 wire, 2026-07-25): the seventh comparison is the d_sleep
	// dominant gate that stamps the occurrence's typed blocked-reason caller
	// (DFamilyBlockedCaller) — the D∧timer credential source.
	"query.go:summarizeWakeupCausalImpact":                 "running,runnable,d_sleep#6",
	"query.go:wakeupCausalImpactUsesCompositePrioritySeat": "running,runnable#2",
	"query.go:threadTimelineForTarget":                     "dead,unknown#2",
	"query.go:traceCompletenessCaveats":                    "s_sleep#1",
	// Window-head sched_migrate_task carry updates CPU attribution only for a
	// precisely recovered RUNNABLE checkpoint. blocked_reason records compact
	// opening-side provenance only on an already-open D slice; it never mutates
	// the scheduler state.
	"scheduler_head_snapshot.go:applySchedulerHeadBlockedFailure":    "d_sleep#1",
	"scheduler_head_snapshot.go:applySchedulerHeadBlockedOverflow":   "d_sleep#3",
	"scheduler_head_snapshot.go:applySchedulerHeadEvent":             "running,runnable,d_sleep,dead#5",
	"scheduler_head_snapshot.go:recordSchedulerHeadBlockedCandidate": "d_sleep#1",
	"scheduler_order.go:observe":                                     "dead#1",
	// blocked_reason streaming defers a PID only after a D-family segment is
	// pending, and retains an opening-side marker only while that same PID is
	// currently D. Both comparisons are exact typed-state resource gates.
	// Candidate-set truncation at a pre-window opening marker must fan out to
	// every contemporaneous open D slice; this sixth comparison is the exact
	// stream/index parity gate, not a new state classification authority.
	"stream_search.go:StreamStateCluster":            "d_sleep#6",
	"stream_search.go:addStreamStateClusterInterval": "d_sleep#1",
	"thread_identity.go:resolvePIDThread":            "dead#1",
	// observeAll/observeAllForPIDSet are now thin selector wrappers around the
	// one lifecycle mutation authority. Keep the typed-state pin on that shared
	// implementation so neither caller can drift independently.
	"thread_incarnation_guard.go:observeAllEligible":         "dead#1",
	"thread_incarnation_guard.go:schedulerLifecycleResetPID": "dead#1",
	// CAP-2 THERM (§28.5-T7, 2026-07-09): the dominant-running-cluster walk
	// filters to RUNNING slices — same membership semantics as the fold loop
	// below (running wall attribution; reviewed, not a misclassification).
	"supply_fold.go:applyGovernanceCapDisclosure":               "running#1",
	"supply_fold.go:supplyFoldRunningIntervals":                 "running#1",
	"thread_state_universe.go:stateChurnWakeupReopenIneligible": "running,runnable#2",
	// Marker-local clipping may inherit a proven physical state at its head,
	// but must never upgrade an unclassified interval to a recovered head.
	// This exact unknown-state exclusion affects coverage, not state membership.
	"trace_span_scheduler.go:traceSpanSchedulerTimeline": "unknown#1",
	// S-state IO refines the sleep lane; it never adds a second duration.
	"trace_marker_tree_states.go:owner": "s_sleep#1",
	// HMC-08.4 member witnesses add two precise Runnable comparisons:
	// a retained sched_switch must actually open R/R+ for this TID, and a
	// checkpoint must still be Runnable. These publish endpoint provenance
	// only; they do not classify states or change the accepted interval census.
	"scheduler_concurrency_collect.go:runnable": "runnable#2",
}

func TestThreadStateComparisonConsumerCoverage(t *testing.T) {
	sites := collectThreadStateComparisonSites(t)
	if len(sites) == 0 {
		t.Fatal("no ThreadState comparison expressions matched — the pin is checking nothing; update the scan alongside the refactor")
	}
	total := 0
	got := map[string]string{}
	for _, site := range sites {
		got[site.key] = fmt.Sprintf("%s#%d", renderThreadStateMembers(site.members), site.count)
		total += site.count
	}
	if total == 0 {
		t.Fatal("comparison lane matched zero expressions — sentinel")
	}
	if !reflect.DeepEqual(got, threadStateComparisonSiteGolden) {
		var lines []string
		for key, value := range got {
			lines = append(lines, fmt.Sprintf("\t%q: %q,", key, value))
		}
		sort.Strings(lines)
		t.Errorf("ThreadState comparison sites drifted from threadStateComparisonSiteGolden — review EVERY change (a tampered member is a silent misclassification), then update the golden. Current scan:\n%s", strings.Join(lines, "\n"))
	}
}

func collectThreadStateComparisonSites(t *testing.T) []threadStateComparisonSite {
	t.Helper()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	sort.Strings(names)
	var sites []threadStateComparisonSite
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			site := threadStateComparisonSite{
				key:     fmt.Sprintf("%s:%s", name, fn.Name.Name),
				members: map[ThreadState]bool{},
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				bin, ok := n.(*ast.BinaryExpr)
				if !ok || (bin.Op != token.EQL && bin.Op != token.NEQ) {
					return true
				}
				matched := false
				for _, operand := range []ast.Expr{bin.X, bin.Y} {
					if state, ok := threadStateMemberFromExpr(operand); ok {
						site.members[state] = true
						matched = true
					}
				}
				if matched {
					site.count++
					if site.pos == "" {
						site.pos = fset.Position(bin.Pos()).String()
					}
				}
				return true
			})
			if site.count > 0 {
				sites = append(sites, site)
			}
		}
	}
	return sites
}

// ---- compute-supply mint witness (TSH review F4) ---------------------------

// TestComputeSupplyMintProductionWitness pins the compute-supply DominantState
// production path: computeSupplySummaries mints ComputeSupplySummary.State via
// add(td, string(State*)) — those wire words flow through
// computeSupplyDominantState's verbatim passthrough into
// RootCauseRankItem.DominantState (root_cause_rank compute-supply lane). The
// witness (a) AST-pins the mint sites to typed string(State*) conversions of
// dominant-lane members with an exact mint-set golden (a raw literal or an
// off-lane member is red), and (b) behavior-checks the passthrough so every
// minted word survives to the published DominantState unchanged.
func TestComputeSupplyMintProductionWitness(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "query.go", nil, 0)
	if err != nil {
		t.Fatalf("parse query.go: %v", err)
	}
	var minted []ThreadState
	found := false
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "computeSupplySummaries" || fn.Body == nil {
			continue
		}
		found = true
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			ident, ok := call.Fun.(*ast.Ident)
			if !ok || ident.Name != "add" || len(call.Args) != 2 {
				return true
			}
			state, ok := threadStateMemberFromExpr(call.Args[1])
			if !ok {
				t.Errorf("%s: compute-supply mint passes a non-typed state argument — mint only string(State*) dominant-lane tokens (TSH F4)", fset.Position(call.Args[1].Pos()))
				return true
			}
			minted = append(minted, state)
			return true
		})
	}
	if !found {
		t.Fatal("computeSupplySummaries not found in query.go — the mint witness is checking nothing; update the scan alongside the refactor")
	}
	wantMints := []ThreadState{StateRunnable, StateRunning}
	if !reflect.DeepEqual(minted, wantMints) {
		t.Fatalf("compute-supply mint set drifted: got %v want %v (a new mint lane must extend the dominant-lane/state-kind universes in the same change)", minted, wantMints)
	}
	laneSet := map[ThreadState]bool{}
	for _, lane := range threadStateDominantLanes {
		laneSet[lane] = true
	}
	for _, state := range minted {
		if !laneSet[state] {
			t.Errorf("compute-supply mints %q which is NOT a dominant-lane member — RootCauseRankItem.DominantState would carry an unregistered word", state)
		}
		if got := computeSupplyDominantState(ComputeSupplySummary{State: string(state)}); got != string(state) {
			t.Errorf("computeSupplyDominantState(%q) = %q — the verbatim passthrough to RootCauseRankItem.DominantState changed", state, got)
		}
	}
	// The default branch is a TrimSpace passthrough by design; the minted
	// canonical words must ALSO pass through the canonical cases unchanged
	// when padded, exactly as the historical switch behaved.
	if got := computeSupplyDominantState(ComputeSupplySummary{State: "  " + string(StateRunnable) + " "}); got != string(StateRunnable) {
		t.Errorf("computeSupplyDominantState should trim+canonicalize the runnable mint, got %q", got)
	}
}
