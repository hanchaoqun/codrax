package tracequery

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracewire"
)

// HMC-04.3 slices 5–7: the public launch_instances view through both public
// engine entries (Run over an index and the streamed lane). Every case runs
// both and requires byte-identical published views and one face.

func (f *launchFx) write(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "launch.ftrace")
	if err := os.WriteFile(path, []byte(strings.Join(append(f.lines, ""), "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func launchQ(pid int, window ...float64) Query {
	q := Query{View: ViewLaunchInstances, PID: pid}
	if len(window) == 2 {
		q.TimeStart, q.TimeEnd, q.TimeStartSet, q.TimeEndSet = window[0], window[1], true, true
	}
	return q
}

// launchPublic runs both public entries and returns the one published view.
func launchPublic(t *testing.T, path string, q Query) (LaunchInstancesResult, string) {
	t.Helper()
	idx, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	run := Run(idx, q)
	streamed, err := StreamLaunchInstances(context.Background(), path, q)
	if err != nil {
		t.Fatal(err)
	}
	if run.LaunchInstances == nil || streamed.LaunchInstances == nil {
		t.Fatalf("view not published: run=%v stream=%v caveats=%v", run.LaunchInstances, streamed.LaunchInstances, run.Caveats)
	}
	a, _ := json.Marshal(run.LaunchInstances)
	b, _ := json.Marshal(streamed.LaunchInstances)
	if string(a) != string(b) {
		t.Fatalf("public entries differ:\nrun    %s\nstream %s", a, b)
	}
	face := run.WindowTableFaces().Launch
	if face == "" || face != streamed.WindowTableFaces().Launch {
		t.Fatalf("faces run=%q stream=%q", face, streamed.WindowTableFaces().Launch)
	}
	p := *run.LaunchInstances
	if !ValidLaunchInstances(p) {
		t.Fatalf("published view is not valid: %s", a)
	}
	launchPublicCountInvariants(t, p)
	if problems := launchPublicWordProblems(p); len(problems) > 0 {
		t.Fatalf("published view carries words outside its vocabulary or internal names: %v", problems)
	}
	return p, face
}

// launchPublicCountInvariants: every list states its omission as a typed
// count (Q9) and no list exceeds its cap.
func launchPublicCountInvariants(t *testing.T, p LaunchInstancesResult) {
	t.Helper()
	c := p.Counts
	checks := []struct {
		name                string
		shown, listed, omit int
		window, capacity    int
	}{
		{"instances", len(p.Instances), c.ListedInstances, c.OmittedInstances, c.WindowInstances, LaunchInstancesInstanceCap},
		{"relations", len(p.Relations), c.ListedRelations, c.OmittedRelations, c.WindowRelations, LaunchInstancesRelationCap},
		{"unattributed", len(p.Unattributed), c.ListedUnattributed, c.OmittedUnattributed, c.WindowUnattributed, LaunchInstancesRecordCap},
		{"source comments", len(p.SourceComments), c.ListedSourceComments, c.OmittedSourceComments, c.WindowSourceComments, LaunchInstancesRecordCap},
		{"hosts", len(p.Hosts), c.ListedHosts, c.OmittedHosts, c.Hosts, LaunchInstancesHostCap},
	}
	for _, k := range checks {
		if k.shown != k.listed || k.listed+k.omit != k.window || k.listed > k.capacity {
			t.Fatalf("%s: shown=%d listed=%d omitted=%d window=%d cap=%d", k.name, k.shown, k.listed, k.omit, k.window, k.capacity)
		}
	}
	for _, inst := range p.Instances {
		if len(inst.Phases) > LaunchInstancesRecordCap || len(inst.Observations) > LaunchInstancesRecordCap || len(inst.Gaps) > LaunchInstancesRecordCap {
			t.Fatalf("instance list over cap: %s", inst.ID)
		}
	}
}

func launchPublicInstance(t *testing.T, p LaunchInstancesResult, id string) LaunchInstanceView {
	t.Helper()
	for _, inst := range p.Instances {
		if inst.ID == id {
			return inst
		}
	}
	var ids []string
	for _, inst := range p.Instances {
		ids = append(ids, inst.ID)
	}
	t.Fatalf("instance %s not listed; listed %v", id, ids)
	return LaunchInstanceView{}
}

func launchPublicEndpoint(t *testing.T, inst LaunchInstanceView, kind, status, order string, line int) LaunchEndpointView {
	t.Helper()
	for _, ep := range inst.Endpoints {
		if ep.Kind != kind {
			continue
		}
		at := 0
		if ep.At != nil {
			at = ep.At.Line
		}
		if ep.Status != status || ep.Order != order || at != line {
			t.Fatalf("%s %s: got status=%s order=%q line=%d want %s %q %d", inst.ID, kind, ep.Status, ep.Order, at, status, order, line)
		}
		return ep
	}
	t.Fatalf("%s: endpoint %s absent: %+v", inst.ID, kind, inst.Endpoints)
	return LaunchEndpointView{}
}

func launchPublicIDs(p LaunchInstancesResult) []string {
	var ids []string
	for _, inst := range p.Instances {
		ids = append(ids, inst.ID)
	}
	return ids
}

// (a) Mixed native/container processes: a pid selects one host process; a
// container namespace pid equal to a native host never mixes the two.
func TestLaunchInstancesPublicX1aNamespaceSeparation(t *testing.T) {
	for _, collide := range []bool{false, true} {
		t.Run(fmt.Sprintf("collide=%v", collide), func(t *testing.T) {
			f := newLaunchFx()
			ns := 3131
			if collide {
				ns = 2121
			}
			f.wakeupNew(300, 300, 2121)
			f.wakeupNew(400, 400, 600)
			f.span(2121, 2121, 2121, launchFxClear)
			f.containerProcess(600, ns)
			f.span(2121, 2121, 2121, launchFxHLApp)
			f.b(2121, 2121, 2121, fmt.Sprintf(launchFxHLA, "com.n.app"))
			f.e(2121, 2121, 2121)
			f.activity(600, ns, "com.c.Main")
			frame := f.b(600, 600, ns, "Choreographer#doFrame 7")
			f.e(600, 600, ns)
			path := f.write(t)
			native, _ := launchPublic(t, path, launchQ(2121))
			if got := launchPublicIDs(native); !reflect.DeepEqual(got, []string{"native_ability:2121/g1#1"}) {
				t.Fatalf("pid 2121 listed %v", got)
			}
			if native.TargetHostPID != 2121 || native.MembershipAuthority == "" {
				t.Fatalf("pid 2121 scope host=%d authority=%q", native.TargetHostPID, native.MembershipAuthority)
			}
			container, _ := launchPublic(t, path, launchQ(600))
			if got := launchPublicIDs(container); !reflect.DeepEqual(got, []string{"container_process:600/g1#1", "container_activity:600/g1#1"}) {
				t.Fatalf("pid 600 listed %v", got)
			}
			act := launchPublicInstance(t, container, "container_activity:600/g1#1")
			launchPublicEndpoint(t, act, launchEndpointAppFirstFrame, launchStatusWitnessed, "", frame)
			if act.Class != "com.c.Main" || act.ListedBy != "target_process" || act.HostPID != 600 {
				t.Fatalf("activity %+v", act)
			}
			if !collide {
				// The namespace pid resolves to its one host through the
				// process-scope identity, never as a second rule.
				viaNS, _ := launchPublic(t, path, launchQ(3131))
				if viaNS.TargetHostPID != 600 || !reflect.DeepEqual(launchPublicIDs(viaNS), launchPublicIDs(container)) {
					t.Fatalf("namespace pid 3131: host=%d listed %v", viaNS.TargetHostPID, launchPublicIDs(viaNS))
				}
				return
			}
			all, _ := launchPublic(t, path, launchQ(0))
			if len(all.Instances) != 3 || len(all.Hosts) != 2 || all.TargetPID != 0 {
				t.Fatalf("whole capture %v hosts %+v", launchPublicIDs(all), all.Hosts)
			}
		})
	}
}

// (b) Process generations: creation, death and TID reuse split generations;
// the public view lists every generation of the listed instances.
func TestLaunchInstancesPublicX1bProcessGenerations(t *testing.T) {
	f := newLaunchFx()
	created := f.wakeupNew(300, 300, 800)
	f.containerProcess(800, 800)
	died := f.exit(800, 800)
	reused := f.wakeupNew(301, 300, 800)
	f.containerProcess(800, 800)
	p, _ := launchPublic(t, f.write(t), launchQ(800))
	if got := launchPublicIDs(p); !reflect.DeepEqual(got, []string{"container_process:800/g1#1", "container_process:800/g2#1"}) {
		t.Fatalf("listed %v", got)
	}
	if len(p.Generations) != 2 {
		t.Fatalf("generations %+v", p.Generations)
	}
	g1, g2 := p.Generations[0], p.Generations[1]
	if g1.ProcessGeneration != 1 || g1.StartKind != launchStartCreatedInCapture || g1.Start == nil || g1.Start.Line != created || g1.CreatorTID != 300 ||
		g1.EndKind != launchEndDiedInCapture || g1.End == nil || g1.End.Line != died {
		t.Fatalf("g1 %+v", g1)
	}
	if g2.ProcessGeneration != 2 || g2.StartKind != launchStartCreatedInCapture || g2.Start == nil || g2.Start.Line != reused || g2.CreatorTID != 301 || g2.EndKind != launchEndAliveAtCaptureEnd {
		t.Fatalf("g2 %+v", g2)
	}
}

func launchX1cFixture() (*launchFx, map[string]int) {
	f := newLaunchFx()
	at := map[string]int{}
	f.wakeupNew(400, 400, 600)
	f.containerProcess(600, 3131)
	f.b(600, 600, 3131, "Choreographer#doFrame 1")
	f.e(600, 600, 3131)
	at["trampoline"] = f.activity(600, 3131, "com.c.Trampoline")
	f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.c", "-5")
	f.wakeupNew(400, 400, 610)
	f.containerProcess(610, 3232)
	f.activity(610, 3232, "com.o.Main")
	f.b(610, 610, 3232, "Choreographer#doFrame 99")
	f.e(610, 610, 3232)
	at["main"] = f.activity(600, 3131, "com.c.Main")
	at["frame"] = f.b(600, 600, 3131, "Choreographer#doFrame 2")
	f.e(600, 600, 3131)
	at["draw"] = f.b(600, 600, 3131, "DrawFrames setSurfaceName com.c/com.c.Main")
	f.e(600, 600, 3131)
	f.wakeupNew(1, 1, 500)
	f.span(500, 500, 500, launchFxHLApp)
	at["hla1"] = f.b(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.n.app"))
	f.e(500, 500, 500)
	f.span(500, 500, 500, launchFxHAT)
	at["vsync"] = f.b(500, 500, 500, fmt.Sprintf(launchFxVsync, 500))
	f.e(500, 500, 500)
	at["hla2"] = f.b(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.n.app"))
	f.e(500, 500, 500)
	f.span(500, 500, 500, launchFxHAT)
	f.fin(7002, launchFxSystem, launchFxSysPID, "launching: com.c", "-5")
	return f, at
}

// (c) Several instances per process stay separate; an interleaved process's
// launch is never counted into the target's.
func TestLaunchInstancesPublicX1cMultipleInstances(t *testing.T) {
	f, at := launchX1cFixture()
	path := f.write(t)
	p, _ := launchPublic(t, path, launchQ(600))
	tr := launchPublicInstance(t, p, "container_activity:600/g1#1")
	mn := launchPublicInstance(t, p, "container_activity:600/g1#2")
	if tr.Anchor.Begin == nil || tr.Anchor.Begin.Line != at["trampoline"] || mn.Anchor.Begin == nil || mn.Anchor.Begin.Line != at["main"] || tr.Ordinal != 1 || mn.Ordinal != 2 {
		t.Fatalf("activities %+v / %+v", tr.Anchor, mn.Anchor)
	}
	launchPublicEndpoint(t, tr, launchEndpointAppFirstFrame, launchStatusNotWitnessed, "", 0)
	launchPublicEndpoint(t, mn, launchEndpointAppFirstFrame, launchStatusWitnessed, "", at["frame"])
	launchPublicEndpoint(t, mn, launchEndpointAppFirstContentDraw, launchStatusWitnessed, "", at["draw"])
	for _, inst := range p.Instances {
		if inst.HostPID == 610 {
			t.Fatalf("interleaved process counted into the target: %s", inst.ID)
		}
	}
	native, _ := launchPublic(t, path, launchQ(500))
	n1 := launchPublicInstance(t, native, "native_ability:500/g1#1")
	n2 := launchPublicInstance(t, native, "native_ability:500/g1#2")
	if n1.GenerationPhases != "own" || n2.GenerationPhases != "first_launch_of_generation" {
		t.Fatalf("process phases %q / %q", n1.GenerationPhases, n2.GenerationPhases)
	}
	if d := n2.DerivedPhases[0]; d.Phase != "process_create" || d.Status != "belongs_to_first_launch_of_generation" || d.Begin != nil || d.BelongsTo != "first_launch_of_generation" || d.WindowRelation != "" {
		t.Fatalf("second launch process_create %+v", d)
	}
}

// (d) Partial records carry the public completion values, never a length;
// a stray end-only instance is listed, not only counted (Q8).
func TestLaunchInstancesPublicX1dPartialRecords(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(1, 1, 800)
	beforeCapture := f.fin(3600, 3600, 3600, "H:[Window]startSceneFromIcon bundleName:com.d", "1")
	f.sleep(3601, 3600)
	unproven := f.fin(3601, 3600, 3600, "H:LAUNCHER_APP_LAUNCH_FROM_ICON", "0")
	endOnlyLaunch := f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.e", "9")
	openLaunch := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.d", "8")
	openATM := f.b(800, 800, 800, "ActivityThreadMain")
	f.span(810, 810, 810, fmt.Sprintf(launchFxHLA, "com.cut"))
	cut := f.b(810, 810, 810, launchFxHAT)
	f.exit(810, 810)
	closedLaunch := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.f", "10")
	closedEnd := f.fin(7002, launchFxSystem, launchFxSysPID, "launching: com.f", "10")
	p, _ := launchPublic(t, f.write(t), launchQ(0))
	byLine := map[int]LaunchInstanceView{}
	for _, inst := range p.Instances {
		pt := inst.Anchor.Begin
		if pt == nil {
			pt = inst.Anchor.End
		}
		byLine[pt.Line] = inst
	}
	want := map[int]string{beforeCapture: "begin_before_capture", unproven: "end_only_in_capture", endOnlyLaunch: "begin_before_capture",
		openLaunch: "open", openATM: "open", closedLaunch: "closed"}
	for line, completion := range want {
		inst, ok := byLine[line]
		if !ok || inst.Anchor.Completion != completion {
			t.Fatalf("anchor at %d: %+v want %s", line, inst.Anchor, completion)
		}
		if (completion == "closed") != (inst.Anchor.DurationMs != nil) {
			t.Fatalf("anchor at %d length %v", line, inst.Anchor.DurationMs)
		}
	}
	if byLine[closedLaunch].Anchor.End.Line != closedEnd {
		t.Fatalf("closed launch %+v", byLine[closedLaunch].Anchor)
	}
	launchPublicEndpoint(t, byLine[endOnlyLaunch], launchEndpointSystemLaunchComplete, launchStatusWitnessed, "", endOnlyLaunch)
	launchPublicEndpoint(t, byLine[openLaunch], launchEndpointSystemLaunchComplete, launchStatusNotWitnessed, "", 0)
	var cutPhase *LaunchRecordView
	for _, inst := range p.Instances {
		for i := range inst.Phases {
			if inst.Phases[i].Begin != nil && inst.Phases[i].Begin.Line == cut {
				cutPhase = &inst.Phases[i]
			}
		}
	}
	if cutPhase == nil || cutPhase.Completion != "open_at_lifecycle_boundary" || cutPhase.End != nil || cutPhase.DurationMs != nil {
		t.Fatalf("lifecycle-cut phase %+v", cutPhase)
	}
	for _, inst := range p.Instances {
		if inst.Anchor.Completion == launchCompletionOpenAtCaptureEnd {
			t.Fatalf("internal completion value published: %s", inst.ID)
		}
	}
}

// (e) The window selects what is listed and adds in-window lengths beside the
// full ones; instances outside it are counted, not listed.
func TestLaunchInstancesPublicX1eWindowRelations(t *testing.T) {
	f := newLaunchFx()
	first := f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.a", "1")
	f.ts += 0.1
	firstEnd := f.fin(7002, launchFxSystem, launchFxSysPID, "launching: com.a", "1")
	f.ts += 1
	f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.b", "2")
	f.fin(7002, launchFxSystem, launchFxSysPID, "launching: com.b", "2")
	path := f.write(t)
	whole, _ := launchPublic(t, path, launchQ(launchFxSystem))
	if len(whole.Instances) != 2 {
		t.Fatalf("whole capture %v", launchPublicIDs(whole))
	}
	full := whole.Instances[0].Anchor
	if full.Begin.Line != first || full.End.Line != firstEnd || full.DurationMs == nil {
		t.Fatalf("full record %+v", full)
	}
	ws, we := full.Begin.Ts+0.01, full.Begin.Ts+0.02
	p, face := launchPublic(t, path, launchQ(launchFxSystem, ws, we))
	if len(p.Instances) != 1 || p.Counts.TargetInstances != 2 || p.Counts.OutsideWindow != 1 || p.Counts.WindowInstances != 1 {
		t.Fatalf("window listing %v counts %+v", launchPublicIDs(p), p.Counts)
	}
	a := p.Instances[0].Anchor
	if p.Instances[0].WindowRelation != launchWindowSpans || a.WindowRelation != launchWindowSpans || a.InWindowMs == nil || *a.InWindowMs != 10 ||
		a.DurationMs == nil || *a.DurationMs != *full.DurationMs {
		t.Fatalf("spanning record %+v", a)
	}
	again, againFace := launchPublic(t, path, launchQ(launchFxSystem, ws, we))
	if !reflect.DeepEqual(again, p) || againFace != face {
		t.Fatal("one window must publish one face")
	}
	if _, other := launchPublic(t, path, launchQ(launchFxSystem, ws, we+0.001)); other == face {
		t.Fatal("different windows must be different faces")
	}
}

// (f) The launch type is relayed from the system completion record only, and
// a completion that cannot be bound to one launch is not bound.
func TestLaunchInstancesPublicX1fReportedTypeRelayed(t *testing.T) {
	f := newLaunchFx()
	sys := func(payload string) int { return f.mark(7001, launchFxSystem, payload) }
	sys(fmt.Sprintf("S|%d|launching: com.f|1", launchFxSysPID))
	f.inst(7001, launchFxSystem, launchFxSysPID, "launchingActivity#3:completed-hot:com.f")
	sys(fmt.Sprintf("S|%d|launching: com.z|6", launchFxSysPID))
	sys(fmt.Sprintf("S|%d|launching: com.z|7", launchFxSysPID))
	f.inst(7001, launchFxSystem, launchFxSysPID, "launchingActivity#9:completed-warm:com.z")
	for _, p := range []string{"com.f|1", "com.z|6", "com.z|7"} {
		sys(fmt.Sprintf("F|%d|launching: %s", launchFxSysPID, p))
	}
	p, _ := launchPublic(t, f.write(t), launchQ(launchFxSystem))
	z := 0
	for _, inst := range p.Instances {
		switch inst.Package {
		case "com.f":
			if inst.ReportedType != "hot" || inst.ReportedTypeBasis != "relayed_from_completion_record" {
				t.Fatalf("com.f %+v", inst)
			}
		case "com.z":
			z++
			if inst.ReportedType != "" || inst.ReportedTypeBasis != "completion_record_not_bindable_launch_not_unique" {
				t.Fatalf("com.z bound a completion %+v", inst)
			}
		}
	}
	if z != 2 {
		t.Fatalf("com.z instances %d", z)
	}
}

// (g) Endpoints: N5 — a single-instance generation's first report after its
// launch row is witnessed, earlier and later reports stay listed candidates
// with their order; several launches keep every report a candidate (Q7); a
// report naming no instance is unattributed and listed.
func TestLaunchInstancesPublicX1gEndpointsAndReportOrder(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(1, 1, 500)
	f.wakeupNew(1, 1, 520)
	early := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 500))
	f.e(1800, 1425, 1425)
	f.span(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.n"))
	vsync := f.b(500, 500, 500, fmt.Sprintf(launchFxVsync, 500))
	f.e(500, 500, 500)
	first := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 500))
	f.e(1800, 1425, 1425)
	later := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 500))
	f.e(1800, 1425, 1425)
	f.span(520, 520, 520, fmt.Sprintf(launchFxHLA, "com.two"))
	f.span(520, 520, 520, fmt.Sprintf(launchFxHLA, "com.two"))
	shared := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 520))
	f.e(1800, 1425, 1425)
	stray := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 4242))
	f.e(1800, 1425, 1425)
	path := f.write(t)
	one, _ := launchPublic(t, path, launchQ(500))
	n := launchPublicInstance(t, one, "native_ability:500/g1#1")
	launchPublicEndpoint(t, n, launchEndpointNativeWindowFirstDraw, launchStatusWitnessed, "", vsync)
	var reports []LaunchEndpointView
	for _, ep := range n.Endpoints {
		if ep.Kind == launchEndpointSystemFirstFrame {
			reports = append(reports, ep)
		}
	}
	wantReports := []struct {
		status, order string
		line          int
	}{{launchStatusCandidate, launchOrderBeforeAnchor, early}, {launchStatusWitnessed, launchOrderFirstAfterAnchor, first}, {launchStatusCandidate, launchOrderAfterFirstReport, later}}
	if len(reports) != len(wantReports) {
		t.Fatalf("reports %+v", reports)
	}
	for i, w := range wantReports {
		if r := reports[i]; r.Status != w.status || r.Order != w.order || r.At == nil || r.At.Line != w.line {
			t.Fatalf("report %d: %+v want %+v", i, r, w)
		}
	}
	two, _ := launchPublic(t, path, launchQ(520))
	for _, id := range []string{"native_ability:520/g1#1", "native_ability:520/g1#2"} {
		inst := launchPublicInstance(t, two, id)
		for _, ep := range inst.Endpoints {
			if ep.Kind == launchEndpointSystemFirstFrame && (ep.Status != launchStatusCandidate || ep.At == nil || ep.At.Line != shared) {
				t.Fatalf("%s report %+v", id, ep)
			}
		}
	}
	all, _ := launchPublic(t, path, launchQ(0))
	found := false
	for _, r := range all.Unattributed {
		if r.Begin != nil && r.Begin.Line == stray && r.ReportedPID == 4242 {
			found = true
		}
	}
	if !found || all.Counts.WindowUnattributed == 0 {
		t.Fatalf("stray report not listed: %+v", all.Unattributed)
	}
}

