package tracequery

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// HMC-04.3 X1: synthetic launch ledger cases, one positive and one negative
// per dimension. Rows use the real ftrace/hitrace grammar of the corpus
// (container rows carry the namespace payload pid beside the host header).

const (
	launchFxHLA    = "H:void OHOS::AppExecFwk::MainThread::HandleLaunchAbility(const std::shared_ptr<AbilityLocalRecord> &, std::shared_ptr<AppUpdateInfo>)##%s"
	launchFxHLApp  = "H:void OHOS::AppExecFwk::MainThread::HandleLaunchApplication(const OHOS::AppExecFwk::AppLaunchData &, const OHOS::AppExecFwk::Configuration &)"
	launchFxHAT    = "H:void OHOS::AbilityRuntime::UIAbilityThread::HandleAbilityTransaction(const OHOS::AbilityRuntime::Want &, const OHOS::AbilityRuntime::LifeCycleStateInfo &, sptr<AAFwk::SessionInfo>)"
	launchFxVsync  = "H:ReceiveVsync name:WM_%d dataCount: 24bytes now:1 expectedEnd: 2 vsyncId:1, fd:129"
	launchFxRS     = "H:RSJankStats::ReportEventFirstFrame app pid %d"
	launchFxClear  = "H:AppSpawnExecuteClearEnvHook"
	launchFxSystem = 7000 // container system process host TGID
	launchFxSysPID = 421  // its namespace payload pid
)

type launchFx struct {
	lines []string
	ts    float64
}

func newLaunchFx() *launchFx { return &launchFx{ts: 10} }

func (f *launchFx) add(format string, args ...any) int {
	f.ts += 0.001
	f.lines = append(f.lines, fmt.Sprintf(format, args...))
	return len(f.lines)
}

func (f *launchFx) row(tid, tgid int, event string) int {
	f.ts += 0.001
	f.lines = append(f.lines, fmt.Sprintf(" t-%d (%5d) [000] .... %.6f: %s", tid, tgid, f.ts, event))
	return len(f.lines)
}

func (f *launchFx) commRow(comm string, tid, tgid int, event string) int {
	f.ts += 0.001
	f.lines = append(f.lines, fmt.Sprintf(" %s-%d (%5d) [000] .... %.6f: %s", comm, tid, tgid, f.ts, event))
	return len(f.lines)
}

func (f *launchFx) mark(tid, tgid int, payload string) int {
	return f.row(tid, tgid, "tracing_mark_write: "+payload)
}

// b / e: a sync record; hitrace names ("H:") carry a level tag like the
// corpus.
func (f *launchFx) b(tid, tgid, payloadPID int, name string) int {
	if strings.HasPrefix(name, "H:") {
		return f.mark(tid, tgid, fmt.Sprintf("B|%d|%s|I62", payloadPID, name))
	}
	return f.mark(tid, tgid, fmt.Sprintf("B|%d|%s", payloadPID, name))
}

func (f *launchFx) e(tid, tgid, payloadPID int) int {
	return f.mark(tid, tgid, fmt.Sprintf("E|%d", payloadPID))
}

func (f *launchFx) span(tid, tgid, payloadPID int, name string) (int, int) {
	return f.b(tid, tgid, payloadPID, name), f.e(tid, tgid, payloadPID)
}

func (f *launchFx) s(tid, tgid, payloadPID int, name, cookie string) int {
	return f.mark(tid, tgid, fmt.Sprintf("S|%d|%s|%s", payloadPID, name, cookie))
}

func (f *launchFx) fin(tid, tgid, payloadPID int, name, cookie string) int {
	return f.mark(tid, tgid, fmt.Sprintf("F|%d|%s|%s", payloadPID, name, cookie))
}

func (f *launchFx) inst(tid, tgid, payloadPID int, name string) int {
	return f.mark(tid, tgid, fmt.Sprintf("I|%d|%s", payloadPID, name))
}

func (f *launchFx) wakeupNew(creatorTID, creatorTGID, pid int) int {
	return f.row(creatorTID, creatorTGID, fmt.Sprintf("sched_wakeup_new: comm=new pid=%d prio=120 target_cpu=001", pid))
}

func (f *launchFx) exit(tid, tgid int) int {
	return f.row(tid, tgid, fmt.Sprintf("sched_switch: prev_comm=t prev_pid=%d prev_prio=120 prev_state=X ==> next_comm=swapper/0 next_pid=0 next_prio=120", tid))
}

func (f *launchFx) sleep(tid, tgid int) int {
	return f.row(tid, tgid, fmt.Sprintf("sched_switch: prev_comm=t prev_pid=%d prev_prio=120 prev_state=S ==> next_comm=swapper/0 next_pid=0 next_prio=120", tid))
}

