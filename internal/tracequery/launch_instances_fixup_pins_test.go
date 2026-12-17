package tracequery

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/tracewire"
)

// §391 p1v fix-up pins (critic B1, B4, N3, N4): the published start basis,
// the pid scope rule of every identity basis, the window filter of
// unattributed rows, derived phases out of order, the name cap, ownerless
// comment rows, the closure through a generation reference, the view cap
// check, the ledger memo key and source generation, the stream entry's
// source validation, the default window over a windowed index and a
// singleflight waiter after the leader's cancellation.

// A pool-specialized process states its start by the protocol row's text;
// the derived phases bound by that start name it the same way.
func TestLaunchInstancesPublishStartBasisAsProtocolText(t *testing.T) {
	f := newLaunchFx()
	// Lifecycle rows are captured (another process's creation), so a
	// process without its own creation row and with a specialization row
	// was pool-specialized.
	f.wakeupNew(1, 1, 900)
	f.span(2121, 2121, 2121, launchFxClear)
	f.span(2121, 2121, 2121, launchFxHLApp)
	f.span(2121, 2121, 2121, fmt.Sprintf(launchFxHLA, "com.n.app"))
	p, _ := launchPublic(t, f.write(t), launchQ(2121))
	if len(p.Generations) != 1 || p.Generations[0].StartKind != launchStartPoolSpecialized || p.Generations[0].StartBasis != "AppSpawnExecuteClearEnvHook" {
		t.Fatalf("pool-specialized start basis %+v", p.Generations)
	}
	for _, d := range p.Generations[0].Intervals {
		if d.Phase == launchIntervalForkToSpecialization && d.BeginRecord != "process start (AppSpawnExecuteClearEnvHook)" {
			t.Fatalf("fork interval begin %q", d.BeginRecord)
		}
	}
	for _, inst := range p.Instances {
		for _, ep := range inst.Endpoints {
			if ep.Kind == launchEndpointDisplayPresented && ep.Basis != launchBasisNoPresentationRecord {
				t.Fatalf("display_presented basis %q", ep.Basis)
			}
		}
	}
	if launchPublicBasis(string(launchTokSpawnClearEnv)) != "AppSpawnExecuteClearEnvHook" || launchPublicBasis("sched_wakeup_new") != "sched_wakeup_new" {
		t.Fatal("public basis mapping")
	}
}

// The vendor's own cold-app-start record bound to a launch is stated by its
// public completion: a record still open at the capture end reads open.
func TestLaunchInstancesVendorRecordUsesThePublicCompletion(t *testing.T) {
	f := newLaunchFx()
	sys := func(payload string) int { return f.mark(7001, launchFxSystem, payload) }
	f.wakeupNew(1, 1, 600)
	sys(fmt.Sprintf("S|%d|launching: com.g|2", launchFxSysPID))
	sys(fmt.Sprintf("S|%d|ColdAppStart:com.g|4", launchFxSysPID))
	f.containerProcess(600, 3131)
	f.activity(600, 3131, "com.g.Main")
	sys(fmt.Sprintf("F|%d|launching: com.g|2", launchFxSysPID))
	path := f.write(t)
	if l := f.ledger(t); !func() bool {
		for _, inst := range l.Instances {
			if inst.Package == "com.g" && inst.VendorColdAppStart == launchCompletionOpenAtCaptureEnd {
				return true
			}
		}
		return false
	}() {
		t.Fatal("fixture: the vendor record is not open at the capture end in the ledger")
	}
	p, _ := launchPublic(t, path, launchQ(0))
	for _, inst := range p.Instances {
		if inst.Package == "com.g" {
			if inst.VendorColdAppStart != "open" {
				t.Fatalf("vendor_cold_app_start=%q", inst.VendorColdAppStart)
			}
			return
		}
	}
	t.Fatalf("launch of com.g not listed: %v", launchPublicIDs(p))
}