// (h) No ranking, score or cause field exists; instances are in line order.
func TestLaunchInstancesPublicX1hNoRankingAndLineOrder(t *testing.T) {
	f, _ := launchX1cFixture()
	p, _ := launchPublic(t, f.write(t), launchQ(0))
	raw, _ := json.Marshal(p)
	var tree any
	_ = json.Unmarshal(raw, &tree)
	var keys []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, c := range x {
				keys = append(keys, k)
				walk(c)
			}
		case []any:
			for _, c := range x {
				walk(c)
			}
		}
	}
	walk(tree)
	for _, k := range keys {
		for _, banned := range []string{"rank", "score", "priority", "bottleneck", "cause", "weight", "longest", "top"} {
			if strings.Contains(k, banned) {
				t.Fatalf("ranking/cause field %q published", k)
			}
		}
	}
	lines := make([]int, 0, len(p.Instances))
	for _, inst := range p.Instances {
		pt := inst.Anchor.Begin
		if pt == nil {
			pt = inst.Anchor.End
		}
		lines = append(lines, pt.Line)
	}
	if !sort.IntsAreSorted(lines) {
		t.Fatalf("instances not in line order: %v", lines)
	}
}

// (i) A SQLite app_startup interval is relayed as a typed comment row, never
// an instance; the text protocol instance stays a standard row.
func TestLaunchInstancesPublicX1iSourceTableCommentsStayComments(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(400, 400, 600)
	f.containerProcess(600, 600)
	f.activity(600, 600, "com.c.Main")
	owner := int64(600)
	for i, endpoint := range []string{"begin", "end"} {
		row := tracewire.ProcessInterval{Endpoint: endpoint, Origin: tracewire.MarkerNameOrigin{SourceTable: "app_startup", Name: tracewire.HiSysEventName{Status: "null_reference"},
			Record: &tracewire.MarkerSourceRecord{RowID: 7, OwnerPID: &owner, StartNS: 10_002_000_000, EndNS: 10_009_000_000}}}
		wire, err := tracewire.FormatProcessInterval(row)
		if err != nil {
			t.Fatal(err)
		}
		f.lines = append(f.lines, wire)
		_ = i
	}
	path := f.write(t)
	p, _ := launchPublic(t, path, launchQ(600))
	if len(p.SourceComments) != 1 || p.SourceComments[0].Visibility != launchVisibilityTypedCommentOnly || p.SourceComments[0].RowID != 7 || p.SourceComments[0].OwnerPID != 600 {
		t.Fatalf("source comment rows %+v", p.SourceComments)
	}
	if got := launchPublicIDs(p); !reflect.DeepEqual(got, []string{"container_process:600/g1#1", "container_activity:600/g1#1"}) {
		t.Fatalf("a comment row minted an instance: %v", got)
	}
	for _, inst := range p.Instances {
		if inst.Visibility != launchVisibilityStandardRow || inst.Anchor.Visibility != launchVisibilityStandardRow {
			t.Fatalf("text instance visibility %+v", inst)
		}
	}
	other, _ := launchPublic(t, path, launchQ(400))
	if len(other.SourceComments) != 0 {
		t.Fatalf("another process's comment rows listed: %+v", other.SourceComments)
	}
}