func (f *launchFx) ledger(t *testing.T) *launchLedger {
	t.Helper()
	path := filepath.Join(t.TempDir(), "launch.ftrace")
	if err := os.WriteFile(path, []byte(strings.Join(append(f.lines, ""), "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := buildLaunchLedger(context.Background(), path, TraceFlavorAuto)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Container process bring-up (ActivityThreadMain + bindApplication) and one
// activity (activityStart → performCreate:<class> → activityResume).
func (f *launchFx) containerProcess(host, ns int) int {
	at := f.b(host, host, ns, "ActivityThreadMain")
	f.e(host, host, ns)
	f.span(host, host, ns, "bindApplication")
	return at
}

func (f *launchFx) activity(host, ns int, class string) int {
	at := f.b(host, host, ns, "activityStart")
	f.span(host, host, ns, "performCreate:"+class)
	f.span(host, host, ns, "activityResume")
	f.e(host, host, ns)
	return at
}

func launchFxInstance(t *testing.T, l *launchLedger, id string) launchInstance {
	t.Helper()
	for _, inst := range l.Instances {
		if inst.ID == id {
			return inst
		}
	}
	var ids []string
	for _, inst := range l.Instances {
		ids = append(ids, inst.ID)
	}
	t.Fatalf("instance %s not found; have %v", id, ids)
	return launchInstance{}
}

func launchFxHasInstance(l *launchLedger, id string) bool {
	for _, inst := range l.Instances {
		if inst.ID == id {
			return true
		}
	}
	return false
}

func launchFxGeneration(t *testing.T, l *launchLedger, host, ordinal int) launchProcessGeneration {
	t.Helper()
	for _, g := range l.Generations {
		if g.Key.HostTGID == host && g.Key.Ordinal == ordinal {
			return g
		}
	}
	t.Fatalf("generation %d/g%d not found", host, ordinal)
	return launchProcessGeneration{}
}

func launchFxEndpoint(t *testing.T, inst launchInstance, kind string) launchEndpoint {
	t.Helper()
	var found []launchEndpoint
	for _, ep := range inst.Endpoints {
		if ep.Kind == kind {
			found = append(found, ep)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%s endpoint %s count=%d: %+v", inst.ID, kind, len(found), inst.Endpoints)
	}
	return found[0]
}

func launchFxEndpointAt(t *testing.T, inst launchInstance, kind, status string, line int) {
	t.Helper()
	ep := launchFxEndpoint(t, inst, kind)
	got := 0
	if ep.At != nil {
		got = ep.At.Line
	}
	if ep.Status != status || got != line {
		t.Fatalf("%s %s = %s@%d (basis %s), want %s@%d", inst.ID, kind, ep.Status, got, ep.Basis, status, line)
	}
}

func launchFxRelation(l *launchLedger, basis, from, to string) bool {
	for _, r := range l.Relations {
		if r.Basis == basis && r.From == from && r.To == to {
			return true
		}
	}
	return false
}

// (a) Mixed native and container processes: every record is owned by its
// host process generation; a container namespace pid equal to a native host
// TGID never merges them; the namespace pid is published only on a
// structurally unique leader emission pair.
func TestHMC043X1aMixedNativeContainerNamespaceSeparation(t *testing.T) {
	build := func(collide bool) (*launchLedger, map[string]int) {
		f := newLaunchFx()
		at := map[string]int{}
		ns := 3131
		if collide {
			ns = 2121 // the container's namespace pid equals the native host TGID
		}
		f.wakeupNew(300, 300, 2121)
		f.wakeupNew(400, 400, 600)
		f.span(2121, 2121, 2121, launchFxClear)
		at["atm"] = f.containerProcess(600, ns)
		f.span(2121, 2121, 2121, launchFxHLApp)
		at["hla"] = f.b(2121, 2121, 2121, fmt.Sprintf(launchFxHLA, "com.n.app"))
		f.e(2121, 2121, 2121)
		at["act"] = f.activity(600, ns, "com.c.Main")
		at["frame"] = f.b(600, 600, ns, "Choreographer#doFrame 7")
		f.e(600, 600, ns)
		at["vsync"] = f.b(2121, 2121, 2121, fmt.Sprintf(launchFxVsync, 2121))
		f.e(2121, 2121, 2121)
		at["draw"] = f.b(600, 600, ns, "DrawFrames setSurfaceName com.c/com.c.Main")
		f.e(600, 600, ns)
		return f.ledger(t), at
	}
	for _, collide := range []bool{false, true} {
		t.Run(fmt.Sprintf("collide=%v", collide), func(t *testing.T) {
			l, at := build(collide)
			native := launchFxInstance(t, l, "native_ability:2121/g1#1")
			proc := launchFxInstance(t, l, "container_process:600/g1#1")
			act := launchFxInstance(t, l, "container_activity:600/g1#1")
			if native.Anchor.Begin.Line != at["hla"] || proc.Anchor.Begin.Line != at["atm"] || act.Anchor.Begin.Line != at["act"] {
				t.Fatalf("anchors native=%d proc=%d act=%d", native.Anchor.Begin.Line, proc.Anchor.Begin.Line, act.Anchor.Begin.Line)
			}
			if len(l.Instances) != 3 {
				t.Fatalf("instances=%d: %+v", len(l.Instances), l.Instances)
			}
			for _, inst := range l.Instances {
				if inst.Kind != launchProtocolNativeAbility && inst.Generation.HostTGID == 2121 {
					t.Fatalf("container instance owned by the native host: %s", inst.ID)
				}
			}
			for _, p := range native.Phases {
				if p.HostTGID != 2121 {
					t.Fatalf("native ability phase from host %d", p.HostTGID)
				}
			}
			launchFxEndpointAt(t, native, launchEndpointNativeWindowFirstDraw, launchStatusWitnessed, at["vsync"])
			launchFxEndpointAt(t, act, launchEndpointAppFirstFrame, launchStatusWitnessed, at["frame"])
			launchFxEndpointAt(t, act, launchEndpointAppFirstContentDraw, launchStatusWitnessed, at["draw"])
			ng := launchFxGeneration(t, l, 2121, 1)
			if ng.NamespaceBasis != launchNamespaceSame || ng.NamespacePID != 2121 {
				t.Fatalf("native namespace %s/%d", ng.NamespaceBasis, ng.NamespacePID)
			}
			cg := launchFxGeneration(t, l, 600, 1)
			if !collide {
				if cg.NamespaceBasis != launchNamespaceUnique || cg.NamespacePID != 3131 {
					t.Fatalf("container namespace %s/%d", cg.NamespaceBasis, cg.NamespacePID)
				}
				return
			}
			// Negative: payload pid 2121 has two host emitters (the native
			// host itself and the container), so it is not structurally
			// unique and no namespace pid is published.
			if cg.NamespaceBasis != launchNamespaceAmbiguous || cg.NamespacePID != 0 || !reflect.DeepEqual(cg.NamespaceCandidates, []int{2121}) {
				t.Fatalf("colliding container namespace %s/%d %v", cg.NamespaceBasis, cg.NamespacePID, cg.NamespaceCandidates)
			}
		})
	}
}

// (b) Process generations: four start kinds, death, TID reuse; comm drift
// never advances a generation.
func TestHMC043X1bProcessGenerationLifecycle(t *testing.T) {
	f := newLaunchFx()
	created := f.wakeupNew(300, 300, 800)
	f.containerProcess(800, 800)
	clear, _ := f.span(900, 900, 900, launchFxClear)
	f.span(900, 900, 900, fmt.Sprintf(launchFxHLA, "com.pool"))
	f.commRow("before", 950, 950, "tracing_mark_write: B|950|"+fmt.Sprintf(launchFxHLA, "com.existing")+"|I62")
	f.commRow("after", 950, 950, "tracing_mark_write: E|950|I62")
	died := f.exit(800, 800)
	reused := f.wakeupNew(301, 300, 800)
	f.containerProcess(800, 800)
	f.span(960, 960, 960, fmt.Sprintf(launchFxHLA, "com.reappear"))
	diedAgain := f.exit(960, 960)
	f.span(960, 960, 960, fmt.Sprintf(launchFxHLA, "com.reappear"))
	f.span(970, 970, 970, fmt.Sprintf(launchFxHLA, "com.superseded"))
	f.wakeupNew(300, 300, 970)
	f.span(970, 970, 970, fmt.Sprintf(launchFxHLA, "com.superseded"))
	f.sleep(900, 900)
	// A spawn-pool child forked inside the capture that waits in the pool
	// before its specialization (B2): the fork row, a long idle wait, then
	// ClearEnvHook → HandleLaunchApplication → HandleLaunchAbility.
	pooled := f.wakeupNew(300, 300, 1100)
	f.ts += 5
	pooledClear, _ := f.span(1100, 1100, 1100, launchFxClear)
	pooledApp, _ := f.span(1100, 1100, 1100, launchFxHLApp)
	f.span(1100, 1100, 1100, fmt.Sprintf(launchFxHLA, "com.forked"))
	l := f.ledger(t)

	g := launchFxGeneration(t, l, 800, 1)
	if g.StartKind != launchStartCreatedInCapture || g.Start.Line != created || g.CreatorTID != 300 || g.EndKind != launchEndDiedInCapture || g.End.Line != died {
		t.Fatalf("800/g1 %+v", g)
	}
	g2 := launchFxGeneration(t, l, 800, 2)
	if g2.StartKind != launchStartCreatedInCapture || g2.Start.Line != reused || g2.CreatorTID != 301 || g2.EndKind != launchEndAliveAtCaptureEnd {
		t.Fatalf("800/g2 %+v", g2)
	}
	if !launchFxHasInstance(l, "container_process:800/g1#1") || !launchFxHasInstance(l, "container_process:800/g2#1") || launchFxHasInstance(l, "container_process:800/g1#2") {
		t.Fatalf("TID reuse must split instances by generation: %+v", l.Instances)
	}
	pool := launchFxGeneration(t, l, 900, 1)
	if pool.StartKind != launchStartPoolSpecialized || pool.Start.Line != clear || pool.EndKind != launchEndAliveAtCaptureEnd {
		t.Fatalf("900 %+v", pool)
	}
	// The pool-specialized generation's first launch begins process_create
	// at the specialization row.
	if pc := launchFxInstance(t, l, "native_ability:900/g1#1").DerivedPhases[0]; pc.ID != "process_create" || pc.Begin == nil || pc.Begin.Line != clear {
		t.Fatalf("pool process_create %+v", pc)
	}
	if pool.Specialization == nil || pool.Specialization.Line != clear || len(pool.DerivedIntervals) != 1 || pool.DerivedIntervals[0].Status != "begin_not_witnessed" {
		t.Fatalf("900 specialization %+v intervals %+v", pool.Specialization, pool.DerivedIntervals)
	}
	// Created then specialized: the generation keeps its creation (start
	// kind, fork row, creator) and its specialization; process_create
	// begins at the specialization, and the fork → specialization pool wait
	// is the generation's own derived interval, never part of
	// process_create.
	pg := launchFxGeneration(t, l, 1100, 1)
	if pg.StartKind != launchStartCreatedInCapture || pg.Start == nil || pg.Start.Line != pooled || pg.CreatorTID != 300 ||
		pg.Specialization == nil || pg.Specialization.Line != pooledClear || pg.SpecializationBasis != string(launchTokSpawnClearEnv) {
		t.Fatalf("1100 created-then-specialized %+v", pg)
	}
	if len(pg.DerivedIntervals) != 1 {
		t.Fatalf("1100 derived intervals %+v", pg.DerivedIntervals)
	}
	if w := pg.DerivedIntervals[0]; w.ID != launchIntervalForkToSpecialization || w.Status != launchStatusWitnessed ||
		w.Begin == nil || w.Begin.Line != pooled || w.End == nil || w.End.Line != pooledClear || !w.Duration.Known || w.Duration.Ms < 5000 {
		t.Fatalf("1100 pool wait %+v", w)
	}
	if pc := launchFxInstance(t, l, "native_ability:1100/g1#1").DerivedPhases[0]; pc.ID != "process_create" || pc.Status != launchStatusWitnessed ||
		pc.Begin == nil || pc.Begin.Line != pooledClear || pc.End == nil || pc.End.Line != pooledApp ||
		pc.BeginRef != string(launchTokSpawnClearEnv)+":begin" || !pc.Duration.Known || pc.Duration.Ms >= 1000 {
		t.Fatalf("1100 process_create must begin at the specialization: %+v", pc)
	}
	// Created without a specialization: process_create begins at the
	// creation row and no pool wait is published.
	if g.Specialization != nil || len(g.DerivedIntervals) != 0 {
		t.Fatalf("800/g1 has no specialization: %+v %+v", g.Specialization, g.DerivedIntervals)
	}
	existing := launchFxGeneration(t, l, 950, 1)
	if existing.StartKind != launchStartExistedBefore || len(existing.Names) < 2 || existing.NamesTruncated {
		t.Fatalf("950 %+v", existing)
	}
	// A leader renamed more often than the published name cap: the list is
	// cut at the cap and says so (display material only, Q7).
	drift := newLaunchFx()
	drift.commRow("n0", 990, 990, "tracing_mark_write: B|990|ActivityThreadMain")
	drift.commRow("n0", 990, 990, "tracing_mark_write: E|990")
	for i := 1; i <= threadDisplayPublishedNameCap+1; i++ {
		drift.commRow(fmt.Sprintf("n%d", i), 990, 990, "tracing_mark_write: B|990|work")
		drift.commRow(fmt.Sprintf("n%d", i), 990, 990, "tracing_mark_write: E|990")
	}
	if dg := launchFxGeneration(t, drift.ledger(t), 990, 1); !dg.NamesTruncated || len(dg.Names) != threadDisplayPublishedNameCap || dg.Key.Ordinal != 1 {
		t.Fatalf("name cap: truncated=%v names=%d", dg.NamesTruncated, len(dg.Names))
	}
	for _, gen := range l.Generations {
		if gen.Key.HostTGID == 950 && gen.Key.Ordinal != 1 {
			t.Fatalf("comm drift advanced a generation: %+v", gen.Key)
		}
	}
	re1 := launchFxGeneration(t, l, 960, 1)
	re2 := launchFxGeneration(t, l, 960, 2)
	if re1.EndKind != launchEndDiedInCapture || re1.End.Line != diedAgain || re2.StartKind != launchStartUnknown || re2.StartBasis != "generation_began_at_reappeared_after_dead_without_creation_record" {
		t.Fatalf("960 g1=%+v g2=%+v", re1, re2)
	}
	sup1 := launchFxGeneration(t, l, 970, 1)
	sup2 := launchFxGeneration(t, l, 970, 2)
	if sup1.EndKind != launchEndUnknown || sup1.EndBasis != "superseded_without_exit_record" || sup2.StartKind != launchStartCreatedInCapture {
		t.Fatalf("970 g1=%+v g2=%+v", sup1, sup2)
	}

	// Negative: without lifecycle creation rows and without scheduler
	// switches, start and end stay unknown (never existed_before / alive).
	n := newLaunchFx()
	n.span(900, 900, 900, launchFxClear)
	n.span(900, 900, 900, fmt.Sprintf(launchFxHLA, "com.pool"))
	nl := n.ledger(t)
	ng := launchFxGeneration(t, nl, 900, 1)
	if ng.StartKind != launchStartUnknown || ng.StartBasis != "lifecycle_creation_events_not_captured" || ng.EndKind != launchEndUnknown || ng.EndBasis != "scheduler_switch_not_captured" {
		t.Fatalf("uncaptured lifecycle %+v", ng)
	}
	// The specialization is still a fact of the unknown-start generation,
	// and process_create begins there (every start kind).
	if ng.Specialization == nil || ng.Specialization.Line != 1 {
		t.Fatalf("uncaptured lifecycle specialization %+v", ng.Specialization)
	}
	if pc := launchFxInstance(t, nl, "native_ability:900/g1#1").DerivedPhases[0]; pc.Begin == nil || pc.Begin.Line != 1 || pc.Status != "end_not_witnessed" {
		t.Fatalf("uncaptured lifecycle process_create %+v", pc)
	}
}

// (c) Several instances per process: a trampoline activity without a frame
// or draw next to the activity that draws; two ability launches in one
// native process; interleaved chains of other processes; leader-only
// anchors.
func TestHMC043X1cMultipleInstancesPerProcess(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(400, 400, 600)
	f.containerProcess(600, 3131)
	pre := f.b(600, 600, 3131, "Choreographer#doFrame 1")
	f.e(600, 600, 3131)
	trampoline := f.activity(600, 3131, "com.c.Trampoline")
	// Interleaved: another container process with its own activity and frame,
	// and a system launch record.
	f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.c", "-5")
	f.wakeupNew(400, 400, 610)
	f.containerProcess(610, 3232)
	otherAct := f.activity(610, 3232, "com.o.Main")
	otherFrame := f.b(610, 610, 3232, "Choreographer#doFrame 99")
	f.e(610, 610, 3232)
	main := f.activity(600, 3131, "com.c.Main")
	frame := f.b(600, 600, 3131, "Choreographer#doFrame 2")
	f.e(600, 600, 3131)
	draw := f.b(600, 600, 3131, "DrawFrames setSurfaceName com.c/com.c.Main")
	f.e(600, 600, 3131)

	created := f.wakeupNew(1, 1, 500)
	f.span(500, 500, 500, launchFxHLApp)
	hla1 := f.b(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.n.app"))
	f.e(500, 500, 500)
	f.span(500, 500, 500, launchFxHAT)
	// A non-leader thread of the same process emits the anchor token: never
	// an instance.
	f.span(501, 500, 500, fmt.Sprintf(launchFxHLA, "com.n.app"))
	// A window vsync of another process id on the leader is not this
	// process's window.
	f.span(500, 500, 500, fmt.Sprintf(launchFxVsync, 9999))
	vsync := f.b(500, 500, 500, fmt.Sprintf(launchFxVsync, 500))
	f.e(500, 500, 500)
	// A later vsync of the same window in the segment is not the first draw.
	f.span(500, 500, 500, fmt.Sprintf(launchFxVsync, 500))
	hla2 := f.b(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.n.app"))
	f.e(500, 500, 500)
	f.span(500, 500, 500, launchFxHAT)
	f.fin(7002, launchFxSystem, launchFxSysPID, "launching: com.c", "-5")
	l := f.ledger(t)

	tr := launchFxInstance(t, l, "container_activity:600/g1#1")
	mn := launchFxInstance(t, l, "container_activity:600/g1#2")
	if tr.Anchor.Begin.Line != trampoline || mn.Anchor.Begin.Line != main || tr.Class != "com.c.Trampoline" || mn.Class != "com.c.Main" {
		t.Fatalf("activities %+v / %+v", tr.Anchor, mn.Anchor)
	}
	// The trampoline has no frame and no draw; nothing is borrowed from the
	// activity that drew, nor from the interleaved process.
	launchFxEndpointAt(t, tr, launchEndpointAppFirstFrame, launchStatusNotWitnessed, 0)
	launchFxEndpointAt(t, tr, launchEndpointAppFirstContentDraw, launchStatusNotWitnessed, 0)
	launchFxEndpointAt(t, mn, launchEndpointAppFirstFrame, launchStatusWitnessed, frame)
	launchFxEndpointAt(t, mn, launchEndpointAppFirstContentDraw, launchStatusWitnessed, draw)
	other := launchFxInstance(t, l, "container_activity:610/g1#1")
	if other.Anchor.Begin.Line != otherAct {
		t.Fatalf("other activity anchor %d", other.Anchor.Begin.Line)
	}
	launchFxEndpointAt(t, other, launchEndpointAppFirstFrame, launchStatusWitnessed, otherFrame)
	proc := launchFxInstance(t, l, "container_process:600/g1#1")
	if proc.PreActivityFrames != 1 || pre >= trampoline {
		t.Fatalf("pre-activity frames %d", proc.PreActivityFrames)
	}
	for _, id := range []string{"container_activity:600/g1#1", "container_activity:600/g1#2"} {
		if !launchFxRelation(l, launchRelationSameGeneration, id, "container_process:600/g1#1") {
			t.Fatalf("missing same-generation relation for %s", id)
		}
	}

	n1 := launchFxInstance(t, l, "native_ability:500/g1#1")
	n2 := launchFxInstance(t, l, "native_ability:500/g1#2")
	if n1.Anchor.Begin.Line != hla1 || n2.Anchor.Begin.Line != hla2 || launchFxHasInstance(l, "native_ability:500/g1#3") {
		t.Fatalf("native instances: %+v", l.Instances)
	}
	launchFxEndpointAt(t, n1, launchEndpointNativeWindowFirstDraw, launchStatusWitnessed, vsync)
	launchFxEndpointAt(t, n2, launchEndpointNativeWindowFirstDraw, launchStatusNotWitnessed, 0)
	if n1.GenerationPhases != "own" || n2.GenerationPhases != "first_launch_of_generation" {
		t.Fatalf("generation phases %s / %s", n1.GenerationPhases, n2.GenerationPhases)
	}
	if n2.DerivedPhases[0].ID != "process_create" || n2.DerivedPhases[0].Status != "belongs_to_first_launch_of_generation" || n2.DerivedPhases[0].Begin != nil {
		t.Fatalf("second launch derived phases %+v", n2.DerivedPhases[0])
	}
	if n1.DerivedPhases[0].Status != launchStatusWitnessed || n1.DerivedPhases[0].Begin == nil || n1.DerivedPhases[0].Begin.Line != created {
		t.Fatalf("first launch process_create %+v", n1.DerivedPhases[0])
	}
}

// (d) Partial records: async begin open at capture end, sync begin without
// end, end-only async records (begin before capture vs unproven), lifecycle
// cut of an open sync record.
func TestHMC043X1dPartialRecords(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(1, 1, 800)
	// The desktop process's first captured row is an async end: its begin
	// predates the capture.
	beforeCapture := f.fin(3600, 3600, 3600, "H:[Window]startSceneFromIcon bundleName:com.d", "1")
	f.sleep(3601, 3600)
	unproven := f.fin(3601, 3600, 3600, "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "0")
	endOnlyLaunch := f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.e", "9")
	openLaunch := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.d", "8")
	openATM := f.b(800, 800, 800, "ActivityThreadMain")
	f.span(810, 810, 810, fmt.Sprintf(launchFxHLA, "com.cut"))
	cut := f.b(810, 810, 810, launchFxHAT)
	cutAt := f.exit(810, 810)
	closedLaunch := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.f", "10")
	closedEnd := f.fin(7002, launchFxSystem, launchFxSysPID, "launching: com.f", "10")
	l := f.ledger(t)

	byLine := map[int]launchInstance{}
	for _, inst := range l.Instances {
		byLine[inst.Anchor.firstPoint().Line] = inst
	}
	want := map[int]string{
		beforeCapture: launchCompletionBeginBeforeCapture,
		unproven:      launchCompletionEndOnlyInCapture,
		endOnlyLaunch: launchCompletionBeginBeforeCapture,
		openLaunch:    launchCompletionOpenAtCaptureEnd,
		openATM:       launchCompletionOpenAtCaptureEnd,
		closedLaunch:  launchCompletionClosed,
	}
	for line, completion := range want {
		inst, ok := byLine[line]
		if !ok || inst.Anchor.Completion != completion {
			t.Fatalf("anchor at %d: %+v want %s", line, inst.Anchor, completion)
		}
		if completion != launchCompletionClosed && inst.Anchor.Duration.Known {
			t.Fatalf("partial anchor at %d has a known duration", line)
		}
	}
	if !byLine[closedLaunch].Anchor.Duration.Known || byLine[closedLaunch].Anchor.End.Line != closedEnd {
		t.Fatalf("closed launch %+v", byLine[closedLaunch].Anchor)
	}
	// The end-only launch still witnesses its completion instant; the open
	// one does not.
	launchFxEndpointAt(t, byLine[endOnlyLaunch], launchEndpointSystemLaunchComplete, launchStatusWitnessed, endOnlyLaunch)
	launchFxEndpointAt(t, byLine[openLaunch], launchEndpointSystemLaunchComplete, launchStatusNotWitnessed, 0)
	launchFxEndpointAt(t, byLine[closedLaunch], launchEndpointSystemLaunchComplete, launchStatusWitnessed, closedEnd)
	n := launchFxInstance(t, l, "native_ability:810/g1#1")
	var phase *launchRecord
	for i := range n.Phases {
		if n.Phases[i].Begin.Line == cut {
			phase = &n.Phases[i]
		}
	}
	if phase == nil || phase.Completion != launchCompletionOpenAtLifecycle || phase.End != nil || phase.Duration.Known || cutAt <= cut {
		t.Fatalf("lifecycle-cut phase %+v", phase)
	}
}

// (e) Window projection: five relations plus end-only; a known zero is not
// an unknown; an open record's in-window length is known only when the
// capture provably continues past the window.
func TestHMC043X1eWindowRelationsAndDurations(t *testing.T) {
	l := &launchLedger{CaptureFirst: launchPoint{Line: 1, Ts: 1}, CaptureLast: launchPoint{Line: 99, Ts: 5}}
	pt := func(line int, ts float64) *launchPoint { return &launchPoint{Line: line, Ts: ts} }
	closed := launchRecord{Begin: pt(10, 2), End: pt(20, 3), Completion: launchCompletionClosed, Duration: launchDuration{Known: true, Ms: 1000}}
	for _, c := range []struct {
		w     launchWindow
		rel   string
		known bool
		ms    float64
	}{
		{launchWindow{1.5, 3.5}, launchWindowInside, true, 1000},
		{launchWindow{2.5, 3.5}, launchWindowBeginsBefore, true, 500},
		{launchWindow{1.5, 2.5}, launchWindowEndsAfter, true, 500},
		{launchWindow{2.2, 2.7}, launchWindowSpans, true, 500},
		{launchWindow{3.5, 4.5}, launchWindowOutside, false, 0},
		// Inclusive boundaries: ending exactly at the window end is not
		// spanning it; beginning exactly at its start is not beginning before.
		{launchWindow{2.5, 3}, launchWindowBeginsBefore, true, 500},
		{launchWindow{2, 2.5}, launchWindowEndsAfter, true, 500},
	} {
		rel, d := launchRecordWindowRelation(closed, c.w, l)
		if rel != c.rel || d.Known != c.known || (d.Ms-c.ms) > 1e-6 || (c.ms-d.Ms) > 1e-6 {
			t.Fatalf("window %+v: %s %+v want %s %v %v", c.w, rel, d, c.rel, c.known, c.ms)
		}
	}
	zero := launchRecord{Begin: pt(30, 2), End: pt(31, 2), Completion: launchCompletionClosed, Duration: launchDuration{Known: true}}
	if rel, d := launchRecordWindowRelation(zero, launchWindow{1.5, 3.5}, l); rel != launchWindowInside || !d.Known || d.Ms != 0 {
		t.Fatalf("zero record %s %+v", rel, d)
	}
	open := launchRecord{Begin: pt(40, 2), Completion: launchCompletionOpenAtCaptureEnd}
	if rel, d := launchRecordWindowRelation(open, launchWindow{1.5, 3}, l); rel != launchWindowEndsAfter || !d.Known || d.Ms < 999 || d.Ms > 1001 {
		t.Fatalf("open record inside capture %s %+v", rel, d)
	}
	// Negative: the window runs past the capture's last row; the open
	// record's in-window length is unknown, never the clipped value.
	if rel, d := launchRecordWindowRelation(open, launchWindow{1.5, 9}, l); rel != launchWindowEndsAfter || d.Known {
		t.Fatalf("open record past capture %s %+v", rel, d)
	}
	before := launchRecord{End: pt(50, 3), Completion: launchCompletionBeginBeforeCapture}
	if rel, d := launchRecordWindowRelation(before, launchWindow{1.5, 3.5}, l); rel != launchWindowBeginsBefore || !d.Known || d.Ms < 1499 || d.Ms > 1501 {
		t.Fatalf("begin-before-capture record %s %+v", rel, d)
	}
	if rel, d := launchRecordWindowRelation(before, launchWindow{0.5, 3.5}, l); rel != launchWindowEndOnly || d.Known {
		t.Fatalf("begin-before-capture record with window before capture %s %+v", rel, d)
	}
	endOnly := launchRecord{End: pt(60, 3), Completion: launchCompletionEndOnlyInCapture}
	if rel, d := launchRecordWindowRelation(endOnly, launchWindow{1.5, 3.5}, l); rel != launchWindowEndOnly || d.Known {
		t.Fatalf("end-only record %s %+v", rel, d)
	}
	// N4: a record whose witnessed begin precedes the window and whose end is
	// unknown (lifecycle cut, pairing reset, ambiguous duplicate) may reach
	// into or across the window: an explicit unknown relation, never
	// outside. Symmetrically for an end-only record ending after the window.
	// A begin after the window or an end before it stays outside.
	for _, completion := range []string{launchCompletionOpenAtLifecycle, launchCompletionPairingReset, launchCompletionAmbiguous} {
		cut := launchRecord{Begin: pt(70, 2), Completion: completion}
		if rel, d := launchRecordWindowRelation(cut, launchWindow{2.5, 3.5}, l); rel != launchWindowBeginsBeforeEndUnknown || d.Known {
			t.Fatalf("%s record begun before the window %s %+v", completion, rel, d)
		}
		if rel, _ := launchRecordWindowRelation(cut, launchWindow{1.5, 1.8}, l); rel != launchWindowOutside {
			t.Fatalf("%s record begun after the window %s", completion, rel)
		}
		if rel, _ := launchRecordWindowRelation(cut, launchWindow{1.5, 2.5}, l); rel != launchWindowEndsAfter {
			t.Fatalf("%s record begun inside the window %s", completion, rel)
		}
	}
	if rel, d := launchRecordWindowRelation(endOnly, launchWindow{1.5, 2.5}, l); rel != launchWindowEndsAfterBeginUnknown || d.Known {
		t.Fatalf("end-only record ending after the window %s %+v", rel, d)
	}
	if rel, _ := launchRecordWindowRelation(endOnly, launchWindow{3.5, 4.5}, l); rel != launchWindowOutside {
		t.Fatalf("end-only record ending before the window %s", rel)
	}

	// Projection: an instance whose anchor closed before the window while its
	// own endpoint falls inside is listed as begins_before; an instance with
	// nothing in the window is omitted, not dropped from identity.
	l.Instances = []launchInstance{
		{ID: "a", Anchor: closed, Endpoints: []launchEndpoint{{Kind: launchEndpointAppFirstFrame, Status: launchStatusWitnessed, At: pt(70, 4)}}},
		{ID: "b", Anchor: closed, Endpoints: []launchEndpoint{{Kind: launchEndpointAppFirstFrame, Status: launchStatusNotWitnessed}}},
	}
	p := l.project(launchWindow{3.5, 4.5})
	if len(p.Instances) != 1 || p.Instances[0].ID != "a" || p.Instances[0].Relation != launchWindowBeginsBefore || p.Omitted != 1 {
		t.Fatalf("projection %+v", p)
	}
	if ep := p.Instances[0].Endpoints[0]; ep.Status != launchStatusWitnessed || ep.Relation != launchWindowInside {
		t.Fatalf("projected endpoint %+v", ep)
	}
	// The window never changes an endpoint status: outside the window a
	// witnessed endpoint stays witnessed with an outside relation.
	p = l.project(launchWindow{1.5, 3.5})
	if len(p.Instances) != 2 || p.Instances[0].Endpoints[0].Status != launchStatusWitnessed || p.Instances[0].Endpoints[0].Relation != launchWindowOutside {
		t.Fatalf("projection keeps endpoint status %+v", p)
	}
}

// (f) The cold / warm / hot label is relayed from the system completion
// record only; nothing infers it.
func TestHMC043X1fReportedTypeRelayedOnly(t *testing.T) {
	f := newLaunchFx()
	sys := func(payload string) int { return f.mark(7001, launchFxSystem, payload) }
	f.wakeupNew(1, 1, 600)
	sys(fmt.Sprintf("S|%d|launching: com.f|1", launchFxSysPID))
	sys(fmt.Sprintf("S|%d|launching: com.g|2", launchFxSysPID))
	sys(fmt.Sprintf("S|%d|launching: com.h|3", launchFxSysPID))
	sys(fmt.Sprintf("S|%d|ColdAppStart:com.g|4", launchFxSysPID))
	f.containerProcess(600, 3131)
	f.activity(600, 3131, "com.g.Main")
	f.span(600, 600, 3131, "DrawFrames setSurfaceName com.g/com.g.Main")
	f.inst(7001, launchFxSystem, launchFxSysPID, "launchingActivity#3:completed-hot:com.f")
	f.inst(7001, launchFxSystem, launchFxSysPID, "launchingActivity#4:completed-cold:com.h")
	f.inst(7001, launchFxSystem, launchFxSysPID, "launchingActivity#5:completed-warm:com.h")
	// com.p self-reports from a pool-specialized process (lifecycle is
	// captured, no creation row): related, but no creation offset.
	sys(fmt.Sprintf("S|%d|launching: com.p|5", launchFxSysPID))
	f.span(650, 650, 3535, launchFxClear)
	f.containerProcess(650, 3535)
	f.activity(650, 3535, "com.p.Main")
	f.span(650, 650, 3535, "DrawFrames setSurfaceName com.p/com.p.Main")
	sys(fmt.Sprintf("F|%d|launching: com.p|5", launchFxSysPID))
	// Two launches of one package in one system generation: a completion
	// naming the package binds to neither.
	sys(fmt.Sprintf("S|%d|launching: com.z|6", launchFxSysPID))
	sys(fmt.Sprintf("S|%d|launching: com.z|7", launchFxSysPID))
	zc := f.inst(7001, launchFxSystem, launchFxSysPID, "launchingActivity#9:completed-warm:com.z")
	zSplash := f.b(8001, 8000, 964, "DrawFrames setSurfaceName Splash Screen com.z")
	f.e(8001, 8000, 964)
	for _, p := range []string{"com.f|1", "com.g|2", "com.h|3", "com.z|6", "com.z|7"} {
		sys(fmt.Sprintf("F|%d|launching: %s", launchFxSysPID, p))
	}
	l := f.ledger(t)
	var zs int
	for _, inst := range l.Instances {
		if inst.Kind == launchProtocolSystemLaunch && inst.Package == "com.z" {
			zs++
			// The completion exists but cannot be bound to one launch: a typed
			// not-bindable basis, never "no completion record" (N3).
			if inst.ReportedType != "" || inst.ReportedTypeBasis != "completion_record_not_bindable_launch_not_unique" {
				t.Fatalf("non-unique launch bound a completion %+v", inst)
			}
			for _, o := range inst.Observations {
				if o.firstPoint().Line == zSplash {
					t.Fatalf("non-unique launch took the splash surface %+v", inst)
				}
			}
		}
	}
	splashUnattributed := false
	for _, r := range l.Unattributed {
		splashUnattributed = splashUnattributed || r.firstPoint().Line == zSplash
	}
	if !splashUnattributed {
		t.Fatal("non-bindable com.z splash record is not unattributed")
	}
	var pFound bool
	for _, inst := range l.Instances {
		if inst.Kind == launchProtocolSystemLaunch && inst.Package == "com.p" {
			pFound = true
			if !launchFxRelation(l, launchRelationSelfReported, inst.ID, "container_process:650/g1#1") || inst.ProcessCreationOffsetMs != nil || launchFxGeneration(t, l, 650, 1).StartKind != launchStartPoolSpecialized {
				t.Fatalf("pool-specialized self-report: offset=%v relations=%+v", inst.ProcessCreationOffsetMs, l.Relations)
			}
		}
	}
	if !pFound {
		t.Fatal("com.p launch missing")
	}
	var zUnattributed bool
	for _, r := range l.Unattributed {
		zUnattributed = zUnattributed || r.Begin.Line == zc
	}
	if zs != 2 || !zUnattributed {
		t.Fatalf("com.z launches=%d completion unattributed=%v", zs, zUnattributed)
	}
	byPkg := map[string]launchInstance{}
	for _, inst := range l.Instances {
		if inst.Kind == launchProtocolSystemLaunch {
			byPkg[inst.Package] = inst
		}
	}
	if fi := byPkg["com.f"]; fi.ReportedType != "hot" || fi.ReportedTypeBasis != "relayed_from_completion_record" || fi.VendorColdAppStart != "absent" {
		t.Fatalf("relayed %+v", fi)
	}
	// Negative: com.g's process was created in the capture and a vendor
	// ColdAppStart record exists, but there is no completion record: nothing
	// is inferred.
	if gi := byPkg["com.g"]; gi.ReportedType != "" || gi.ReportedTypeBasis != "no_completion_record" || gi.VendorColdAppStart != launchCompletionOpenAtCaptureEnd || gi.ProcessCreationOffsetMs == nil {
		t.Fatalf("not inferred %+v", gi)
	}
	// Negative: conflicting completion records are not relayed.
	if hi := byPkg["com.h"]; hi.ReportedType != "" || hi.ReportedTypeBasis != "conflicting_completion_records_not_relayed" {
		t.Fatalf("conflict %+v", hi)
	}
	// No source file of the ledger spells a launch type: the label can only
	// come from the source record.
	for _, name := range []string{"launch_ledger.go", "launch_ledger_assembly.go", "launch_ledger_window.go", "launch_token_table.go"} {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, word := range []string{`"cold"`, `"warm"`, `"hot"`} {
			if strings.Contains(string(src), word) {
				t.Fatalf("%s spells %s", name, word)
			}
		}
	}
}

// (g) The seven endpoint kinds, each witnessed or typed not witnessed, never
// substituted across instances, kinds or generations.
func TestHMC043X1gEndpointsWitnessedOrNot(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(1, 1, 500)
	f.wakeupNew(1, 1, 520)
	f.wakeupNew(1, 1, 600)
	launch := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.c", "1")
	f.span(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.n"))
	vsync := f.b(500, 500, 500, fmt.Sprintf(launchFxVsync, 500))
	f.e(500, 500, 500)
	rs := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 500))
	f.e(1800, 1425, 1425)
	// Two ability launches in one generation: a report naming their pid is a
	// candidate for both, never witnessed for one.
	f.span(520, 520, 520, fmt.Sprintf(launchFxHLA, "com.two"))
	f.span(520, 520, 520, fmt.Sprintf(launchFxHLA, "com.two"))
	rs2 := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 520))
	f.e(1800, 1425, 1425)
	// A report naming a pid without an ability instance stays unattributed.
	rs3 := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 4242))
	f.e(1800, 1425, 1425)
	f.containerProcess(600, 3131)
	f.activity(600, 3131, "com.c.Main")
	frame := f.b(600, 600, 3131, "Choreographer#doFrame 1")
	f.e(600, 600, 3131)
	draw := f.b(600, 600, 3131, "DrawFrames setSurfaceName com.c/com.c.Main")
	f.e(600, 600, 3131)
	interactive := f.b(600, 600, 3131, "reportFullyDrawn() for com.c")
	f.e(600, 600, 3131)
	end := f.fin(7002, launchFxSystem, launchFxSysPID, "launching: com.c", "1")
	// The native process dies; a later report naming the same pid belongs to
	// no live generation and is not given to the dead one.
	f.exit(500, 500)
	rs4 := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 500))
	f.e(1800, 1425, 1425)
	l := f.ledger(t)

	n := launchFxInstance(t, l, "native_ability:500/g1#1")
	launchFxEndpointAt(t, n, launchEndpointNativeWindowFirstDraw, launchStatusWitnessed, vsync)
	launchFxEndpointAt(t, n, launchEndpointSystemFirstFrame, launchStatusWitnessed, rs)
	launchFxEndpointAt(t, n, launchEndpointDisplayPresented, launchStatusNotWitnessed, 0)
	launchFxEndpointAt(t, n, launchEndpointInteractive, launchStatusNotWitnessed, 0)
	for _, id := range []string{"native_ability:520/g1#1", "native_ability:520/g1#2"} {
		launchFxEndpointAt(t, launchFxInstance(t, l, id), launchEndpointSystemFirstFrame, launchStatusCandidate, rs2)
	}
	unattributed := map[int]bool{}
	for _, r := range l.Unattributed {
		unattributed[r.firstPoint().Line] = true
	}
	if !unattributed[rs3] || !unattributed[rs4] || unattributed[rs] {
		t.Fatalf("unattributed reports %v", unattributed)
	}
	act := launchFxInstance(t, l, "container_activity:600/g1#1")
	launchFxEndpointAt(t, act, launchEndpointAppFirstFrame, launchStatusWitnessed, frame)
	launchFxEndpointAt(t, act, launchEndpointAppFirstContentDraw, launchStatusWitnessed, draw)
	launchFxEndpointAt(t, act, launchEndpointInteractive, launchStatusWitnessed, interactive)
	launchFxEndpointAt(t, act, launchEndpointDisplayPresented, launchStatusNotWitnessed, 0)
	sl := launchFxInstance(t, l, fmt.Sprintf("container_system_launch:%d/g1:%d:%q:%q#1", launchFxSystem, launchFxSysPID, "launching: com.c", "1"))
	if sl.Anchor.Begin.Line != launch {
		t.Fatalf("launch anchor %+v", sl.Anchor)
	}
	launchFxEndpointAt(t, sl, launchEndpointSystemLaunchComplete, launchStatusWitnessed, end)

	// Negative (Q2): the surface class differs from the activity class, two
	// activities share one class, or the generation self-reports two
	// packages — no first-content-draw witness.
	for _, c := range []struct {
		name   string
		build  func(f *launchFx)
		status string
	}{
		{"class_mismatch", func(f *launchFx) {
			f.activity(600, 3131, "com.c.Main")
			f.span(600, 600, 3131, "DrawFrames setSurfaceName com.c/com.c.Other")
		}, launchStatusNotWitnessed},
		{"class_not_unique", func(f *launchFx) {
			f.activity(600, 3131, "com.c.Main")
			f.activity(600, 3131, "com.c.Main")
			f.span(600, 600, 3131, "DrawFrames setSurfaceName com.c/com.c.Main")
		}, launchStatusAmbiguous},
		{"two_packages", func(f *launchFx) {
			f.activity(600, 3131, "com.c.Main")
			f.span(600, 600, 3131, "DrawFrames setSurfaceName com.c/com.c.Main")
			f.span(600, 600, 3131, "DrawFrames setSurfaceName com.other/com.c.Main")
		}, launchStatusAmbiguous},
		{"no_interactive_token", func(f *launchFx) {
			f.activity(600, 3131, "com.c.Main")
			f.span(600, 600, 3131, "reportFullyDrawn com.c")
		}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newLaunchFx()
			g.containerProcess(600, 3131)
			c.build(g)
			gl := g.ledger(t)
			a := launchFxInstance(t, gl, "container_activity:600/g1#1")
			if c.status == "" {
				launchFxEndpointAt(t, a, launchEndpointInteractive, launchStatusNotWitnessed, 0)
				return
			}
			if ep := launchFxEndpoint(t, a, launchEndpointAppFirstContentDraw); ep.Status != c.status || ep.At != nil {
				t.Fatalf("first content draw %+v want %s", ep, c.status)
			}
		})
	}

	// A frame callback before activityResume is not the first frame: without
	// a later one the endpoint is not witnessed; with one it is that one.
	for _, after := range []bool{false, true} {
		g := newLaunchFx()
		g.containerProcess(600, 3131)
		g.b(600, 600, 3131, "activityStart")
		g.span(600, 600, 3131, "performCreate:com.c.Main")
		g.span(600, 600, 3131, "Choreographer#doFrame 5")
		g.span(600, 600, 3131, "activityResume")
		want, status := 0, launchStatusNotWitnessed
		if after {
			want, status = g.b(600, 600, 3131, "Choreographer#doFrame 6"), launchStatusWitnessed
			g.e(600, 600, 3131)
		}
		g.e(600, 600, 3131)
		launchFxEndpointAt(t, launchFxInstance(t, g.ledger(t), "container_activity:600/g1#1"), launchEndpointAppFirstFrame, status, want)
	}
}

