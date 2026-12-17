package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/tracewire"
	"github.com/hanchaoqun/codrax/internal/types"
)

// HMC-04.3 slices 5–7 through the tool JSON: the trace_query tool publishes
// the same launch view the engine's Run publishes, on one fixture that holds
// a main case of every dimension (a)–(j).

type launchToolFx struct {
	lines []string
	ts    float64
}

func (f *launchToolFx) row(tid, tgid int, event string) int {
	f.ts += 0.001
	f.lines = append(f.lines, fmt.Sprintf(" t-%d (%5d) [000] .... %.6f: %s", tid, tgid, f.ts, event))
	return len(f.lines)
}

func (f *launchToolFx) mark(tid, tgid int, payload string) int {
	return f.row(tid, tgid, "tracing_mark_write: "+payload)
}

func (f *launchToolFx) span(tid, tgid, payload int, name string) int {
	suffix := ""
	if strings.HasPrefix(name, "H:") {
		suffix = "|I62"
	}
	at := f.mark(tid, tgid, fmt.Sprintf("B|%d|%s%s", payload, name, suffix))
	f.mark(tid, tgid, fmt.Sprintf("E|%d", payload))
	return at
}

const (
	launchToolHLA   = "H:void OHOS::AppExecFwk::MainThread::HandleLaunchAbility(const std::shared_ptr<AbilityLocalRecord> &, std::shared_ptr<AppUpdateInfo>)##%s"
	launchToolVsync = "H:ReceiveVsync name:WM_%d dataCount: 24bytes now:1 expectedEnd: 2 vsyncId:1, fd:129"
	launchToolRS    = "H:RSJankStats::ReportEventFirstFrame app pid %d"
)