// (j) Async records written by different host processes never pair, through
// the public view too.
func TestLaunchInstancesPublicX1jAsyncPairingInsideHost(t *testing.T) {
	f := newLaunchFx()
	f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.j", "1")
	f.fin(7102, 7100, launchFxSysPID, "launching: com.j", "1")
	p, _ := launchPublic(t, f.write(t), launchQ(0))
	if len(p.Instances) != 2 {
		t.Fatalf("cross-host records %v", launchPublicIDs(p))
	}
	for _, inst := range p.Instances {
		if inst.Anchor.Completion == "closed" {
			t.Fatalf("cross-host records paired %+v", inst.Anchor)
		}
	}
}

// Q9: caps state their omissions; the exact relations of an omitted instance
// are counted, never cut silently.
func TestLaunchInstancesPublicCapsStateOmissions(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(400, 400, 600)
	f.containerProcess(600, 600)
	for i := 0; i < 30; i++ {
		f.activity(600, 600, fmt.Sprintf("com.c.A%d", i))
	}
	for i := 0; i < LaunchInstancesRecordCap+2; i++ {
		f.span(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 4242))
	}
	p, _ := launchPublic(t, f.write(t), launchQ(600))
	if p.Counts.ListedInstances != LaunchInstancesInstanceCap || p.Counts.OmittedInstances != 31-LaunchInstancesInstanceCap {
		t.Fatalf("instance cap counts %+v", p.Counts)
	}
	if p.Counts.ListedRelations != LaunchInstancesRelationCap || p.Counts.OmittedRelations != 30-LaunchInstancesRelationCap {
		t.Fatalf("relation cap counts %+v", p.Counts)
	}
	all, _ := launchPublic(t, f.write(t), launchQ(0))
	if all.Counts.ListedUnattributed != LaunchInstancesRecordCap || all.Counts.OmittedUnattributed != 2 {
		t.Fatalf("unattributed cap counts %+v", all.Counts)
	}
}