// (h) The ledger carries no ranking: no field names a bottleneck, a dominant
// or longest phase, a top or primary item, or a score; instances and phases
// are ordered by source line, never by duration.
func TestHMC043X1hNoRankingFieldsAndLineOrder(t *testing.T) {
	forbidden := []string{"rank", "bottleneck", "dominant", "longest", "slowest", "top", "primary", "score", "critical", "worst", "main_cause", "culprit"}
	seen := map[reflect.Type]bool{}
	var walk func(rt reflect.Type)
	walk = func(rt reflect.Type) {
		for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice || rt.Kind() == reflect.Map {
			rt = rt.Elem()
		}
		if rt.Kind() != reflect.Struct || seen[rt] {
			return
		}
		seen[rt] = true
		for i := 0; i < rt.NumField(); i++ {
			field := rt.Field(i)
			tag := strings.ToLower(strings.Split(field.Tag.Get("json"), ",")[0] + " " + field.Name)
			for _, word := range forbidden {
				if strings.Contains(tag, word) {
					t.Fatalf("%s.%s (%s) names a ranking", rt.Name(), field.Name, tag)
				}
			}
			walk(field.Type)
		}
	}
	walk(reflect.TypeOf(launchLedger{}))
	walk(reflect.TypeOf(launchWindowProjection{}))
	if !seen[reflect.TypeOf(launchEndpoint{})] || !seen[reflect.TypeOf(launchProcessGeneration{})] {
		t.Fatal("walk did not reach the nested types")
	}

	f := newLaunchFx()
	f.containerProcess(600, 3131)
	// First activity short, second long: order stays by line.
	first := f.activity(600, 3131, "com.c.A")
	second := f.b(600, 600, 3131, "activityStart")
	f.b(600, 600, 3131, "performCreate:com.c.B")
	f.ts += 5 // a long phase
	f.e(600, 600, 3131)
	f.span(600, 600, 3131, "activityResume")
	f.e(600, 600, 3131)
	l := f.ledger(t)
	var acts []launchInstance
	for _, inst := range l.Instances {
		if inst.Kind == launchProtocolContainerApp {
			acts = append(acts, inst)
		}
	}
	if len(acts) != 2 || acts[0].Anchor.Begin.Line != first || acts[1].Anchor.Begin.Line != second {
		t.Fatalf("activities not in line order: %+v", acts)
	}
	for _, inst := range l.Instances {
		for i := 1; i < len(inst.Phases); i++ {
			if inst.Phases[i-1].firstPoint().Line > inst.Phases[i].firstPoint().Line {
				t.Fatalf("%s phases not in line order", inst.ID)
			}
		}
	}
	// Negative: a duration-sorted ledger would put the long activity first;
	// the order above is not that order.
	if !(acts[1].Anchor.Duration.Ms > acts[0].Anchor.Duration.Ms) {
		t.Fatalf("fixture does not distinguish line order from duration order: %v %v", acts[0].Anchor.Duration, acts[1].Anchor.Duration)
	}
}

