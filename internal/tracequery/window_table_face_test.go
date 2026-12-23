package tracequery

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/attachment"
)

// Every Query field is either a face input (kept in windowFaceQuery, under its
// exported spelling) or removed with its read-site proof (window_table_face.go).
// A new Query field fails here until it is classified: by default it would be
// silently dropped from the key, which could equate two different faces.
func TestWindowFaceQueryClassifiesEveryQueryField(t *testing.T) {
	removed := map[string]bool{
		"View": true, "IncludeWindowStats": true, "windowStatsSpecified": true,
		"MaxDepth": true, "MaxBranches": true, "MaxChainNodes": true, "ViaThread": true,
		"normalizationCaveats": true, "runCancel": true, "statsSweepProbe": true, "perfRoleContextScanProbe": true,
		"schedulerWakeCompletions": true, "chainAnchorWindowsByPID": true,
		// Not keyable: a bound raw perf record makes the key empty.
		"rawPerfRecordBinding": true,
		"statsSchedulerHead":   true,
	}
	kept := map[string]bool{}
	ft := reflect.TypeOf(windowFaceQuery{})
	for i := 0; i < ft.NumField(); i++ {
		kept[ft.Field(i).Name] = true
	}
	qt := reflect.TypeOf(Query{})
	for i := 0; i < qt.NumField(); i++ {
		name := qt.Field(i).Name
		exported := strings.ToUpper(name[:1]) + name[1:]
		switch {
		case removed[name]:
			if kept[name] || kept[exported] {
				t.Errorf("Query.%s is both removed and kept", name)
			}
		case kept[name], kept[exported]:
		default:
			t.Errorf("Query.%s is not classified for the window face key", name)
		}
	}
}

func TestHMC415PreloadedSchedulerHeadHasNoSharedWindowKey(t *testing.T) {
	q := Query{TimeStart: 1, TimeEnd: 2}
	if _, ok := windowFaceQueryOf(q); !ok {
		t.Fatal("ordinary query lost its key")
	}
	q.statsSchedulerHead = newSchedulerHeadSnapshot(q.TimeStart)
	if _, ok := windowFaceQueryOf(q); ok {
		t.Fatal("private scheduler snapshot entered a shared window key")
	}
}

// The face key names computation inputs, not the view that asked: one window,
// one target, one index give the same stats/target keys under window_stats,
// wakeup_chain (which includes WindowStats) and root_cause_rank, and the faces
// the lane-free key covers are byte-identical; a different window, target or
// face input gives a different key; chain-only parameters do not.
func TestWindowTableFacesKeyInputsNotTheAskingViewPublic(t *testing.T) {
	idx, err := BuildIndex(context.Background(), "../../eval/fixtures/real_traces/donghu_tieba_frame.systrace")
	if err != nil {
		t.Fatal(err)
	}
	base := Query{PID: 59566, TimeStart: 34579.480, TimeEnd: 34579.510, TimeStartSet: true, TimeEndSet: true, Limit: 40,
		MaxBranches: 8, MaxChainNodes: 32, TraceFlavorHint: TraceFlavorHarmonyHitrace}
	run := func(view string, edit func(*Query)) Result {
		q := base
		q.View = view
		if view == "wakeup_chain" {
			q = q.WithWindowStats(true)
		}
		if edit != nil {
			edit(&q)
		}
		return Run(idx, q)
	}
	stats := run("window_stats", nil)
	chain := run("wakeup_chain", nil)
	rank := run("root_cause_rank", nil)
	for name, r := range map[string]Result{"window_stats": stats, "wakeup_chain": chain, "root_cause_rank": rank} {
		if r.WindowStats == nil || r.WindowTableFaces().Stats == "" {
			t.Fatalf("%s: no keyed stats face: %+v", name, r.WindowTableFaces())
		}
	}
	if stats.WindowTableFaces().Stats != chain.WindowTableFaces().Stats || stats.WindowTableFaces().Stats != rank.WindowTableFaces().Stats {
		t.Fatalf("lane-free stats keys differ across views: %+v / %+v / %+v", stats.WindowTableFaces(), chain.WindowTableFaces(), rank.WindowTableFaces())
	}
	if stats.WindowTableFaces().StatsLane != chain.WindowTableFaces().StatsLane {
		t.Fatalf("window_stats and wakeup_chain share the plain lane")
	}
	if stats.WindowTableFaces().StatsView == chain.WindowTableFaces().StatsView {
		t.Fatalf("the in-flight IO key must keep the view")
	}
	enc := func(v any) string { raw, _ := json.Marshal(v); return string(raw) }
	for _, r := range []Result{chain, rank} {
		if enc(r.WindowStats.CPU) != enc(stats.WindowStats.CPU) || enc(r.WindowStats.SchedulerConcurrency) != enc(stats.WindowStats.SchedulerConcurrency) {
			t.Fatalf("a lane-free face differs between views under one key")
		}
	}
	// The target account reads the stats by lane: one lane, one key.
	if stats.WindowTableFaces().Target == "" || stats.WindowTableFaces().Target != chain.WindowTableFaces().Target {
		t.Fatalf("target keys differ across views: %+v / %+v", stats.WindowTableFaces(), chain.WindowTableFaces())
	}
	if enc(stats.NativeTargetTimeline()) != enc(chain.NativeTargetTimeline()) || enc(stats.TargetWindowStates) != enc(chain.TargetWindowStates) {
		t.Fatalf("target faces differ between views under one key")
	}
	// Chain-only parameters are not face inputs.
	deeper := run("window_stats", func(q *Query) { q.MaxBranches, q.MaxChainNodes, q.MaxDepth = 2, 8, 3 })
	if deeper.WindowTableFaces() != stats.WindowTableFaces() {
		t.Fatalf("chain-only parameters changed the face key")
	}
	// Window, target and every kept input are.
	for name, edit := range map[string]func(*Query){
		"window":             func(q *Query) { q.TimeEnd = 34579.505 },
		"target":             func(q *Query) { q.PID = 59567 },
		"limit":              func(q *Query) { q.Limit = 20 },
		"paired frame spans": func(q *Query) { q.CollectPairedFrameSpans = true },
	} {
		other := run("window_stats", edit)
		if other.WindowTableFaces().Stats == stats.WindowTableFaces().Stats {
			t.Errorf("%s: a different face input kept the stats key", name)
		}
	}
}