// Q2: exact launch tokens on rows without a host process are disclosed and
// make the view incomplete; they are never assigned to a process.
func TestLaunchInstancesPublicHostlessRowsAreDisclosed(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(400, 400, 600)
	f.containerProcess(600, 600)
	f.ts += 0.001
	f.lines = append(f.lines, fmt.Sprintf(" t-600 [000] .... %.6f: tracing_mark_write: B|600|activityStart", f.ts))
	p, _ := launchPublic(t, f.write(t), launchQ(0))
	if p.Complete {
		t.Fatal("hostless launch rows must make the view incomplete")
	}
	disclosed := false
	for _, c := range p.Caveats {
		disclosed = disclosed || strings.HasPrefix(c, "launch_token_rows_without_host_tgid=1;")
	}
	if !disclosed || len(p.Instances) != 1 {
		t.Fatalf("caveats %v instances %v", p.Caveats, launchPublicIDs(p))
	}
}

// The whole-capture build is memoized per source generation: every window
// and both entries read one build.
func TestLaunchInstancesBuildOncePerSourceGeneration(t *testing.T) {
	f, _ := launchX1cFixture()
	path := f.write(t)
	scans, _ := launchLedgerMemo.counters()
	launchPublic(t, path, launchQ(0))
	launchPublic(t, path, launchQ(600))
	launchPublic(t, path, launchQ(600, 10, 10.02))
	if after, _ := launchLedgerMemo.counters(); after-scans != 1 {
		t.Fatalf("builds for one source generation = %d", after-scans)
	}
	// A new generation of the same path is a new build.
	f.span(500, 500, 500, launchFxHAT)
	if err := os.WriteFile(path, []byte(strings.Join(append(f.lines, ""), "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	launchPublic(t, path, launchQ(0))
	if after, _ := launchLedgerMemo.counters(); after-scans != 2 {
		t.Fatalf("a changed source must be rebuilt: builds=%d", after-scans)
	}
}

// The launch face names exactly what the projection reads: perturbing any
// other query field changes neither the published view nor its face.
func TestLaunchInstancesReadsOnlyItsFaceInputs(t *testing.T) {
	f, _ := launchX1cFixture()
	path := f.write(t)
	idx, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	base := normalizeQuery(idx, launchQ(600, 10, 10.05))
	want, wantFace := buildLaunchInstances(idx, base)
	wantRaw, _ := json.Marshal(want)
	read := map[string]bool{"View": true, "PID": true, "TimeStart": true, "TimeEnd": true, "TimeStartSet": true, "TimeEndSet": true, "TraceFlavorHint": true}
	typ := reflect.TypeOf(base)
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !field.IsExported() || read[field.Name] {
			continue
		}
		q := base
		v := reflect.ValueOf(&q).Elem().Field(i)
		switch v.Kind() {
		case reflect.String:
			v.SetString("x")
		case reflect.Int, reflect.Int64:
			v.SetInt(7)
		case reflect.Float64:
			v.SetFloat(3.5)
		case reflect.Bool:
			v.SetBool(!v.Bool())
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		default:
			t.Fatalf("unclassified query field %s (%s)", field.Name, v.Kind())
		}
		got, face := buildLaunchInstances(idx, q)
		raw, _ := json.Marshal(got)
		if string(raw) != string(wantRaw) || face != wantFace {
			t.Fatalf("query field %s changed the launch view or its face", field.Name)
		}
	}
	for _, perturb := range []func(*Query){
		func(q *Query) { q.PID = 610 },
		func(q *Query) { q.TimeEnd += 0.001 },
		func(q *Query) { q.TraceFlavorHint = TraceFlavorHarmonyHitrace },
	} {
		q := base
		perturb(&q)
		if _, face := buildLaunchInstances(idx, q); face == wantFace {
			t.Fatal("a read input must change the face")
		}
	}
}

// One teaching source: each public completion value has exactly one
// definition, the legend and the tool-result head are built from the same
// parts, the selection row carries none of them, and no internal identity
// basis or table row name reaches model-facing text.
func TestLaunchInstancesTeachingSingleSource(t *testing.T) {
	for _, value := range []string{"closed", "open", "begin_before_capture", "end_only_in_capture", "open_at_lifecycle_boundary", "pairing_reset_by_malformed_row", "ambiguous_duplicate_begin", "instant", "end_precedes_begin"} {
		if n := strings.Count(LaunchInstancesCompletionTeaching, "; "+value+" = ") + strings.Count(LaunchInstancesCompletionTeaching, ": "+value+" = "); n != 1 && value != "end_precedes_begin" {
			t.Fatalf("completion %s defined %d times", value, n)
		}
		if !strings.Contains(LaunchInstancesLegend, value) || !strings.Contains(LaunchInstancesResultTeaching, value) {
			t.Fatalf("completion %s missing from a teaching surface", value)
		}
	}
	if strings.Count(LaunchInstancesResultTeaching, "end_precedes_begin means") != 1 || strings.Count(launchTeachingDerived, "end_precedes_begin means") != 1 {
		t.Fatal("derived end_precedes_begin must have one definition")
	}
	// The answer stage reads every part a listed instance is stated in
	// (completion, instance, derived phases, endpoints and relations, window
	// relations, limits); the tool result adds the async pairing rule.
	if !strings.HasPrefix(LaunchInstancesLegend, LaunchInstancesCompletionTeaching) ||
		LaunchInstancesResultTeaching != LaunchInstancesLegend+" "+launchTeachingAsync || !strings.Contains(launchTeachingAsync, AsyncSpanPairingRule) {
		t.Fatal("teaching surfaces are not built from one source")
	}
	for name, part := range map[string]string{"completion": LaunchInstancesCompletionTeaching, "instance": launchTeachingInstance, "derived": launchTeachingDerived,
		"endpoints": launchTeachingEndpoints, "window": launchTeachingWindow, "limits": launchTeachingLimits} {
		if strings.Count(LaunchInstancesLegend, part) != 1 || strings.Count(LaunchInstancesResultTeaching, part) != 1 {
			t.Fatalf("teaching part %s is not in the legend once", name)
		}
		if strings.Contains(LaunchInstancesTeaching, part) {
			t.Fatalf("teaching part %s is in the selection row", name)
		}
	}
	// The selection row states what the view lists, its parameters, the
	// default window and the optional pid; no definition, no pairing rule.
	for _, s := range []string{"lists app launch instances recognised from exact launch protocol rows over the whole capture, with their records, phases, endpoints and exact relations",
		"Parameters: time_start/time_end and an optional process pid (the launched app's process id",
		"Pass the question's window; without time_start/time_end the window is the whole capture."} {
		if !strings.Contains(LaunchInstancesTeaching, s) {
			t.Fatalf("the selection row lacks %q", s)
		}
	}
	if strings.Contains(LaunchInstancesTeaching, AsyncSpanPairingRule) || strings.Contains(LaunchInstancesTeaching, " = ") {
		t.Fatal("the selection row carries the pairing rule or a definition")
	}
	// The capability rows (trace_capabilities / trace_catalog) carry the
	// same selection row, like every other view's capability rows.
	views, metrics := 0, 0
	for _, v := range capabilityViewDescriptors() {
		if v.View == ViewLaunchInstances {
			views++
			if len(v.Limitations) != 1 || v.Limitations[0] != LaunchInstancesTeaching {
				t.Fatalf("launch capability view row limitations %q", v.Limitations)
			}
		}
	}
	for _, m := range capabilityMetricDescriptors() {
		if m.ID == ViewLaunchInstances {
			metrics++
			if len(m.Limitations) != 1 || m.Limitations[0] != LaunchInstancesTeaching {
				t.Fatalf("launch capability metric row limitations %q", m.Limitations)
			}
		}
	}
	if views != 1 || metrics != 1 {
		t.Fatalf("launch capability rows: views=%d metrics=%d", views, metrics)
	}
	for _, internal := range []string{launchTokenTableVersion, processScopeBasisNamespacePID, processScopeBasisHostTGID, "open_at_capture_end", "launchLedger", "processScopeIdentity"} {
		for _, s := range []string{LaunchInstancesTeaching, LaunchInstancesLegend, LaunchInstancesResultTeaching} {
			if strings.Contains(s, internal) {
				t.Fatalf("internal name %q in model-facing teaching", internal)
			}
		}
	}
}

// A pid lists the instances tied to it by exact relations transitively (the
// desktop scene reaches the process through the system launch); records of a
// listed instance outside the window have a known zero in-window length.
// launchClosureFx: a desktop scene tied by its package token to a system
// launch, which the container process self-reports; the scene reaches the
// process in two exact hops.
func launchClosureFx() (f *launchFx, startProc, act, draw int) {
	f = newLaunchFx()
	sys := func(payload string) int { return f.mark(7001, launchFxSystem, payload) }
	f.s(3601, 3600, 3600, "H:[Window]startSceneFromIcon bundleName:com.f", "11")
	sys(fmt.Sprintf("S|%d|launching: com.f|1", launchFxSysPID))
	startProc = sys(fmt.Sprintf("B|%d|Start proc: com.f", launchFxSysPID))
	sys(fmt.Sprintf("E|%d", launchFxSysPID))
	f.wakeupNew(1, 1, 600)
	f.containerProcess(600, 3131)
	act = f.activity(600, 3131, "com.f.Main")
	draw, _ = f.span(600, 600, 3131, "DrawFrames setSurfaceName com.f/com.f.Main")
	sys(fmt.Sprintf("F|%d|launching: com.f|1", launchFxSysPID))
	f.fin(3601, 3600, 3600, "H:[Window]startSceneFromIcon bundleName:com.f", "11")
	return f, startProc, act, draw
}

func TestLaunchInstancesPublicExactRelationClosureAndOutsideRecords(t *testing.T) {
	f, startProc, act, draw := launchClosureFx()
	path := f.write(t)
	whole, _ := launchPublic(t, path, launchQ(600))
	kinds := map[string]string{}
	for _, inst := range whole.Instances {
		kinds[inst.Kind] = inst.ListedBy
	}
	if kinds["desktop_scene"] != "exact_relation" || kinds["container_system_launch"] != "exact_relation" || kinds["container_activity"] != "target_process" {
		t.Fatalf("exact relation closure %v (%v)", kinds, launchPublicIDs(whole))
	}
	var actTs, drawTs float64
	for _, inst := range whole.Instances {
		if inst.Kind == "container_activity" {
			actTs = inst.Anchor.Begin.Ts
		}
	}
	drawTs = actTs + float64(draw-act)*0.001
	p, _ := launchPublic(t, path, launchQ(600, actTs, drawTs))
	checked := false
	for _, inst := range p.Instances {
		if inst.Kind != "container_system_launch" {
			continue
		}
		for _, o := range inst.Observations {
			if o.Begin != nil && o.Begin.Line == startProc {
				checked = true
				if o.WindowRelation != launchWindowOutside || o.InWindowMs == nil || *o.InWindowMs != 0 {
					t.Fatalf("outside record %+v", o)
				}
			}
		}
	}
	if !checked {
		t.Fatalf("system launch observation not listed: %v", launchPublicIDs(p))
	}
}

// Several causally compatible trace artifacts are not joined: the view says so
// instead of choosing one.
func TestLaunchInstancesRefusesSeveralArtifacts(t *testing.T) {
	idx := &Index{Path: "bundle", TraceArtifacts: []TraceArtifactSource{{Kind: "ftrace", CausalCompatible: true}, {Kind: "ftrace", CausalCompatible: true}, {Kind: "perftrace", CausalCompatible: true}}}
	p, face := buildLaunchInstances(idx, launchQ(0, 1, 2))
	if p.Status == "available" || !strings.HasPrefix(p.Reason, "launch_instances_multi_artifact=true; artifacts=2;") || face != "" || len(p.Instances) != 0 {
		t.Fatalf("several artifacts: %+v face=%q", p, face)
	}
	idx.TraceArtifacts = idx.TraceArtifacts[2:]
	if p, _ := buildLaunchInstances(idx, launchQ(0, 1, 2)); !strings.HasPrefix(p.Reason, "launch_instances_source_unavailable=true;") {
		t.Fatalf("no source: %+v", p)
	}
}

// The closure over exact relations does not depend on the order relations
// were recorded in: every order lists the same instances.
func TestLaunchInstancesClosureIsTransitiveInEveryRelationOrder(t *testing.T) {
	f, _, _, _ := launchClosureFx()
	l := f.ledger(t)
	w := launchWindow{Start: 0, End: 100}
	scope := launchInstancesScope{host: 600, identity: processScopeIdentity{Basis: processScopeBasisHostTGID}}
	want := launchPublicIDs(projectLaunchInstances(l, "p", w, 600, scope))
	if len(want) < 3 {
		t.Fatalf("closure fixture lists %v", want)
	}
	exact := 0
	for _, r := range l.Relations {
		if r.Exact {
			exact++
		}
	}
	if exact < 2 {
		t.Fatalf("fixture needs two exact hops: %+v", l.Relations)
	}
	reversed := *l
	reversed.Relations = append([]launchRelation(nil), l.Relations...)
	for i, j := 0, len(reversed.Relations)-1; i < j; i, j = i+1, j-1 {
		reversed.Relations[i], reversed.Relations[j] = reversed.Relations[j], reversed.Relations[i]
	}
	if got := launchPublicIDs(projectLaunchInstances(&reversed, "p", w, 600, scope)); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("relation order changed the listing: %v vs %v", got, want)
	}
}

// A relation that is time overlap only never lists an instance under a pid.
func TestLaunchInstancesPublicTimeOverlapNeverLists(t *testing.T) {
	f := newLaunchFx()
	f.s(7001, launchFxSystem, launchFxSysPID, "launching: com.c", "1")
	f.span(500, 500, 500, fmt.Sprintf(launchFxHLA, "com.inside"))
	f.fin(7001, launchFxSystem, launchFxSysPID, "launching: com.c", "1")
	path := f.write(t)
	all, _ := launchPublic(t, path, launchQ(0))
	overlap := false
	for _, r := range all.Relations {
		if r.Relation == launchRelationTimeOverlap && !r.Exact {
			overlap = true
		}
	}
	if !overlap {
		t.Fatalf("fixture has no time-overlap relation: %+v", all.Relations)
	}
	p, _ := launchPublic(t, path, launchQ(500))
	if ids := launchPublicIDs(p); len(ids) != 1 || ids[0] != "native_ability:500/g1#1" {
		t.Fatalf("pid 500 lists %v", ids)
	}
}

// An unattributed first-frame report emitted by the render service but
// naming the target process is listed under that process's pid.
func TestLaunchInstancesPublicUnattributedReportNamingTheProcess(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(1, 1, 600)
	f.containerProcess(600, 3131)
	f.activity(600, 3131, "com.c.Main")
	rs := f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 600))
	f.e(1800, 1425, 1425)
	path := f.write(t)
	p, _ := launchPublic(t, path, launchQ(600))
	found := false
	for _, r := range p.Unattributed {
		if r.Begin != nil && r.Begin.Line == rs && r.ReportedPID == 600 {
			found = true
		}
	}
	if !found {
		t.Fatalf("report naming pid 600 not listed under it: %+v", p.Unattributed)
	}
	if q, _ := launchPublic(t, path, launchQ(1425)); len(q.Unattributed) != 1 {
		t.Fatalf("report not listed under its emitter: %+v", q.Unattributed)
	}
}