// (j) NS-COLL-1 inside the ledger: async records pair only within one
// namespace host; the same payload pid, name and cookie on two hosts never
// pair across them.
func TestHMC043X1jAsyncPairingStaysInsideNamespaceHost(t *testing.T) {
	for _, crossHost := range []bool{false, true} {
		t.Run(fmt.Sprintf("cross_host=%v", crossHost), func(t *testing.T) {
			f := newLaunchFx()
			begin := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.j", "1")
			endHost := launchFxSystem
			if crossHost {
				endHost = 7100 // another container's system process, same namespace pid
			}
			end := f.fin(endHost+2, endHost, launchFxSysPID, "launching: com.j", "1")
			l := f.ledger(t)
			var launches []launchInstance
			for _, inst := range l.Instances {
				if inst.Kind == launchProtocolSystemLaunch {
					launches = append(launches, inst)
				}
			}
			if !crossHost {
				if len(launches) != 1 || launches[0].Anchor.Completion != launchCompletionClosed || launches[0].Anchor.Begin.Line != begin || launches[0].Anchor.End.Line != end {
					t.Fatalf("same-host pair %+v", launches)
				}
				return
			}
			if len(launches) != 2 {
				t.Fatalf("cross-host records must stay two instances: %+v", launches)
			}
			for _, inst := range launches {
				if inst.Anchor.Completion == launchCompletionClosed {
					t.Fatalf("cross-host records paired: %+v", inst.Anchor)
				}
			}
		})
	}
}