// The computation lane is part of the lane-keyed faces and of the target
// account (whose running-work measurement reads the lane's span families):
// root_cause_rank sweeps with its chain's anchor windows; a view that
// pre-pulls that sweep (evidence_pack) publishes the backfed anchored stats
// under the same lane; the plain sweep never shares it. A thread_timeline
// view keys its own returned timeline and an account admitted from it apart
// from a window-admitted account; a bound raw perf record leaves every face
// unkeyed; the frame bundle keys its own anchored stats and its account.
func TestWindowTableFacesKeyTheLaneTimelineAndAdmission(t *testing.T) {
	idx, err := BuildIndex(context.Background(), "../../eval/fixtures/real_traces/donghu_tieba_frame.systrace")
	if err != nil {
		t.Fatal(err)
	}
	base := Query{PID: 59566, TimeStart: 34579.480, TimeEnd: 34579.510, TimeStartSet: true, TimeEndSet: true, Limit: 40,
		MaxBranches: 8, MaxChainNodes: 32, TraceFlavorHint: TraceFlavorHarmonyHitrace}
	run := func(view string, edit func(*Query)) Result {
		q := base
		q.View = view
		if edit != nil {
			edit(&q)
		}
		return Run(idx, q)
	}
	lane := func(r Result, anchors map[int][]TimeWindow) string {
		return windowFaceDigest("window_stats_lane", r.WindowTableFaces().Stats, windowFaceLane(anchors))
	}
	stats, rank, pack := run("window_stats", nil), run("root_cause_rank", nil), run("evidence_pack", nil)
	if rank.WakeupChain == nil || chainAnchorWindowsByPID(*rank.WakeupChain) == nil {
		t.Fatal("fixture: the rank chain must carry anchor windows")
	}
	anchors := chainAnchorWindowsByPID(*rank.WakeupChain)
	if stats.WindowTableFaces().StatsLane != lane(stats, nil) {
		t.Fatal("the plain sweep is not keyed as the plain lane")
	}
	if rank.WindowTableFaces().StatsLane != lane(rank, anchors) || rank.WindowTableFaces().StatsLane == stats.WindowTableFaces().StatsLane {
		t.Fatal("the anchored rank sweep is not keyed by its anchor windows")
	}
	if pack.WindowTableFaces().Stats != stats.WindowTableFaces().Stats || pack.WindowTableFaces().StatsLane != rank.WindowTableFaces().StatsLane {
		t.Fatalf("the backfed anchored sweep is not keyed as its lane: %+v / %+v", pack.WindowTableFaces(), rank.WindowTableFaces())
	}
	if rank.WindowTableFaces().Target == "" || rank.WindowTableFaces().Target == stats.WindowTableFaces().Target {
		t.Fatal("a target account read from another stats lane shares the key")
	}
	// A thread_timeline view: its own timeline is published with the account
	// admitted from it and keyed by that account's face (by face inputs, not
	// by chain-only parameters).
	timeline := run("thread_timeline", nil)
	if timeline.Timeline == nil || timeline.NativeTargetTimeline() == nil || timeline.WindowTableFaces().Target == "" {
		t.Fatal("fixture: the thread_timeline view returns its timeline with a keyed account")
	}
	if run("thread_timeline", func(q *Query) { q.MaxBranches, q.MaxChainNodes = 2, 8 }).WindowTableFaces().Target != timeline.WindowTableFaces().Target {
		t.Fatal("chain-only parameters changed the timeline's key")
	}
	if run("thread_timeline", func(q *Query) { q.TimeEnd = 34579.505 }).WindowTableFaces().Target == timeline.WindowTableFaces().Target {
		t.Fatal("a different window kept the timeline's key")
	}
	// event_search publishes no stats: its window-admitted account and the
	// thread_timeline account differ only by admission.
	search := run("event_search", nil)
	if search.WindowTableFaces().StatsLane != "" || search.TargetWindowStates == nil || search.WindowTableFaces().Target == "" {
		t.Fatalf("fixture: event_search publishes a target account without stats: %+v", search.WindowTableFaces())
	}
	if timeline.WindowTableFaces().Target == "" || timeline.WindowTableFaces().Target == search.WindowTableFaces().Target {
		t.Fatal("an account admitted from the returned timeline shares the window-admitted key")
	}
	if search.WindowTableFaces().Target == stats.WindowTableFaces().Target {
		t.Fatal("an account read without stats shares the key of one read with them")
	}
	// The frame bundle: its own (anchored) stats and its account are keyed.
	bundle := run("frame_root_cause_bundle", nil)
	if bundle.FrameRootCauseBundle == nil || bundle.FrameRootCauseBundle.TargetWindowStates == nil || bundle.WakeupChain == nil {
		t.Fatal("fixture: the frame bundle carries a chain and a target account")
	}
	bundleAnchors := chainAnchorWindowsByPID(*bundle.WakeupChain)
	if bundleAnchors == nil || bundle.WindowTableFaces().Stats == "" || bundle.WindowTableFaces().StatsLane != lane(bundle, bundleAnchors) {
		t.Fatalf("the bundle's anchored sweep is not keyed by its lane: %+v", bundle.WindowTableFaces())
	}
	if bundle.WindowTableFaces().Target == "" {
		t.Fatal("the bundle's target account is not keyed")
	}
	// Chain-only parameters are no face input, but they move the anchor
	// windows: the bundle's lane and the account read from it move with them.
	narrow := run("frame_root_cause_bundle", func(q *Query) { q.MaxBranches, q.MaxChainNodes = 1, 2 })
	if narrow.WakeupChain == nil || reflect.DeepEqual(chainAnchorWindowsByPID(*narrow.WakeupChain), bundleAnchors) {
		t.Fatal("fixture: a narrower chain must anchor the bundle's sweep differently")
	}
	if narrow.WindowTableFaces().Stats != bundle.WindowTableFaces().Stats || narrow.WindowTableFaces().StatsLane == bundle.WindowTableFaces().StatsLane ||
		narrow.WindowTableFaces().Target == "" || narrow.WindowTableFaces().Target == bundle.WindowTableFaces().Target {
		t.Fatalf("the bundle's lane and account keys do not follow its anchor windows: %+v / %+v", narrow.WindowTableFaces(), bundle.WindowTableFaces())
	}
	// A bound raw perf record is an input no key names.
	bound := base
	bound.View = "window_stats"
	bound.rawPerfRecordBinding = &attachment.RawPerfRecordBinding{}
	if f := windowStatsFacesFor(bound, nil, bound.View); f != (WindowTableFaces{}) || targetWindowFaceFor(bound, "window", ThreadRef{PID: 59566}, TimeWindow{}, "") != "" {
		t.Fatal("a bound raw perf record was keyed")
	}
}