// One rule maps every identity basis to the listed host: a host pid lists
// itself (also slice-only), a container pid of one host lists that host and
// an ambiguous container pid lists no process.
func TestLaunchInstancesScopeOfEveryIdentityBasis(t *testing.T) {
	for _, c := range []struct {
		name string
		id   processScopeIdentity
		host int
	}{
		{"host", processScopeIdentity{RequestedPID: 442, HostTGID: 442, Basis: processScopeBasisHostTGID}, 442},
		{"slice_only", processScopeIdentity{RequestedPID: 442, HostTGID: 442, Basis: processScopeBasisHostTGID, SliceOnly: true}, 442},
		{"namespace_unique", processScopeIdentity{RequestedPID: 442, HostTGID: 7478, Basis: processScopeBasisNamespacePID}, 7478},
		{"namespace_ambiguous", processScopeIdentity{RequestedPID: 442, Basis: processScopeBasisNamespaceAmbiguous, NamespaceHosts: []int{600, 601}}, 0},
	} {
		s := launchInstancesScopeOf(c.id, 442)
		if s.all || s.host != c.host || !reflect.DeepEqual(s.identity, c.id) {
			t.Fatalf("%s: scope %+v, want host %d", c.name, s, c.host)
		}
	}
	if s := launchInstancesScopeFor(nil, 0); !s.all {
		t.Fatalf("no pid: %+v", s)
	}
}

// A container pid written by two host processes lists no process; the
// published view says so by its typed basis.
func TestLaunchInstancesAmbiguousContainerPIDListsNoProcess(t *testing.T) {
	f := newLaunchFx()
	f.containerProcess(600, 77)
	f.activity(600, 77, "com.a.Main")
	f.containerProcess(601, 77)
	f.activity(601, 77, "com.b.Main")
	path := f.write(t)
	p, _ := launchPublic(t, path, launchQ(77))
	if p.MembershipAuthority != LaunchPIDBasisContainerPIDAmbiguous || p.TargetHostPID != 0 || len(p.Instances) != 0 || p.Counts.TargetInstances != 0 {
		t.Fatalf("ambiguous container pid listed %v (authority %s host %d)", launchPublicIDs(p), p.MembershipAuthority, p.TargetHostPID)
	}
	if q, _ := launchPublic(t, path, launchQ(600)); len(q.Instances) != 2 || q.MembershipAuthority != LaunchPIDBasisHostProcess {
		t.Fatalf("host 600: %v %s", launchPublicIDs(q), q.MembershipAuthority)
	}
}

func launchCommentWire(t *testing.T, rowID int64, owner *int64, startNS, endNS int64) []string {
	t.Helper()
	var out []string
	for _, endpoint := range []string{"begin", "end"} {
		wire, err := tracewire.FormatProcessInterval(tracewire.ProcessInterval{Endpoint: endpoint, Origin: tracewire.MarkerNameOrigin{SourceTable: "app_startup",
			Name: tracewire.HiSysEventName{Status: "null_reference"}, Record: &tracewire.MarkerSourceRecord{RowID: rowID, OwnerPID: owner, StartNS: startNS, EndNS: endNS}}})
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, wire)
	}
	return out
}

// A comment row names its owner by host process: a container pid of one host
// lists that host's rows, and a row without an owner is counted, never
// listed, under a pid.
func TestLaunchInstancesCommentRowsFollowTheResolvedHost(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(400, 400, 600)
	f.containerProcess(600, 77)
	f.activity(600, 77, "com.c.Main")
	owner := int64(600)
	f.lines = append(f.lines, launchCommentWire(t, 7, &owner, 10_002_000_000, 10_009_000_000)...)
	f.lines = append(f.lines, launchCommentWire(t, 8, nil, 10_002_000_000, 10_009_000_000)...)
	path := f.write(t)
	for _, pid := range []int{600, 77} {
		p, _ := launchPublic(t, path, launchQ(pid))
		if len(p.SourceComments) != 1 || p.SourceComments[0].RowID != 7 || p.Counts.OwnerUnknownComments != 1 || p.Counts.WindowSourceComments != 1 {
			t.Fatalf("pid %d: comments %+v counts %+v", pid, p.SourceComments, p.Counts)
		}
	}
	if all, _ := launchPublic(t, path, launchQ(0)); len(all.SourceComments) != 2 || all.Counts.OwnerUnknownComments != 0 {
		t.Fatalf("without pid: %+v %+v", all.SourceComments, all.Counts)
	}
}