// (a) The namespace emission set is the leader's closed B/E/C set: a
// non-leader thread's foreign payload never votes, a leader counter does.
func TestHMC043X1aNamespaceEmissionSetIsLeaderBEC(t *testing.T) {
	for _, c := range []struct {
		name  string
		extra func(f *launchFx)
		basis string
		pid   int
		cands []int
	}{
		{"non_leader_foreign_payload_ignored", func(f *launchFx) { f.span(601, 600, 9999, "binder transaction") }, launchNamespaceUnique, 3131, nil},
		{"leader_counter_votes", func(f *launchFx) { f.mark(600, 600, "C|4444|cnt|1") }, launchNamespaceAmbiguous, 0, []int{3131, 4444}},
		{"leader_async_never_votes", func(f *launchFx) { f.s(600, 600, 5555, "async", "1") }, launchNamespaceUnique, 3131, nil},
		{"leader_mixed_own_and_container_payload", func(f *launchFx) { f.span(600, 600, 600, "own namespace work") }, launchNamespaceAmbiguous, 0, []int{3131}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newLaunchFx()
			f.containerProcess(600, 3131)
			c.extra(f)
			l := f.ledger(t)
			g := launchFxGeneration(t, l, 600, 1)
			if g.NamespaceBasis != c.basis || g.NamespacePID != c.pid || !reflect.DeepEqual(g.NamespaceCandidates, c.cands) {
				t.Fatalf("namespace %s/%d %v", g.NamespaceBasis, g.NamespacePID, g.NamespaceCandidates)
			}
		})
	}
}