// launchToolFixture: (a) container 600 with namespace pid 2121 equal to a
// native host 2121; (b) container 800 dies and its id is reused; (c) two
// activities in 600; (d) an end-only and an open system launch; (f) a
// relayed completion type; (g) one native launch with an early, a first and
// a later report, and a stray report; (h) line order; (i) one app_startup
// source row owned by 600; (j) an async end written by another host.
func launchToolFixture(t *testing.T) (string, map[string]int) {
	t.Helper()
	f := &launchToolFx{ts: 10}
	at := map[string]int{}
	f.row(300, 300, "sched_wakeup_new: comm=new pid=2121 prio=120 target_cpu=001")
	f.row(400, 400, "sched_wakeup_new: comm=new pid=600 prio=120 target_cpu=001")
	at["endOnly"] = f.mark(7001, 7000, "F|421|launching: com.e|9")
	f.mark(7001, 7000, "S|421|launching: com.c|1")
	at["early"] = f.span(1800, 1425, 1425, fmt.Sprintf(launchToolRS, 2121))
	f.span(2121, 2121, 2121, fmt.Sprintf(launchToolHLA, "com.n.app"))
	at["vsync"] = f.span(2121, 2121, 2121, fmt.Sprintf(launchToolVsync, 2121))
	at["first"] = f.span(1800, 1425, 1425, fmt.Sprintf(launchToolRS, 2121))
	at["later"] = f.span(1800, 1425, 1425, fmt.Sprintf(launchToolRS, 2121))
	f.span(1800, 1425, 1425, fmt.Sprintf(launchToolRS, 4242))
	f.span(600, 600, 2121, "ActivityThreadMain")
	f.span(600, 600, 2121, "bindApplication")
	for _, class := range []string{"com.c.Trampoline", "com.c.Main"} {
		f.mark(600, 600, "B|2121|activityStart")
		f.span(600, 600, 2121, "performCreate:"+class)
		f.span(600, 600, 2121, "activityResume")
		f.mark(600, 600, "E|2121")
	}
	at["frame"] = f.span(600, 600, 2121, "Choreographer#doFrame 2")
	f.mark(7001, 7000, "I|421|launchingActivity#3:completed-cold:com.c")
	f.mark(7002, 7000, "F|421|launching: com.c|1")
	f.row(300, 300, "sched_wakeup_new: comm=new pid=800 prio=120 target_cpu=001")
	f.span(800, 800, 800, "ActivityThreadMain")
	f.row(800, 800, "sched_switch: prev_comm=t prev_pid=800 prev_prio=120 prev_state=X ==> next_comm=swapper/0 next_pid=0 next_prio=120")
	f.row(301, 300, "sched_wakeup_new: comm=new pid=800 prio=120 target_cpu=001")
	f.span(800, 800, 800, "ActivityThreadMain")
	f.mark(7001, 7000, "S|421|launching: com.j|5")
	f.mark(7102, 7100, "F|421|launching: com.j|5")
	at["open"] = f.mark(7001, 7000, "S|421|launching: com.d|8")
	owner := int64(600)
	for _, endpoint := range []string{"begin", "end"} {
		wire, err := tracewire.FormatProcessInterval(tracewire.ProcessInterval{Endpoint: endpoint, Origin: tracewire.MarkerNameOrigin{SourceTable: "app_startup",
			Name: tracewire.HiSysEventName{Status: "null_reference"}, Record: &tracewire.MarkerSourceRecord{RowID: 3, OwnerPID: &owner, StartNS: 10_010_000_000, EndNS: 10_020_000_000}}})
		if err != nil {
			t.Fatal(err)
		}
		f.lines = append(f.lines, wire)
	}
	path := filepath.Join(t.TempDir(), "launch.ftrace")
	if err := os.WriteFile(path, []byte(strings.Join(append(f.lines, ""), "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, at
}

func launchToolCall(t *testing.T, bus *types.BusContext, params map[string]any) (types.ToolResult, tracequery.LaunchInstancesResult) {
	t.Helper()
	r := hmc17NamedQuery(t, bus, params)
	if !r.Success {
		t.Fatalf("launch query failed: %s", r.Summary)
	}
	var window types.ObservationRecord
	windows := 0
	for _, o := range r.Observations {
		if IsTraceLaunchWindowRecord(o) {
			window = o
			windows++
		}
	}
	if windows != 1 {
		t.Fatalf("window records=%d", windows)
	}
	p, ok := DecodeTraceLaunchInstances(window, r.Observations)
	if !ok {
		t.Fatalf("published launch records do not decode: %+v", r.Observations)
	}
	return r, p
}

func launchEngineView(t *testing.T, path string, q tracequery.Query) tracequery.LaunchInstancesResult {
	t.Helper()
	idx, err := tracequery.BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	res := tracequery.Run(idx, q)
	if res.LaunchInstances == nil {
		t.Fatalf("engine did not publish: %v", res.Caveats)
	}
	return *res.LaunchInstances
}

func TestTraceQueryLaunchInstancesToolMatchesEngine(t *testing.T) {
	path, at := launchToolFixture(t)
	bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	for _, pid := range []int{0, 600, 2121, 800, 7000} {
		t.Run(fmt.Sprintf("pid=%d", pid), func(t *testing.T) {
			params := map[string]any{"source": "path", "path": path, "view": "launch_instances"}
			q := tracequery.Query{View: tracequery.ViewLaunchInstances, PID: pid}
			if pid > 0 {
				params["pid"] = pid
			}
			_, got := launchToolCall(t, bus, params)
			want := launchEngineView(t, path, q)
			a, _ := json.Marshal(got)
			b, _ := json.Marshal(want)
			if string(a) != string(b) {
				t.Fatalf("tool view differs from Run:\ntool %s\nrun  %s", a, b)
			}
			switch pid {
			case 0: // the default window spans every row's timestamp (the source rows close the file out of time order)
				if got.Counts.WindowInstances != got.Counts.CaptureInstances || got.Counts.ListedInstances != 11 {
					t.Fatalf("default window counts %+v", got.Counts)
				}
			case 2121: // (a) the native host never lists the container instances; (g) N5 order
				if len(got.Instances) != 1 || got.Instances[0].Kind != "native_ability" {
					t.Fatalf("pid 2121 %+v", got.Instances)
				}
				var reports []string
				for _, ep := range got.Instances[0].Endpoints {
					if ep.Kind == "system_first_frame_report" {
						reports = append(reports, fmt.Sprintf("%s/%s/%d", ep.Status, ep.Order, ep.At.Line))
					}
				}
				want := []string{fmt.Sprintf("candidate/before_launch_anchor/%d", at["early"]), fmt.Sprintf("witnessed/first_after_launch_anchor/%d", at["first"]), fmt.Sprintf("candidate/after_first_report/%d", at["later"])}
				if strings.Join(reports, " ") != strings.Join(want, " ") {
					t.Fatalf("reports %v want %v", reports, want)
				}
			case 600: // (c) two activities; (i) one comment row
				acts := 0
				for _, inst := range got.Instances {
					if inst.Kind == "container_activity" {
						acts++
					}
					if inst.HostPID == 2121 && inst.ListedBy == "target_process" {
						t.Fatalf("native instance under the container: %s", inst.ID)
					}
				}
				if acts != 2 || len(got.SourceComments) != 1 || got.SourceComments[0].Visibility != "typed_comment_only" {
					t.Fatalf("pid 600 activities=%d comments=%+v", acts, got.SourceComments)
				}
			case 800: // (b) one instance per generation
				if len(got.Generations) != 2 || len(got.Instances) != 2 {
					t.Fatalf("pid 800 generations=%+v", got.Generations)
				}
			case 7000: // (d) end-only listed, open published as "open"; (f) relayed type; (j) no cross-host pair
				completions := map[string]bool{}
				for _, inst := range got.Instances {
					completions[inst.Anchor.Completion] = true
					if inst.Package == "com.c" && (inst.ReportedType != "cold" || inst.ReportedTypeBasis != "relayed_from_completion_record") {
						t.Fatalf("com.c type %+v", inst)
					}
					if inst.Package == "com.j" && inst.Anchor.Completion == "closed" {
						t.Fatalf("cross-host async paired %+v", inst.Anchor)
					}
				}
				if !completions["begin_before_capture"] || !completions["open"] || completions["open_at_capture_end"] {
					t.Fatalf("completions %v", completions)
				}
			}
		})
	}
}

func TestTraceQueryLaunchInstancesRecordsShareOneFacePerWindow(t *testing.T) {
	path, _ := launchToolFixture(t)
	bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	params := map[string]any{"source": "path", "path": path, "view": "launch_instances", "pid": 600, "time_start": 10.0, "time_end": 10.05}
	first, _ := launchToolCall(t, bus, params)
	second, _ := launchToolCall(t, bus, params)
	if len(first.Observations) != len(second.Observations) || len(first.Observations) < 2 {
		t.Fatalf("records %d / %d", len(first.Observations), len(second.Observations))
	}
	identities := map[string]bool{}
	for i := range first.Observations {
		a, b := first.Observations[i].TraceWindowTableIdentity(), second.Observations[i].TraceWindowTableIdentity()
		if a == "" || a != b || identities[a] {
			t.Fatalf("record %d identity %q / %q (repeated within one call: %v)", i, a, b, identities[a])
		}
		identities[a] = true
	}
	params["time_end"] = 10.06
	other, _ := launchToolCall(t, bus, params)
	for _, o := range other.Observations {
		if identities[o.TraceWindowTableIdentity()] {
			t.Fatalf("another window shares an identity: %s", o.ID)
		}
	}
	// A call missing one instance record, or carrying an altered one, is
	// refused whole.
	var window types.ObservationRecord
	var members []types.ObservationRecord
	for _, o := range first.Observations {
		if IsTraceLaunchWindowRecord(o) {
			window = o
		} else {
			members = append(members, o)
		}
	}
	if _, ok := DecodeTraceLaunchInstances(window, members[1:]); ok {
		t.Fatal("a call missing an instance record decoded")
	}
	altered := append([]types.ObservationRecord(nil), members...)
	altered[0].Object = "container_process:1/g1#1"
	if _, ok := DecodeTraceLaunchInstances(window, altered); ok {
		t.Fatal("a call with an altered instance record decoded")
	}
	if !strings.Contains(first.Summary, "## 启动实例（launch_instances）") || !strings.Contains(first.Summary, "按上限省略=0") {
		t.Fatalf("summary text %s", first.Summary)
	}
}

func TestTraceQueryLaunchInstancesRefusesUnreadSelectors(t *testing.T) {
	path, _ := launchToolFixture(t)
	bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	for name, extra := range map[string]map[string]any{
		"thread":       {"thread": "t-600"},
		"lines":        {"line_start": 1, "line_end": 9},
		"pattern":      {"pattern": "launching"},
		"span_name":    {"span_name": "activityStart"},
		"thread_scope": {"pid": 600, "target_scope": "thread"},
	} {
		params := map[string]any{"source": "path", "path": path, "view": "launch_instances"}
		for k, v := range extra {
			params[k] = v
		}
		r := hmc17NamedQuery(t, bus, params)
		if r.Success || r.Repair == nil || r.Repair.Code != "trace_query_launch_instances_input" || len(r.Observations) != 0 {
			t.Fatalf("%s: unread selector accepted: success=%v repair=%+v", name, r.Success, r.Repair)
		}
	}
}

// The explorer's schema carries the view's selection row only (U-391-2 ④):
// the view description carries it once, no part of the field legend or the
// async pairing rule is in the schema, and the view's pid is stated once in
// the whole trace_query schema, in that row — the shared pid field carries
// no second copy (verifier m21: the duplicate is removed, and this pin is red
// if it comes back or if the row loses it).
func TestTraceQueryLaunchInstancesSchemaCarriesTheTeachingSource(t *testing.T) {
	raw := (&TraceQuery{}).Parameters()
	var schema map[string]any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	properties := schema["properties"].(map[string]any)
	view := properties["view"].(map[string]any)
	description := view["description"].(string)
	if !strings.Contains(description, " "+tracequery.LaunchInstancesTeaching) || strings.Count(string(raw), tracequery.LaunchInstancesTeaching) != 1 {
		t.Fatal("the view description does not carry the launch selection row once")
	}
	found := false
	for _, v := range view["enum"].([]any) {
		found = found || v == tracequery.ViewLaunchInstances
	}
	if !found {
		t.Fatal("view enum lacks launch_instances")
	}
	if strings.Contains((&TraceQuery{}).Description(), tracequery.ViewLaunchInstances) {
		t.Fatal("the launch teaching must stay inside the schema; the dispatch description is unchanged")
	}
	text := string(raw)
	for _, f := range tracequery.LaunchPublicWordFields() {
		if strings.Contains(text, f.Part) {
			t.Fatalf("the schema carries the legend part of field %s", f.Field)
		}
	}
	if strings.Contains(text, tracequery.AsyncSpanPairingRule) || strings.Contains(text, "Record completion:") {
		t.Fatal("the schema carries the async pairing rule or the field legend")
	}
	if n := strings.Count(text, "the launched app's process id"); n != 1 {
		t.Fatalf("the launch pid is stated %d times in the trace_query schema; want once, in the selection row", n)
	}
	if pid := properties["pid"].(map[string]any)["description"].(string); strings.Contains(pid, tracequery.ViewLaunchInstances) {
		t.Fatalf("the shared pid field carries a launch_instances sentence: %q", pid)
	}
	if problems := TraceLaunchInstancesTextProblems(description); len(problems) > 0 {
		t.Fatalf("the view description carries internal names: %v", problems)
	}
}

// Decoding refuses every inconsistent call whole and keeps the records of
// other calls out of a call: an extra instance record, a window whose
// published source differs from its record's, a repeated instance record
// with another body; records of a second call on the same capture are not
// part of the first.
func TestDecodeTraceLaunchInstancesRefusesInconsistentCallsWhole(t *testing.T) {
	path, _ := launchToolFixture(t)
	bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	first, _ := launchToolCall(t, bus, map[string]any{"source": "path", "path": path, "view": "launch_instances", "pid": 600, "time_start": 10.0, "time_end": 10.05})
	second, _ := launchToolCall(t, bus, map[string]any{"source": "path", "path": path, "view": "launch_instances", "time_start": 10.0, "time_end": 10.06})
	split := func(r types.ToolResult) (types.ObservationRecord, []types.ObservationRecord) {
		var window types.ObservationRecord
		var members []types.ObservationRecord
		for _, o := range r.Observations {
			if IsTraceLaunchWindowRecord(o) {
				window = o
			} else {
				members = append(members, o)
			}
		}
		return window, members
	}
	window, members := split(first)
	if len(members) == 0 {
		t.Fatal("fixture call lists no instance")
	}
	withNote := func(r types.ObservationRecord, edit func(*tracequery.LaunchInstanceView)) types.ObservationRecord {
		raw, ok := traceLaunchUniqueNote(r, types.TraceNoteKeyLaunchInstance)
		var inst tracequery.LaunchInstanceView
		if !ok || json.Unmarshal(raw, &inst) != nil {
			t.Fatalf("instance note: %v", r.RichNotes)
		}
		edit(&inst)
		body, _ := json.Marshal(inst)
		out := r
		out.RichNotes = nil
		for _, n := range r.RichNotes {
			if strings.HasPrefix(n, types.TraceNoteKeyLaunchInstance+"=") {
				n = types.TraceNoteKeyLaunchInstance + "=" + string(body)
			}
			out.RichNotes = append(out.RichNotes, n)
		}
		out.Object = inst.ID
		return out
	}
	extra := withNote(members[0], func(v *tracequery.LaunchInstanceView) { v.ID = "container_process:1/g1#1" })
	extra.ID += "-extra"
	if _, ok := DecodeTraceLaunchInstances(window, append(append([]types.ObservationRecord(nil), members...), extra)); ok {
		t.Fatal("a call with an extra instance record decoded")
	}
	differing := withNote(members[0], func(v *tracequery.LaunchInstanceView) { v.Name += "x" })
	if _, ok := DecodeTraceLaunchInstances(window, append(append([]types.ObservationRecord(nil), members...), differing)); ok {
		t.Fatal("a repeated instance record with another body decoded")
	}
	moved := func(r types.ObservationRecord) types.ObservationRecord { r.SourceRef.Path += ".other"; return r }
	var movedMembers []types.ObservationRecord
	for _, m := range members {
		movedMembers = append(movedMembers, moved(m))
	}
	if _, ok := DecodeTraceLaunchInstances(moved(window), movedMembers); ok {
		t.Fatal("a window whose published source differs from its record's decoded")
	}
	window2, members2 := split(second)
	all := append(append([]types.ObservationRecord(nil), first.Observations...), second.Observations...)
	p1, ok1 := DecodeTraceLaunchInstances(window, all)
	p2, ok2 := DecodeTraceLaunchInstances(window2, all)
	if !ok1 || !ok2 || len(p1.Instances) != len(members) || len(p2.Instances) != len(members2) || len(members2) == len(members) {
		t.Fatalf("two calls on one capture: %v %v (%d/%d, %d/%d)", ok1, ok2, len(p1.Instances), len(members), len(p2.Instances), len(members2))
	}
}

// A pid makes the published query process-scoped on its records; without a
// pid the records carry no target pid and the untargeted default scope every
// trace_query record carries.
func TestTraceQueryLaunchInstancesRecordsCarryTheProcessScope(t *testing.T) {
	path, _ := launchToolFixture(t)
	bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	for pid, want := range map[int]string{600: tracequery.TargetScopeProcess, 0: tracequery.TargetScopeThread} {
		params := map[string]any{"source": "path", "path": path, "view": "launch_instances", "time_start": 10.0, "time_end": 10.05}
		if pid > 0 {
			params["pid"] = pid
		}
		r, _ := launchToolCall(t, bus, params)
		for _, o := range r.Observations {
			if o.SourceRef.QueryTargetScope != want || o.SourceRef.QueryTargetPID != pid {
				t.Fatalf("pid %d: record %s scope %q pid %d", pid, o.ID, o.SourceRef.QueryTargetScope, o.SourceRef.QueryTargetPID)
			}
		}
	}
}

// A single typed process focus of the request supplies the pid the model
// omitted; the inherited pid is process-scoped like an explicit one and
// lists what the explicit pid lists.
func TestTraceQueryLaunchInstancesInheritedPIDIsProcessScoped(t *testing.T) {
	path, _ := launchToolFixture(t)
	bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	window := map[string]any{"source": "path", "path": path, "view": "launch_instances", "time_start": 10.0, "time_end": 10.05}
	explicit := map[string]any{"pid": 600}
	for k, v := range window {
		explicit[k] = v
	}
	_, want := launchToolCall(t, bus, explicit)
	bus.AnalysisIR = &types.AnalysisIR{RequestModel: types.RequestModel{RuntimeTargets: []types.RuntimeTarget{{Kind: types.RuntimeTargetKindProcess, PID: 600, Source: "user_explicit"}}}}
	r, got := launchToolCall(t, bus, window)
	if got.TargetPID != 600 || len(got.Instances) != len(want.Instances) || len(got.Instances) == 0 {
		t.Fatalf("inherited pid %d lists %d instances; explicit lists %d", got.TargetPID, len(got.Instances), len(want.Instances))
	}
	for _, o := range r.Observations {
		if o.SourceRef.QueryTargetScope != tracequery.TargetScopeProcess || o.SourceRef.QueryTargetPID != 600 {
			t.Fatalf("record %s scope %q pid %d", o.ID, o.SourceRef.QueryTargetScope, o.SourceRef.QueryTargetPID)
		}
	}
}