// Without a time bound the window is the bounds of every row's timestamp,
// whatever the row order.
func TestLaunchInstancesDefaultWindowIsTheRowTimestampBounds(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(1, 1, 600)
	f.containerProcess(600, 3131)
	f.activity(600, 3131, "com.c.Main")
	last := f.ts
	f.lines = append(f.lines, fmt.Sprintf(" t-%d (%5d) [000] .... %.6f: %s", 900, 900, 5.5, "sched_wakeup_new: comm=x pid=901 prio=120 target_cpu=001"))
	path := f.write(t)
	p, _ := launchPublic(t, path, launchQ(0))
	if p.Window.StartTs != 5.5 || math.Abs(p.Window.EndTs-last) > 1e-9 {
		t.Fatalf("default window %+v, want [5.5, %.6f]", p.Window, last)
	}
}

// Every list of an instance is capped at the record cap with its omitted
// count.
func TestLaunchInstancesInstanceListsStateOmissions(t *testing.T) {
	n := LaunchInstancesRecordCap + 3
	var inst launchInstance
	for i := 0; i < n; i++ {
		b, e := launchPoint{Line: 2*i + 1, Ts: float64(i)}, launchPoint{Line: 2*i + 2, Ts: float64(i) + 0.5}
		r := launchRecord{Begin: &b, End: &e, Completion: launchCompletionClosed}
		inst.Phases = append(inst.Phases, r)
		inst.Observations = append(inst.Observations, r)
		inst.Gaps = append(inst.Gaps, launchGap{Begin: e, End: launchPoint{Line: 2*i + 3, Ts: float64(i) + 1}, Attribution: "unattributed"})
		inst.Endpoints = append(inst.Endpoints, launchNotWitnessed(launchEndpointSystemFirstFrame, "fixture"))
	}
	v := launchInstanceView(inst, "target_process", launchWindowInside, launchWindow{Start: 0, End: 100}, &launchLedger{})
	if len(v.Phases) != LaunchInstancesRecordCap || v.OmittedPhases != 3 || len(v.Observations) != LaunchInstancesRecordCap || v.OmittedObservations != 3 ||
		len(v.Gaps) != LaunchInstancesRecordCap || v.OmittedGaps != 3 || len(v.Endpoints) != LaunchInstancesRecordCap || v.OmittedEndpoints != 3 {
		t.Fatalf("caps: phases %d/%d observations %d/%d gaps %d/%d endpoints %d/%d", len(v.Phases), v.OmittedPhases, len(v.Observations), v.OmittedObservations,
			len(v.Gaps), v.OmittedGaps, len(v.Endpoints), v.OmittedEndpoints)
	}
}

// Queries that list different instances never share a face: the pid and
// the window are face inputs.
func TestLaunchInstancesFaceKeysThePidAndTheWindow(t *testing.T) {
	f, _, act, draw := launchClosureFx()
	path := f.write(t)
	faces := map[string]string{}
	for name, q := range map[string]Query{"all": launchQ(0, 10, 11), "600": launchQ(600, 10, 11), "3600": launchQ(3600, 10, 11), "600-narrow": launchQ(600, 10+float64(act)*0.001, 10+float64(draw)*0.001)} {
		_, face := launchPublic(t, path, q)
		for other, otherFace := range faces {
			if otherFace == face {
				t.Fatalf("queries %s and %s share face %s", name, other, face)
			}
		}
		faces[name] = face
	}
}