// (a) A record is owned by its host process generation: exact tokens on a
// row whose header carries no host TGID ("-----") are not admitted, never
// re-owned by payload pid, and the omission is disclosed.
func TestHMC043X1aRowsWithoutHostProcessAreDisclosedNotOwned(t *testing.T) {
	hostless := func(f *launchFx, tid int, payload string) int {
		f.ts += 0.001
		f.lines = append(f.lines, fmt.Sprintf(" t-%d (-----) [000] .... %.6f: tracing_mark_write: %s", tid, f.ts, payload))
		return len(f.lines)
	}
	build := func(withHostless bool) *launchLedger {
		f := newLaunchFx()
		f.wakeupNew(1, 1, 500)
		f.span(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.n"))
		if withHostless {
			hostless(f, 1800, fmt.Sprintf("B|1425|%s|I62", fmt.Sprintf(launchFxRS, 500)))
			hostless(f, 1800, "E|1425")
			hostless(f, 7001, "S|421|launching: com.n|9")
			hostless(f, 7001, "F|421|launching: com.n|9")
		} else {
			f.span(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 500))
			f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.n", "9")
			f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.n", "9")
		}
		return f.ledger(t)
	}
	systemLaunches := func(l *launchLedger) int {
		n := 0
		for _, inst := range l.Instances {
			if inst.Kind == launchProtocolSystemLaunch {
				n++
			}
		}
		return n
	}
	owned := build(false)
	if !owned.Complete || len(owned.Caveats) != 0 {
		t.Fatalf("owned rows: complete=%v caveats=%v", owned.Complete, owned.Caveats)
	}
	n := launchFxInstance(t, owned, "native_ability:500/g1#1")
	if ep := launchFxEndpoint(t, n, launchEndpointSystemFirstFrame); ep.Status != launchStatusWitnessed {
		t.Fatalf("owned report %+v", ep)
	}
	if systemLaunches(owned) != 1 {
		t.Fatalf("owned system launches %d", systemLaunches(owned))
	}

	l := build(true)
	if l.Complete || len(l.Caveats) != 1 || !strings.HasPrefix(l.Caveats[0], "launch_token_rows_without_host_tgid=3;") {
		t.Fatalf("hostless rows: complete=%v caveats=%v", l.Complete, l.Caveats)
	}
	n = launchFxInstance(t, l, "native_ability:500/g1#1")
	launchFxEndpointAt(t, n, launchEndpointSystemFirstFrame, launchStatusNotWitnessed, 0)
	if systemLaunches(l) != 0 || len(l.Instances) != 1 || len(l.Unattributed) != 0 {
		t.Fatalf("hostless rows minted instances=%d unattributed=%d", len(l.Instances), len(l.Unattributed))
	}
	for _, g := range l.Generations {
		if g.Key.HostTGID <= 0 {
			t.Fatalf("generation without host %+v", g.Key)
		}
	}
}