// An unattributed row outside the window is neither listed nor counted.
func TestLaunchInstancesUnattributedRowsFollowTheWindow(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(1, 1, 600)
	f.containerProcess(600, 3131)
	f.activity(600, 3131, "com.c.Main")
	f.b(1800, 1425, 1425, fmt.Sprintf(launchFxRS, 600))
	f.e(1800, 1425, 1425)
	path := f.write(t)
	whole, _ := launchPublic(t, path, launchQ(600))
	if whole.Counts.WindowUnattributed != 1 || len(whole.Unattributed) != 1 {
		t.Fatalf("fixture: %+v", whole.Counts)
	}
	early, _ := launchPublic(t, path, launchQ(600, 10.0, 10.004))
	if early.Counts.WindowUnattributed != 0 || len(early.Unattributed) != 0 {
		t.Fatalf("an unattributed row after the window was listed or counted: %+v %+v", early.Counts, early.Unattributed)
	}
}

// A derived phase whose end row precedes its begin row has no length and is
// related to the window by its begin row only.
func TestLaunchInstancesDerivedPhaseOutOfOrderHasNoInterval(t *testing.T) {
	l := &launchLedger{CaptureFirst: launchPoint{Line: 1, Ts: 9}, CaptureLast: launchPoint{Line: 99, Ts: 12}}
	d := launchDerivedBetween("page_load", "a", "b", &launchPoint{Line: 12, Ts: 10.012}, &launchPoint{Line: 11, Ts: 10.011})
	if d.Status != "end_precedes_begin" || d.Duration.Known {
		t.Fatalf("fixture %+v", d)
	}
	v := launchDerivedView(d, launchWindow{Start: 10, End: 11}, l)
	if v.WindowRelation != launchWindowEndsAfter || v.InWindowMs != nil || v.DurationMs != nil {
		t.Fatalf("out-of-order derived phase projected as an interval: %+v (in-window %v)", v, v.InWindowMs)
	}
	ordered := launchDerivedView(launchDerivedBetween("page_load", "a", "b", &launchPoint{Line: 11, Ts: 10.011}, &launchPoint{Line: 12, Ts: 10.012}), launchWindow{Start: 10, End: 11}, l)
	if ordered.WindowRelation != launchWindowInside || ordered.InWindowMs == nil || math.Abs(*ordered.InWindowMs-1) > 1e-9 {
		t.Fatalf("ordered derived phase %+v", ordered)
	}
}

// A process's names are capped with the omitted count.
func TestLaunchInstancesProcessNamesStateTheirOmission(t *testing.T) {
	f := newLaunchFx()
	f.wakeupNew(400, 400, 600)
	f.containerProcess(600, 600)
	for i := 0; i < 7; i++ {
		f.commRow(fmt.Sprintf("name%d", i), 600, 600, "sched_switch: prev_comm=t prev_pid=600 prev_prio=120 prev_state=S ==> next_comm=swapper/0 next_pid=0 next_prio=120")
	}
	p, _ := launchPublic(t, f.write(t), launchQ(600))
	if len(p.Generations) != 1 {
		t.Fatalf("generations %+v", p.Generations)
	}
	g := p.Generations[0]
	if len(g.Names) != 4 || g.OmittedNames < 3 {
		t.Fatalf("names %v omitted %d", g.Names, g.OmittedNames)
	}
}

// A system launch self-reported by a generation that has no single process
// record (only activities) is related to the generation and listed for the
// generation's pid.
func TestLaunchInstancesClosureThroughAGenerationReference(t *testing.T) {
	f := newLaunchFx()
	sys := func(payload string) int { return f.mark(7001, launchFxSystem, payload) }
	sys(fmt.Sprintf("S|%d|launching: com.f|1", launchFxSysPID))
	f.wakeupNew(1, 1, 600)
	f.activity(600, 3131, "com.f.Main")
	f.span(600, 600, 3131, "DrawFrames setSurfaceName com.f/com.f.Main")
	sys(fmt.Sprintf("F|%d|launching: com.f|1", launchFxSysPID))
	path := f.write(t)
	l := f.ledger(t)
	launchID := fmt.Sprintf("container_system_launch:%d/g1:%d:%q:%q#1", launchFxSystem, launchFxSysPID, "launching: com.f", "1")
	if !launchFxRelation(l, launchRelationSelfReported, launchID, "generation:600/1") && !launchFxRelation(l, launchRelationSelfReported, launchID, "generation:600/g1") {
		t.Fatalf("fixture: no generation relation %+v", l.Relations)
	}
	p, _ := launchPublic(t, path, launchQ(600))
	if inst := launchPublicInstance(t, p, launchID); inst.ListedBy != "exact_relation" {
		t.Fatalf("system launch listed by %s", inst.ListedBy)
	}
}

// The structural check refuses a view over the instance cap.
func TestValidLaunchInstancesRefusesOverTheInstanceCap(t *testing.T) {
	p := LaunchInstancesResult{Status: "available", ProtocolVersion: launchTokenTableVersion, Instances: []LaunchInstanceView{}}
	if !ValidLaunchInstances(p) {
		t.Fatal("empty view refused")
	}
	for i := 0; i <= LaunchInstancesInstanceCap; i++ {
		p.Instances = append(p.Instances, LaunchInstanceView{ID: fmt.Sprint(i)})
	}
	p.Counts.ListedInstances, p.Counts.WindowInstances = len(p.Instances), len(p.Instances)
	if ValidLaunchInstances(p) {
		t.Fatalf("a view with %d instances passed", len(p.Instances))
	}
}

func launchFxIdentity(t *testing.T, path string) traceFileIdentity {
	t.Helper()
	fh, id, err := openTraceSourceRegularContext(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	fh.Close()
	return id
}

// The ledger memo keys the flavor hint: another flavor is another build.
func TestLaunchInstancesLedgerMemoKeysTheFlavor(t *testing.T) {
	f, _ := launchX1cFixture()
	path := f.write(t)
	id := launchFxIdentity(t, path)
	before, _ := launchLedgerMemo.counters()
	for _, flavor := range []TraceFlavor{TraceFlavorAuto, TraceFlavorGenericFtrace, TraceFlavorAuto} {
		if _, err := launchLedgerFor(context.Background(), path, id, flavor); err != nil {
			t.Fatal(err)
		}
	}
	if after, _ := launchLedgerMemo.counters(); after-before != 2 {
		t.Fatalf("builds for two flavors = %d", after-before)
	}
}

// A build whose source is no longer the queried generation is refused.
func TestLaunchInstancesLedgerRefusesAnotherSourceGeneration(t *testing.T) {
	f, _ := launchX1cFixture()
	path := f.write(t)
	stale := launchFxIdentity(t, path)
	f.span(500, 500, 500, launchFxHAT)
	if err := os.WriteFile(path, []byte(strings.Join(append(f.lines, ""), "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if l, err := launchLedgerFor(context.Background(), path, stale, TraceFlavorAuto); err == nil || l != nil || !strings.Contains(err.Error(), "source generation differs") {
		t.Fatalf("stale identity built: ledger=%v err=%v", l != nil, err)
	}
}

// The streamed entry validates its source universe after the projection: a
// source replaced during the query publishes nothing.
func TestStreamLaunchInstancesValidatesTheSourceAfterProjecting(t *testing.T) {
	f, _ := launchX1cFixture()
	path := f.write(t)
	old := launchStreamBeforeValidateHook
	defer func() { launchStreamBeforeValidateHook = old }()
	launchStreamBeforeValidateHook = func() {
		if err := os.WriteFile(path, []byte("replacement generation\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	res, err := StreamLaunchInstances(context.Background(), path, launchQ(0))
	if err == nil || res.LaunchInstances != nil {
		t.Fatalf("a source replaced during the query was published: err=%v view=%v", err, res.LaunchInstances != nil)
	}
}

// Without a time bound the window is the whole capture also over a
// windowed index whose loaded slice starts later.
func TestLaunchInstancesDefaultWindowOverAWindowedIndexIsTheWholeCapture(t *testing.T) {
	f, _ := launchX1cFixture()
	path := f.write(t)
	whole, _ := launchPublic(t, path, launchQ(0))
	idx, err := BuildIndexWithOptions(context.Background(), path, BuildOptions{TimeStart: whole.Window.StartTs + 0.01, TimeStartSet: true, AllowWindowedParse: true})
	if err != nil {
		t.Fatal(err)
	}
	if idx.FirstTs <= whole.Window.StartTs {
		t.Fatalf("fixture: the windowed index starts at %.6f, not after the capture start %.6f", idx.FirstTs, whole.Window.StartTs)
	}
	res := Run(idx, launchQ(0))
	if res.LaunchInstances == nil || res.LaunchInstances.Window != whole.Window {
		t.Fatalf("default window over a windowed index %+v, want %+v (caveats %v)", res.LaunchInstances, whole.Window, res.Caveats)
	}
}

// launchFlightWaiter registers a flight for key, starts one waiter and
// returns once the waiter waits on it.
func launchFlightWaiter(t *testing.T, key launchLedgerKey, wait func() (*launchLedger, error)) (*launchLedgerFlight, chan error) {
	t.Helper()
	c := launchLedgerMemo
	fl := &launchLedgerFlight{done: make(chan struct{})}
	c.mu.Lock()
	c.inflight[key] = fl
	hits := c.hits
	c.mu.Unlock()
	got := make(chan error, 1)
	go func() {
		l, err := wait()
		if err == nil && l == nil {
			err = errors.New("no ledger")
		}
		got <- err
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, h := c.counters(); h > hits {
			return fl, got
		}
		if time.Now().After(deadline) {
			t.Fatal("waiter never waited on the flight")
		}
		time.Sleep(time.Millisecond)
	}
}

// launchFlightEnd ends a flight the way a building call does: through
// finish, with that call's context.
func launchFlightEnd(fl *launchLedgerFlight, key launchLedgerKey, err error, leaderEnded bool) {
	c := launchLedgerMemo
	ctx, cancel := context.WithCancel(context.Background())
	if leaderEnded {
		cancel()
	}
	defer cancel()
	c.mu.Lock()
	fl.finish(ctx, nil, err)
	delete(c.inflight, key)
	c.mu.Unlock()
	close(fl.done)
}

// The building call's own cancellation, through the real leader step: a
// waiter on its flight whose context is live builds the ledger itself and
// answers with it; the leader answers with its cancellation.
func TestLaunchInstancesLedgerLeaderCancellationIsItsOwn(t *testing.T) {
	f, _ := launchX1cFixture()
	path := f.write(t)
	id := launchFxIdentity(t, path)
	key := launchLedgerKey{anchor: traceAnchorKeyForIdentity(path, id), version: launchTokenTableVersion, flavor: TraceFlavorAuto}
	before, _ := launchLedgerMemo.counters()
	fl, got := launchFlightWaiter(t, key, func() (*launchLedger, error) {
		return launchLedgerFor(context.Background(), path, id, TraceFlavorAuto)
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if l, err := launchLedgerMemo.lead(ctx, key, fl, path, id, TraceFlavorAuto); err == nil || l != nil {
		t.Fatalf("cancelled leader built a ledger: %v %v", l, err)
	}
	select {
	case err := <-got:
		if err != nil {
			t.Fatalf("waiter answered the leader's cancellation: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("waiter did not return")
	}
	if after, _ := launchLedgerMemo.counters(); after-before != 1 {
		t.Fatalf("waiter builds = %d, want 1 (its own)", after-before)
	}
}

// A waiter whose own context is live does not take the leader's
// cancellation as its answer: it builds the ledger itself. A leader's
// failure that is not its own cancellation is every waiter's answer.
func TestLaunchInstancesLedgerWaiterOutlivesTheLeadersCancellation(t *testing.T) {
	f, _ := launchX1cFixture()
	path := f.write(t)
	id := launchFxIdentity(t, path)
	for _, c := range []struct {
		flavor      TraceFlavor
		err         error
		leaderEnded bool
		builds      int
		wantErr     bool
	}{
		{TraceFlavorAuto, context.Canceled, true, 1, false},
		{TraceFlavorGenericFtrace, errors.New("launch_instances: source generation differs from the queried source"), false, 0, true},
	} {
		key := launchLedgerKey{anchor: traceAnchorKeyForIdentity(path, id), version: launchTokenTableVersion, flavor: c.flavor}
		before, _ := launchLedgerMemo.counters()
		fl, got := launchFlightWaiter(t, key, func() (*launchLedger, error) {
			return launchLedgerFor(context.Background(), path, id, c.flavor)
		})
		launchFlightEnd(fl, key, c.err, c.leaderEnded)
		select {
		case err := <-got:
			if (err != nil) != c.wantErr || c.wantErr && err != c.err {
				t.Fatalf("%s: waiter answered %v (leader %v, ended=%v)", c.flavor, err, c.err, c.leaderEnded)
			}
		case <-time.After(30 * time.Second):
			t.Fatalf("%s: waiter did not return", c.flavor)
		}
		if after, _ := launchLedgerMemo.counters(); after-before != c.builds {
			t.Fatalf("%s: waiter builds = %d, want %d", c.flavor, after-before, c.builds)
		}
	}
}