// (c) Instance-owned phases, unattributed gaps, the derived L1 phases of a
// first and a second ability launch, and an extension instance.
func TestHMC043X1cPhasesGapsDerivedAndExtension(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(1, 1, 600)
	atm := f.b(600, 600, 3131, "ActivityThreadMain")
	atmEnd := f.e(600, 600, 3131)
	bind := f.b(600, 600, 3131, "bindApplication")
	f.e(600, 600, 3131)
	f.wakeupNew(1, 1, 500)
	hlapp, _ := f.span(500, 500, 500, launchFxHLApp)
	f.span(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.n"))
	hat := f.b(500, 500, 500, launchFxHAT+"##MainAbility")
	f.e(500, 500, 500)
	f.span(500, 500, 500, fmt.Sprintf(launchFxVsync, 500))
	f.span(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.n"))
	f.span(500, 500, 500, launchFxHAT+"##SecondAbility")
	ext := f.b(500, 500, 500, "H:void OHOS::AbilityRuntime::ExtensionAbilityThread::HandleExtensionTransaction(const Want &)")
	f.e(500, 500, 500)
	// A process-scope event on a worker thread belongs to the generation.
	load, _ := f.span(501, 500, 500, "H:JSPandaFileManager::LoadJSPandaFileSecure:/data/app/entry.abc")
	// 520: the window vsync closes inside the ability transaction, so the
	// page_load anchors are out of order.
	f.wakeupNew(1, 1, 520)
	f.span(520, 520, 520, launchFxHLApp)
	f.span(520, 520, 520, fmt.Sprintf(launchFxHLA, "com.r"))
	f.b(520, 520, 520, launchFxHAT)
	f.span(520, 520, 520, fmt.Sprintf(launchFxVsync, 520))
	f.e(520, 520, 520)
	l := f.ledger(t)

	var genApp bool
	for _, p := range launchFxGeneration(t, l, 500, 1).Phases {
		genApp = genApp || (p.Token == launchTokHandleLaunchApp && p.Begin.Line == hlapp)
	}
	if !genApp {
		t.Fatalf("HandleLaunchApplication is not a generation phase: %+v", launchFxGeneration(t, l, 500, 1).Phases)
	}
	if ev := launchFxGeneration(t, l, 500, 1).Events; len(ev) != 1 || ev[0].Begin.Line != load || ev[0].TID != 501 || ev[0].SourceText != "/data/app/entry.abc" {
		t.Fatalf("generation events %+v", ev)
	}
	// The generation's event list is capped; the overflow is counted.
	capped := newLaunchFx()
	capped.span(530, 530, 530, fmt.Sprintf(launchFxHLA, "com.c"))
	for i := 0; i <= launchGenerationEvents; i++ {
		capped.span(531, 530, 530, "H:SourceTextModule::Instantiate")
	}
	if g := launchFxGeneration(t, capped.ledger(t), 530, 1); len(g.Events) != launchGenerationEvents || g.EventsTruncated != 1 {
		t.Fatalf("event cap: events=%d truncated=%d", len(g.Events), g.EventsTruncated)
	}

	proc := launchFxInstance(t, l, "container_process:600/g1#1")
	if len(proc.Gaps) != 1 || proc.Gaps[0].Begin.Line != atmEnd || proc.Gaps[0].End.Line != bind || proc.Gaps[0].Attribution != "unattributed" || !proc.Gaps[0].Duration.Known || atm >= atmEnd {
		t.Fatalf("gaps %+v", proc.Gaps)
	}
	// Touching records (the next begins at the previous end's timestamp)
	// leave no gap, not a zero-length one.
	touch := newLaunchFx()
	touch.b(640, 640, 3434, "ActivityThreadMain")
	touch.e(640, 640, 3434)
	touch.ts -= 0.001
	touch.span(640, 640, 3434, "bindApplication")
	if gaps := launchFxInstance(t, touch.ledger(t), "container_process:640/g1#1").Gaps; len(gaps) != 0 {
		t.Fatalf("touching records made gaps %+v", gaps)
	}
	n1 := launchFxInstance(t, l, "native_ability:500/g1#1")
	var sawHAT bool
	for _, p := range n1.Phases {
		if p.Token == launchTokAbilityTransaction && p.Begin.Line == hat && p.AbilityName == "MainAbility" && p.Bundle == "" {
			sawHAT = true
		}
	}
	if !sawHAT || n1.Bundle != "com.n" {
		t.Fatalf("ability transaction not owned by its launch: %+v", n1.Phases)
	}
	status := func(inst launchInstance) map[string]string {
		out := map[string]string{}
		for _, p := range inst.DerivedPhases {
			out[p.ID] = p.Status
		}
		return out
	}
	want1 := map[string]string{"process_create": launchStatusWitnessed, "app_ability_load": launchStatusWitnessed, "business_init": launchStatusWitnessed, "page_load": launchStatusWitnessed, "page_refresh": "end_not_witnessed"}
	if got := status(n1); !reflect.DeepEqual(got, want1) {
		t.Fatalf("first launch derived phases %v", got)
	}
	n2 := launchFxInstance(t, l, "native_ability:500/g1#2")
	want2 := map[string]string{"process_create": "belongs_to_first_launch_of_generation", "app_ability_load": "belongs_to_first_launch_of_generation", "business_init": launchStatusWitnessed, "page_load": "end_not_witnessed", "page_refresh": launchStatusNotWitnessed}
	if got := status(n2); !reflect.DeepEqual(got, want2) {
		t.Fatalf("second launch derived phases %v", got)
	}
	if got := status(launchFxInstance(t, l, "native_ability:520/g1#1")); got["page_load"] != "end_precedes_begin" || got["business_init"] != launchStatusWitnessed {
		t.Fatalf("out-of-order anchors %v", got)
	}
	x := launchFxInstance(t, l, "native_extension:500/g1#1")
	if x.Anchor.Begin.Line != ext {
		t.Fatalf("extension anchor %+v", x.Anchor)
	}
	launchFxEndpointAt(t, x, launchEndpointDisplayPresented, launchStatusNotWitnessed, 0)
	launchFxEndpointAt(t, x, launchEndpointInteractive, launchStatusNotWitnessed, 0)
}

// (d) Exact pairing resets: a malformed row of the emitter, a timestamp
// rollback, overlapping duplicate async begins, a host lifecycle boundary of
// an async owner, a stray end after a pair, LIFO alignment through
// non-token records, and rows without a host process.
func TestHMC043X1dPairingResetsAndLifecycle(t *testing.T) {
	f := newLaunchFx()
	reset := f.b(820, 820, 820, "ActivityThreadMain")
	f.mark(820, 820, "B|bad|name")
	f.e(820, 820, 820)
	asyncReset := f.s(7301, 7300, launchFxSysPID, "launching: com.r", "1")
	f.mark(7301, 7300, "B|bad|name")
	f.fin(7301, 7300, launchFxSysPID, "launching: com.r", "1")
	rollback := f.b(830, 830, 830, "ActivityThreadMain")
	f.ts -= 0.01
	f.e(830, 830, 830)
	dup1 := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.d", "2")
	dup2 := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.d", "2")
	f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.d", "2")
	cut := f.s(7201, 7200, launchFxSysPID, "launching: com.k", "3")
	f.exit(7200, 7200)
	paired := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.p", "4")
	pairEnd := f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.p", "4")
	stray := f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.p", "4")
	lifo := f.b(840, 840, 840, "ActivityThreadMain")
	f.b(840, 840, 840, "inner work")
	f.e(840, 840, 840)
	lifoEnd := f.e(840, 840, 840)
	f.add(" t-9 (-----) [000] .... %.6f: tracing_mark_write: S|%d|launching: com.u|5", f.ts+0.001, launchFxSysPID)
	l := f.ledger(t)

	byLine := map[int]launchInstance{}
	for _, inst := range l.Instances {
		byLine[inst.Anchor.firstPoint().Line] = inst
	}
	for line, completion := range map[int]string{
		reset:      launchCompletionPairingReset,
		asyncReset: launchCompletionPairingReset,
		rollback:   launchCompletionPairingReset,
		dup1:       launchCompletionAmbiguous,
		dup2:       launchCompletionAmbiguous,
		cut:        launchCompletionOpenAtLifecycle,
		paired:     launchCompletionClosed,
		stray:      launchCompletionEndOnlyInCapture,
		lifo:       launchCompletionClosed,
	} {
		inst, ok := byLine[line]
		if !ok || inst.Anchor.Completion != completion {
			t.Fatalf("anchor at %d: %+v want %s", line, inst.Anchor, completion)
		}
	}
	if byLine[paired].Anchor.End.Line != pairEnd || byLine[lifo].Anchor.End.Line != lifoEnd {
		t.Fatalf("pair ends %+v / %+v", byLine[paired].Anchor, byLine[lifo].Anchor)
	}
	// Two records of one exact async key are two instances (ordinals 1, 2).
	if byLine[paired].Ordinal != 1 || byLine[stray].Ordinal != 2 || byLine[paired].ID == byLine[stray].ID {
		t.Fatalf("repeated key ordinals %s / %s", byLine[paired].ID, byLine[stray].ID)
	}
	for _, inst := range l.Instances {
		if inst.Package == "com.u" {
			t.Fatalf("a row without a host process minted %s", inst.ID)
		}
	}

	// Fail closed on an unbounded unclosed stack.
	o := newLaunchFx()
	o.b(850, 850, 850, "ActivityThreadMain")
	for i := 0; i < launchSyncStackCap; i++ {
		o.b(850, 850, 850, "nested")
	}
	ol := o.ledger(t)
	if ol.Complete || len(ol.Caveats) == 0 || !strings.Contains(ol.Caveats[0], "launch_ledger_sync_stack_overflow=true") {
		t.Fatalf("overflow complete=%v caveats=%v", ol.Complete, ol.Caveats)
	}
	if inst := launchFxInstance(t, ol, "container_process:850/g1#1"); inst.Anchor.Completion != launchCompletionPairingReset {
		t.Fatalf("overflowed anchor %+v", inst.Anchor)
	}
}

// (f)/(g) System protocol records bind to a launch only by emitter
// generation and byte-equal package (plus the exact completion ordinal);
// desktop reports by exact scene id; the self-reported package relation
// needs an activity class, is published only when unique, and carries the
// creation offset only for a process created in the capture.
func TestHMC043X1fSystemProtocolBindings(t *testing.T) {
	f := newLaunchFx()
	sys := func(payload string) int { return f.mark(7001, launchFxSystem, payload) }
	scene := f.s(3601, 3600, 3600, "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "0")
	sceneF := f.s(3601, 3600, 3600, "H:[Window]startSceneFromIcon bundleName:com.f", "11")
	f.s(3601, 3600, 3600, "H:[Window]startSceneFromIcon bundleName:com.g", "12")
	f.s(3601, 3600, 3600, "H:[Window]startSceneFromIcon bundleName:com.g", "13")
	launchF := sys(fmt.Sprintf("S|%d|launching: com.f|1", launchFxSysPID))
	sys(fmt.Sprintf("S|%d|launching: com.g|2", launchFxSysPID))
	activityS := sys(fmt.Sprintf("S|%d|launchingActivity#3|0", launchFxSysPID))
	otherActivity := sys(fmt.Sprintf("S|%d|launchingActivity#4|1", launchFxSysPID))
	startProc := sys(fmt.Sprintf("B|%d|Start proc: com.f", launchFxSysPID))
	sys(fmt.Sprintf("E|%d", launchFxSysPID))
	f.wakeupNew(1, 1, 600)
	f.containerProcess(600, 3131)
	f.activity(600, 3131, "com.f.Main")
	f.span(600, 600, 3131, "DrawFrames setSurfaceName com.f/com.f.Main")
	splash := f.b(8001, 8000, 964, "DrawFrames setSurfaceName Splash Screen com.f")
	f.e(8001, 8000, 964)
	// com.g: one process self-reports a class no activity created; two other
	// processes both self-report com.g with their own activity class.
	f.containerProcess(610, 3232)
	f.activity(610, 3232, "com.g.Main")
	f.span(610, 610, 3232, "DrawFrames setSurfaceName com.g/com.g.Other")
	completion := f.inst(7001, launchFxSystem, launchFxSysPID, "launchingActivity#3:completed-cold:com.f")
	activityF := f.fin(7002, launchFxSystem, launchFxSysPID, "launchingActivity#3", "0")
	latency := f.b(3601, 3600, 3600, "H:INTERACTION_COMPLETED_LATENCY: sceneId =LAUNCHER_APP_LAUNCH_FROM_ICON, inputTime=1(ms),e2eLatency=2(ms)")
	f.e(3601, 3600, 3600)
	otherLatency := f.b(3601, 3600, 3600, "H:INTERACTION_COMPLETED_LATENCY: sceneId =OTHER_SCENE, e2eLatency=2(ms)")
	f.e(3601, 3600, 3600)
	sys(fmt.Sprintf("F|%d|launching: com.f|1", launchFxSysPID))
	sys(fmt.Sprintf("F|%d|launching: com.g|2", launchFxSysPID))
	f.fin(3601, 3600, 3600, "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "0")
	f.fin(3601, 3600, 3600, "H:[Window]startSceneFromIcon bundleName:com.f", "11")
	l := f.ledger(t)

	lf := launchFxInstance(t, l, fmt.Sprintf("container_system_launch:%d/g1:%d:%q:%q#1", launchFxSystem, launchFxSysPID, "launching: com.f", "1"))
	if lf.Anchor.Begin.Line != launchF || lf.ReportedType != "cold" {
		t.Fatalf("launch com.f %+v", lf)
	}
	obs := map[int]bool{}
	for _, o := range lf.Observations {
		obs[o.firstPoint().Line] = true
	}
	for name, line := range map[string]int{"completion": completion, "launching_activity_begin": activityS, "start_proc": startProc, "splash": splash} {
		if !obs[line] {
			t.Fatalf("launch com.f lacks %s observation at %d: %v", name, line, obs)
		}
	}
	if obs[otherActivity] {
		t.Fatalf("launch com.f took launchingActivity#4 without its completion ordinal")
	}
	for _, o := range lf.Observations {
		if o.firstPoint().Line == completion && (o.Completion != launchCompletionInstant || o.End == nil || o.End.Line != completion || !o.Duration.Known || o.Duration.Ms != 0) {
			t.Fatalf("completion instant %+v", o)
		}
	}
	if activityF <= activityS {
		t.Fatal("fixture order")
	}
	if !launchFxRelation(l, launchRelationSelfReported, lf.ID, "container_process:600/g1#1") || lf.ProcessCreationOffsetMs == nil {
		t.Fatalf("self-reported relation of com.f: %+v offset=%v", l.Relations, lf.ProcessCreationOffsetMs)
	}
	lg := launchFxInstance(t, l, fmt.Sprintf("container_system_launch:%d/g1:%d:%q:%q#1", launchFxSystem, launchFxSysPID, "launching: com.g", "2"))
	for _, r := range l.Relations {
		if r.From == lg.ID && r.Basis == launchRelationSelfReported {
			t.Fatalf("com.g self-report without an activity class related: %+v", r)
		}
		if r.To == lg.ID && r.Basis == launchRelationExactPackage {
			t.Fatalf("two com.g scenes related to one launch: %+v", r)
		}
	}
	var sceneFID, sceneID string
	for _, inst := range l.Instances {
		switch inst.Anchor.firstPoint().Line {
		case sceneF:
			sceneFID = inst.ID
		case scene:
			sceneID = inst.ID
			found := false
			for _, o := range inst.Observations {
				if o.firstPoint().Line == latency {
					found = true
				}
			}
			if !found {
				t.Fatalf("latency report not bound to its scene: %+v", inst.Observations)
			}
			launchFxEndpointAt(t, inst, launchEndpointInteractive, launchStatusNotWitnessed, 0)
		}
	}
	if sceneFID == "" || sceneID == "" || !launchFxRelation(l, launchRelationExactPackage, sceneFID, lf.ID) {
		t.Fatalf("desktop relation missing: %+v", l.Relations)
	}
	unattributed := false
	for _, r := range l.Unattributed {
		if r.firstPoint().Line == otherLatency {
			unattributed = true
		}
	}
	if !unattributed {
		t.Fatal("latency report naming another scene was attributed")
	}

	// Negative: two process generations self-report com.k with their own
	// activity class; no relation, a typed caveat; a process not created in
	// the capture carries no creation offset.
	k := newLaunchFx()
	k.s(7001, launchFxSystem, launchFxSysPID, "launching: com.k", "1")
	for _, host := range []int{620, 630} {
		k.containerProcess(host, host+3000)
		k.activity(host, host+3000, "com.k.Main")
		k.span(host, host, host+3000, "DrawFrames setSurfaceName com.k/com.k.Main")
	}
	k.s(7001, launchFxSystem, launchFxSysPID, "launching: com.m", "2")
	k.containerProcess(640, 3640)
	k.activity(640, 3640, "com.m.Main")
	k.span(640, 640, 3640, "DrawFrames setSurfaceName com.m/com.m.Main")
	kl := k.ledger(t)
	for _, r := range kl.Relations {
		if r.Basis == launchRelationSelfReported && strings.Contains(r.From, "com.k") {
			t.Fatalf("ambiguous self-report related: %+v", r)
		}
	}
	if len(kl.Caveats) != 1 || !strings.Contains(kl.Caveats[0], "launch_self_report_ambiguous=true; package=com.k generations=2") {
		t.Fatalf("caveats %v", kl.Caveats)
	}
	for _, inst := range kl.Instances {
		if inst.Package == "com.m" {
			if !launchFxRelation(kl, launchRelationSelfReported, inst.ID, "container_process:640/g1#1") || inst.ProcessCreationOffsetMs != nil {
				t.Fatalf("com.m relation/offset %+v", inst)
			}
		}
	}
}

// (g) A surface reported before the activity started is not its witness;
// the shell ↔ launch link is time overlap only, and a disjoint ability is
// not linked; an open launch extends to the capture's last row.
func TestHMC043X1gSurfaceOrderAndTimeOverlapOnly(t *testing.T) {
	f := newLaunchFx()
	f.containerProcess(600, 3131)
	f.span(600, 600, 3131, "DrawFrames setSurfaceName com.c/com.c.Main")
	f.activity(600, 3131, "com.c.Main")
	launch := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.c", "1")
	f.span(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.inside"))
	f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.c", "1")
	f.span(510, 510, 510, fmt.Sprintf(launchFxHLA, "com.after"))
	open := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.o", "2")
	f.span(520, 520, 520, fmt.Sprintf(launchFxHLA, "com.during_open"))
	l := f.ledger(t)
	act := launchFxInstance(t, l, "container_activity:600/g1#1")
	launchFxEndpointAt(t, act, launchEndpointAppFirstContentDraw, launchStatusNotWitnessed, 0)
	var closedID, openID string
	for _, inst := range l.Instances {
		switch inst.Anchor.firstPoint().Line {
		case launch:
			closedID = inst.ID
		case open:
			openID = inst.ID
		}
	}
	overlap := func(from, to string) bool {
		for _, r := range l.Relations {
			if r.Basis == launchRelationTimeOverlap && r.From == from && r.To == to {
				if r.Exact {
					t.Fatalf("time overlap marked exact: %+v", r)
				}
				return true
			}
		}
		return false
	}
	if !overlap("native_ability:500/g1#1", closedID) || overlap("native_ability:510/g1#1", closedID) || !overlap("native_ability:520/g1#1", openID) || overlap("native_ability:500/g1#1", openID) {
		t.Fatalf("time overlap relations %+v", l.Relations)
	}
}

// (f) Binding uniqueness guards (fix-up B3/N3/N7): a record binds to one
// instance only when exactly one instance can take it; otherwise it is
// unattributed (counted, never dropped), and the instances say why their
// relayed value is missing.
func TestHMC043X1fBindingUniquenessGuards(t *testing.T) {
	unattributed := func(l *launchLedger, line int) bool {
		for _, r := range l.Unattributed {
			if r.firstPoint().Line == line {
				return true
			}
		}
		return false
	}
	observed := func(inst launchInstance, line int) bool {
		for _, o := range inst.Observations {
			if o.firstPoint().Line == line {
				return true
			}
		}
		return false
	}
	sysLaunchID := func(pkg, cookie string) string {
		return fmt.Sprintf("container_system_launch:%d/g1:%d:%q:%q#1", launchFxSystem, launchFxSysPID, "launching: "+pkg, cookie)
	}
	sceneID := func(name, cookie string) string {
		return fmt.Sprintf("desktop_scene:3600/g1:3600:%q:%q#1", name, cookie)
	}

	// (L18) Two icon launches in one launcher generation: two scenes with
	// the same scene id and one latency record naming that id. The record
	// must not be bound to the first scene (cross-instance substitution).
	f := newLaunchFx()
	f.s(3601, 3600, 3600, "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "0")
	f.fin(3601, 3600, 3600, "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "0")
	f.s(3601, 3600, 3600, "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "1")
	latency := f.b(3601, 3600, 3600, "H:INTERACTION_COMPLETED_LATENCY: sceneId =LAUNCHER_APP_LAUNCH_FROM_ICON, inputTime=1(ms),e2eLatency=2(ms)")
	f.e(3601, 3600, 3600)
	f.fin(3601, 3600, 3600, "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "1")
	// (L14) Two completion ordinals for one launch: its launchingActivity
	// records are bound to no launch.
	f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.n", "5")
	activity5 := f.s(7001, launchFxSystem, launchFxSysPID, "launchingActivity#5", "0")
	f.inst(7001, launchFxSystem, launchFxSysPID, "launchingActivity#5:completed-cold:com.n")
	f.inst(7001, launchFxSystem, launchFxSysPID, "launchingActivity#6:completed-cold:com.n")
	activity5F := f.fin(7001, launchFxSystem, launchFxSysPID, "launchingActivity#5", "0")
	f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.n", "5")
	// (N3) Two launches of one package in one system generation: every
	// package record is unattributed and both launches say it exists but is
	// not bindable.
	f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.p", "3")
	f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.p", "4")
	startProc := f.b(7001, launchFxSystem, launchFxSysPID, "Start proc: com.p")
	f.e(7001, launchFxSystem, launchFxSysPID)
	coldStart := f.s(7001, launchFxSystem, launchFxSysPID, "ColdAppStart:com.p", "9")
	pCompletion := f.inst(7001, launchFxSystem, launchFxSysPID, "launchingActivity#7:completed-cold:com.p")
	f.fin(7001, launchFxSystem, launchFxSysPID, "ColdAppStart:com.p", "9")
	f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.p", "3")
	f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.p", "4")
	l := f.ledger(t)

	for _, cookie := range []string{"0", "1"} {
		if s := launchFxInstance(t, l, sceneID("H:LAUNCHER_APP_LAUNCH_FROM_ICON", cookie)); observed(s, latency) {
			t.Fatalf("latency bound to one of two same-id scenes (cookie %s)", cookie)
		}
	}
	if !unattributed(l, latency) {
		t.Fatal("latency naming two same-id scenes must be unattributed")
	}
	n := launchFxInstance(t, l, sysLaunchID("com.n", "5"))
	if n.ReportedType != "cold" || observed(n, activity5) || observed(n, activity5F) {
		t.Fatalf("launch with two completion ordinals took a launchingActivity record: %+v", n.Observations)
	}
	if !unattributed(l, activity5) {
		t.Fatal("unbound launchingActivity record must be unattributed")
	}
	for _, cookie := range []string{"3", "4"} {
		p := launchFxInstance(t, l, sysLaunchID("com.p", cookie))
		if p.ReportedType != "" || p.ReportedTypeBasis != "completion_record_not_bindable_launch_not_unique" || p.VendorColdAppStart != "not_bindable_launch_not_unique" || len(p.Observations) != 0 {
			t.Fatalf("non-unique launch %s: basis=%s vendor=%s obs=%+v", cookie, p.ReportedTypeBasis, p.VendorColdAppStart, p.Observations)
		}
	}
	for name, line := range map[string]int{"completion": pCompletion, "start_proc": startProc, "cold_app_start": coldStart} {
		if !unattributed(l, line) {
			t.Fatalf("non-bindable %s record dropped instead of unattributed", name)
		}
	}

	// (N7/L08) The sceneId field is parsed on a field boundary of the
	// latency argument, once, as one whole token.
	for _, c := range []struct {
		name, scene, latency string
		bound                bool
	}{
		{"field_at_start", "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "sceneId =LAUNCHER_APP_LAUNCH_FROM_ICON, e2eLatency=2(ms)", true},
		{"field_after_separator", "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "inputTime=1(ms), sceneId =LAUNCHER_APP_LAUNCH_FROM_ICON,e2eLatency=2(ms)", true},
		{"key_inside_another_field", "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "subsceneId =LAUNCHER_APP_LAUNCH_FROM_ICON, e2eLatency=2(ms)", false},
		{"two_scene_fields_matching_first", "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "sceneId =LAUNCHER_APP_LAUNCH_FROM_ICON, sceneId =OTHER, e2eLatency=2(ms)", false},
		{"two_scene_fields_matching_last", "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "sceneId =OTHER, sceneId =LAUNCHER_APP_LAUNCH_FROM_ICON, e2eLatency=2(ms)", false},
		{"value_not_one_token", "H:[Window]startSceneFromIcon bundleName:com.q", "sceneId =[Window]startSceneFromIcon bundleName:com.q, e2eLatency=2(ms)", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			g := newLaunchFx()
			g.s(3601, 3600, 3600, c.scene, "0")
			at := g.b(3601, 3600, 3600, "H:INTERACTION_COMPLETED_LATENCY: "+c.latency)
			g.e(3601, 3600, 3600)
			g.fin(3601, 3600, 3600, c.scene, "0")
			gl := g.ledger(t)
			s := launchFxInstance(t, gl, sceneID(c.scene, "0"))
			if observed(s, at) != c.bound || unattributed(gl, at) == c.bound {
				t.Fatalf("bound=%v want %v; unattributed=%v", observed(s, at), c.bound, unattributed(gl, at))
			}
		})
	}
}

// N5 (R-391-5 Q7): per native ability instance at most one first-frame report
// is witnessed — the first after its anchor row in a single-instance
// generation; a report before the anchor and every later report stay listed
// as candidates with their order. With two instances every report is a
// candidate on each, ordered against each anchor.
func TestHMC043X1gFirstFrameReportOrderN5(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(1, 1, 500)
	f.wakeupNew(1, 1, 520)
	f.row(500, 500, "sched_waking: comm=t pid=500 prio=120 target_cpu=000")
	early := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 500))
	f.e(1800, 1425, 1425)
	anchor, _ := f.span(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.n"))
	first := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 500))
	f.e(1800, 1425, 1425)
	later := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 500))
	f.e(1800, 1425, 1425)
	a1, _ := f.span(520, 520, 520, fmt.Sprintf(launchFxHLA, "com.two"))
	between := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 520))
	f.e(1800, 1425, 1425)
	a2, _ := f.span(520, 520, 520, fmt.Sprintf(launchFxHLA, "com.two"))
	after := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 520))
	f.e(1800, 1425, 1425)
	l := f.ledger(t)
	if anchor >= first || a1 >= between || between >= a2 {
		t.Fatal("fixture order")
	}
	type got struct {
		status, order string
		line          int
	}
	reports := func(id string) []got {
		var out []got
		for _, ep := range launchFxInstance(t, l, id).Endpoints {
			if ep.Kind == launchEndpointSystemFirstFrame {
				line := 0
				if ep.At != nil {
					line = ep.At.Line
				}
				out = append(out, got{ep.Status, ep.Order, line})
			}
		}
		return out
	}
	want := []got{{launchStatusCandidate, launchOrderBeforeAnchor, early}, {launchStatusWitnessed, launchOrderFirstAfterAnchor, first}, {launchStatusCandidate, launchOrderAfterFirstReport, later}}
	if g := reports("native_ability:500/g1#1"); !reflect.DeepEqual(g, want) {
		t.Fatalf("single instance reports %+v, want %+v", g, want)
	}
	want1 := []got{{launchStatusCandidate, launchOrderAfterAnchor, between}, {launchStatusCandidate, launchOrderAfterAnchor, after}}
	want2 := []got{{launchStatusCandidate, launchOrderBeforeAnchor, between}, {launchStatusCandidate, launchOrderAfterAnchor, after}}
	if g := reports("native_ability:520/g1#1"); !reflect.DeepEqual(g, want1) {
		t.Fatalf("first of two instances %+v, want %+v", g, want1)
	}
	if g := reports("native_ability:520/g1#2"); !reflect.DeepEqual(g, want2) {
		t.Fatalf("second of two instances %+v, want %+v", g, want2)
	}
	if len(l.Unattributed) != 0 {
		t.Fatalf("no report may be dropped or unattributed: %+v", l.Unattributed)
	}
}
