package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The model-facing launch text (the explorer's tool summary and the
// finalizer's handoff section read only this text): per-fixture goldens, a
// full synthetic view that states every dimension and every omission count
// (R-391-5 ② Q9; R-391-1 Q4/Q5/Q8), and negative checks for empty typed
// fields and internal names (p1e §11 slice 6).
//
// Regenerate the goldens only for a deliberate text change:
//   CODRAX_UPDATE_LAUNCH_TEXT_GOLDEN=1 go test ./internal/tool/ -run TestTraceLaunchInstancesText

func launchTextGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "launch_instances_text", name+".golden")
	if os.Getenv("CODRAX_UPDATE_LAUNCH_TEXT_GOLDEN") == "1" {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := string(raw)
	if got == want {
		return
	}
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var gl, wl string
		if i < len(g) {
			gl = g[i]
		}
		if i < len(w) {
			wl = w[i]
		}
		if gl != wl {
			t.Fatalf("%s: launch text drifted at line %d\ngot  %q\nwant %q", name, i+1, gl, wl)
		}
	}
}

// launchTextNegatives: no empty typed field, no doubled separator, no
// process-scope basis label, no typed word outside its vocabulary field and
// no internal identifier (TraceLaunchInstancesTextProblems).
func launchTextNegatives(t *testing.T, name, text string) {
	t.Helper()
	for _, bad := range []string{`=""`, "窗口关系= ", "窗口关系=。", "窗口关系=；", "（）", "；；", "=；", "=。", "归属=", "归属依据"} {
		if strings.Contains(text, bad) {
			t.Fatalf("%s: launch text carries %q:\n%s", name, bad, text)
		}
	}
	if problems := TraceLaunchInstancesTextProblems(text); len(problems) > 0 {
		t.Fatalf("%s: launch text carries words outside the vocabulary or internal names %v:\n%s", name, problems, text)
	}
}

func TestTraceLaunchInstancesTextGoldenPerFixtureQuery(t *testing.T) {
	path, _ := launchToolFixture(t)
	bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	for _, c := range []struct {
		name   string
		params map[string]any
	}{
		{"all", map[string]any{}},
		{"pid600", map[string]any{"pid": 600}},
		{"pid2121", map[string]any{"pid": 2121}},
		{"pid800", map[string]any{"pid": 800}},
		{"pid7000", map[string]any{"pid": 7000}},
		{"pid600_window", map[string]any{"pid": 600, "time_start": 10.017, "time_end": 10.026}},
	} {
		params := map[string]any{"source": "path", "path": path, "view": "launch_instances"}
		for k, v := range c.params {
			params[k] = v
		}
		_, p := launchToolCall(t, bus, params)
		text := strings.ReplaceAll(TraceLaunchInstancesText(p), p.SourcePath, "<capture>")
		launchTextNegatives(t, c.name, text)
		launchTextGolden(t, c.name, text)
	}
}

func launchTextMs(v float64) *float64 { return &v }

func launchTextPt(line int, ts float64) *tracequery.LaunchPointView {
	return &tracequery.LaunchPointView{Line: line, Ts: ts}
}

func launchTextRecord(name string, line int, completion, relation string) tracequery.LaunchRecordView {
	return tracequery.LaunchRecordView{Record: name, TID: 600, HostPID: 600, Begin: launchTextPt(line, 10+float64(line)/1000), End: launchTextPt(line+1, 10+float64(line+1)/1000),
		Completion: completion, DurationMs: launchTextMs(1), WindowRelation: relation, InWindowMs: launchTextMs(1), Visibility: "standard_row"}
}

// launchTextFullView is one published view with every dimension present and
// every omission count non-zero.
func launchTextFullView() tracequery.LaunchInstancesResult {
	anchor := launchTextRecord("launching: ", 3, "closed", "inside")
	anchor.Package = "com.a"
	report := launchTextRecord("RSJankStats::ReportEventFirstFrame app pid ", 9, "closed", "inside")
	report.TID, report.HostPID = 1800, 1425
	unattributed := launchTextRecord("RSJankStats::ReportEventFirstFrame app pid ", 30, "closed", "inside")
	unattributed.TID, unattributed.HostPID, unattributed.ReportedPID = 1800, 1425, 4242
	coldRecord := launchTextRecord("ColdAppStart:", 5, "closed", "inside")
	coldRecord.Package = "com.a"
	return tracequery.LaunchInstancesResult{
		Status: "available", SourcePath: "<capture>", Window: tracequery.LaunchInstancesWindow{StartTs: 10, EndTs: 11}, TargetScope: "process", TargetPID: 600,
		TargetHostPID: 600, MembershipAuthority: tracequery.LaunchPIDBasisHostProcess, ProtocolVersion: "v", Complete: false,
		Capture: tracequery.LaunchInstancesWindow{StartTs: 9, EndTs: 12}, Hosts: []tracequery.LaunchHostCount{{HostPID: 600, Instances: 17}},
		Instances: []tracequery.LaunchInstanceView{{
			ID: "container_system_launch:600/g1#1", Kind: "container_system_launch", HostPID: 600, ProcessGeneration: 1, Ordinal: 1, ListedBy: "target_process",
			WindowRelation: "inside", Package: "com.a", Anchor: anchor, ReportedType: "warm", ReportedTypeBasis: "relayed_from_completion_record",
			VendorColdAppStart: "closed", ProcessCreationOffsetMs: launchTextMs(-51.312), PreActivityFrameCallbacks: 2, ParentID: "container_process:600/g1#1",
			GenerationPhases: "first_launch_of_generation",
			Phases:           []tracequery.LaunchRecordView{launchTextRecord("bindApplication", 4, "open", "ends_after")}, OmittedPhases: 4,
			Gaps: []tracequery.LaunchGapView{{Begin: *launchTextPt(5, 10.005), End: *launchTextPt(6, 10.006), DurationMs: launchTextMs(1), Attribution: "unattributed",
				WindowRelation: "inside", InWindowMs: launchTextMs(1)}}, OmittedGaps: 2,
			DerivedPhases: []tracequery.LaunchDerivedPhaseView{
				{Phase: "process_create", Status: "witnessed", BeginRecord: "process start (sched_wakeup_new)", EndRecord: "AppSpawnExecuteClearEnvHook begin",
					Begin: launchTextPt(1, 10.001), End: launchTextPt(2, 10.002), DurationMs: launchTextMs(1), WindowRelation: "inside", InWindowMs: launchTextMs(1)},
				{Phase: "page_refresh", Status: "end_not_witnessed", BeginRecord: "ReceiveVsync name: end", Begin: launchTextPt(8, 10.008), WindowRelation: "ends_after_begin_unknown"},
				{Phase: "business_init", Status: "belongs_to_first_launch_of_generation", BelongsTo: "first_launch_of_generation"},
				{Phase: "page_load", Status: "end_precedes_begin", BeginRecord: "a end", EndRecord: "b end", Begin: launchTextPt(12, 10.012), End: launchTextPt(11, 10.011),
					WindowRelation: "ends_after_begin_unknown"},
			},
			Endpoints: []tracequery.LaunchEndpointView{
				{Kind: "system_first_frame_report", Status: "candidate", Basis: "exact_reported_pid_live_generation_report_precedes_launch_anchor", Order: "before_launch_anchor",
					At: launchTextPt(9, 10.009), WindowRelation: "inside", Witness: &report},
				{Kind: "app_first_content_draw", Status: "ambiguous", Basis: "self_reported_surface_not_structurally_unique_in_generation"},
				{Kind: "interactive", Status: "not_witnessed", Basis: "no_interactive_token"},
			}, OmittedEndpoints: 1,
			Observations: []tracequery.LaunchRecordView{coldRecord}, OmittedObservations: 6, Visibility: "standard_row",
		}},
		Generations: []tracequery.LaunchGenerationView{{
			HostPID: 600, ProcessGeneration: 1, StartKind: "pool_specialized", StartBasis: "AppSpawnExecuteClearEnvHook", Start: launchTextPt(2, 10.002),
			Specialization: launchTextPt(2, 10.002), EndKind: "alive_at_capture_end", NamespaceBasis: "ambiguous_not_published",
			Names: []string{"a", "b", "c", "d"}, OmittedNames: 2,
			Intervals: []tracequery.LaunchDerivedPhaseView{{Phase: "fork_to_specialization", Status: "begin_not_witnessed", EndRecord: "AppSpawnExecuteClearEnvHook begin",
				End: launchTextPt(2, 10.002), WindowRelation: "end_only"}},
			Phases: []tracequery.LaunchRecordView{launchTextRecord("AppSpawnExecutePreReplyHook", 2, "closed", "inside")}, OmittedPhases: 1,
			Events: []tracequery.LaunchRecordView{launchTextRecord("event", 7, "instant", "inside")}, OmittedEvents: 2, EventsBeyondKept: 3,
		}},
		Relations: []tracequery.LaunchRelationView{{Relation: "self_reported_package", From: "container_system_launch:600/g1#1", To: "container_process:600/g1#1", Exact: true},
			{Relation: "time_overlap_only", From: "native_ability:2121/g1#1", To: "container_system_launch:600/g1#1", Note: "time intervals intersect; not proven to be the same launch"}},
		Unattributed: []tracequery.LaunchRecordView{unattributed},
		SourceComments: []tracequery.LaunchSourceCommentRow{{Table: "app_startup", RowID: 3, OwnerPID: 600, StartNS: 10_010_000_000, EndNS: 10_020_000_000, WindowRelation: "inside",
			Visibility: "typed_comment_only"}},
		Counts: tracequery.LaunchInstancesCounts{CaptureInstances: 40, TargetInstances: 20, OutsideWindow: 3, WindowInstances: 17, ListedInstances: 1, OmittedInstances: 16,
			WindowRelations: 30, ListedRelations: 2, OmittedRelations: 28, WindowUnattributed: 20, ListedUnattributed: 1, OmittedUnattributed: 19,
			WindowSourceComments: 5, ListedSourceComments: 1, OmittedSourceComments: 4, OwnerUnknownComments: 2, Hosts: 3, ListedHosts: 1, OmittedHosts: 2},
		Caveats: []string{"launch_token_rows_without_host_tgid=3"},
	}
}

// Every dimension of a listed instance and every typed omission count is
// stated in the text.
func TestTraceLaunchInstancesTextStatesEveryDimension(t *testing.T) {
	p := launchTextFullView()
	text := TraceLaunchInstancesText(p)
	launchTextNegatives(t, "full", text)
	launchTextGolden(t, "full_view", text)
	for _, want := range []string{
		// Q9: every cap states its omitted count.
		"实例：全采集=40，目标范围=20（其中窗口外=3），窗口内=17，列出=1，按上限省略=16。",
		"各进程窗口内实例数：600=17（省略进程=2）。",
		"  另省略阶段=4。", "  另省略间隔=2。", "  另省略端点=1。", "  另省略关联记录=6。",
		"（另省略名称=2）", "  另省略进程阶段=1、进程事件=2、超出保留的进程事件=3。",
		"关系：窗口内=30，列出=2，按上限省略=28。",
		"未归属记录：窗口内=20，列出=1，省略=19。",
		"来源表注释行：窗口内=5，列出=1，省略=4，归属进程未知=2；注释行不是启动实例。",
		// Q5 / Q8: the relayed type and its basis; the vendor record beside it.
		"；reported_type=warm；reported_type_basis=relayed_from_completion_record；vendor_cold_app_start=closed；process_phases_at=first_launch_of_generation；",
		// Q4 / Q8 / N5: every endpoint status, its order and witness.
		"  端点 system_first_frame_report：candidate；依据=exact_reported_pid_live_generation_report_precedes_launch_anchor；顺序=before_launch_anchor；位置=行9@10.009000秒；窗口关系=inside；记录=\"RSJankStats::ReportEventFirstFrame app pid \" TID=1800 进程=1425。",
		"  端点 app_first_content_draw：ambiguous；依据=self_reported_surface_not_structurally_unique_in_generation。",
		"  端点 interactive：not_witnessed；依据=no_interactive_token。",
		// Derived phases: every status; no length where none exists.
		"  派生阶段 process_create：status=witnessed；起=\"process start (sched_wakeup_new)\" 行1@10.001000秒；止=\"AppSpawnExecuteClearEnvHook begin\" 行2@10.002000秒；时长=1.000ms；窗口关系=inside 窗口内=1.000ms。",
		"  派生阶段 page_refresh：status=end_not_witnessed；起=\"ReceiveVsync name: end\" 行8@10.008000秒；止=未记录；时长=未知；窗口关系=ends_after_begin_unknown 窗口内=未知。",
		"  派生阶段 business_init：status=belongs_to_first_launch_of_generation。",
		"  派生阶段 page_load：status=end_precedes_begin；起=\"a end\" 行12@10.012000秒；止=\"b end\" 行11@10.011000秒；时长=未知；窗口关系=ends_after_begin_unknown 窗口内=未知。",
		"  记录间隔（unattributed）：行5@10.005000秒→行6@10.006000秒，时长=1.000ms，窗口内=1.000ms。",
		// Unattributed rows are listed with the pid they report.
		"- 未归属记录：\"RSJankStats::ReportEventFirstFrame app pid \"；TID=1800 进程=1425；begin=行30@10.030000秒 end=行31@10.031000秒；completion=closed；时长=1.000ms；窗口关系=inside 窗口内=1.000ms；报告pid=4242。",
		"- 进程 600 第1代：start_kind=pool_specialized（AppSpawnExecuteClearEnvHook）start=行2@10.002000秒 specialization=行2@10.002000秒；end_kind=alive_at_capture_end end=未记录；namespace_pid=未发布（ambiguous_not_published）；名称=a/b/c/d（另省略名称=2）。",
		"  进程区间 fork_to_specialization：status=begin_not_witnessed；未记录→行2@10.002000秒；时长=未知；窗口内=未知。",
		"- 关系 self_reported_package（exact=true）：container_system_launch:600/g1#1 → container_process:600/g1#1。",
		"- 关系 time_overlap_only（exact=false）：native_ability:2121/g1#1 → container_system_launch:600/g1#1；time intervals intersect; not proven to be the same launch。",
		"- 来源表注释行（visibility=typed_comment_only）：table=app_startup row_id=3 owner_pid=600 start_ns=10010000000 end_ns=10020000000 窗口关系=inside。",
		"；complete=false。",
		"- launch_token_rows_without_host_tgid=3\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("launch text lacks %q:\n%s", want, text)
		}
	}
}

// The pid line states how the pid selected a host process in plain words,
// one wording per identity basis; the basis label itself never appears.
func TestTraceLaunchInstancesTextStatesThePIDBasisInWords(t *testing.T) {
	for basis, want := range map[string]string{
		tracequery.LaunchPIDBasisHostProcess:           "；目标进程pid=442（按宿主进程号匹配）；",
		tracequery.LaunchPIDBasisHostProcessSliceOnly:  "；目标进程pid=442（按宿主进程号匹配；全采集的进程身份事实不可得，只核对了已加载的片段）；",
		tracequery.LaunchPIDBasisContainerPIDUnique:    "；目标进程pid=442（容器内进程号，属于唯一的宿主进程=7478）；",
		tracequery.LaunchPIDBasisContainerPIDAmbiguous: "；目标进程pid=442（容器内进程号，属于多个宿主进程，未按进程列出）；",
	} {
		p := tracequery.LaunchInstancesResult{Status: "available", SourcePath: "<capture>", TargetPID: 442, MembershipAuthority: basis, Instances: []tracequery.LaunchInstanceView{}}
		if basis == tracequery.LaunchPIDBasisContainerPIDUnique {
			p.TargetHostPID = 7478
		}
		text := TraceLaunchInstancesText(p)
		if !strings.Contains(text, want) {
			t.Fatalf("basis %s: want %q in\n%s", basis, want, text)
		}
		launchTextNegatives(t, basis, text)
	}
}

// A source-table comment row whose owner is unknown (listed when no pid is
// selected) states its owner issue and names no process.
func TestTraceLaunchInstancesTextOwnerlessCommentNamesNoProcess(t *testing.T) {
	p := tracequery.LaunchInstancesResult{Status: "available", SourcePath: "<capture>", Instances: []tracequery.LaunchInstanceView{},
		SourceComments: []tracequery.LaunchSourceCommentRow{{Table: "app_startup", RowID: 4, OwnerIssue: "null_reference", StartNS: 10_010_000_000, EndNS: 10_020_000_000,
			WindowRelation: "inside", Visibility: "typed_comment_only"}},
		Counts: tracequery.LaunchInstancesCounts{WindowSourceComments: 1, ListedSourceComments: 1}}
	text := TraceLaunchInstancesText(p)
	want := "- 来源表注释行（visibility=typed_comment_only）：table=app_startup row_id=4 owner_issue=\"null_reference\" start_ns=10010000000 end_ns=10020000000 窗口关系=inside。"
	if !strings.Contains(text, want) || strings.Contains(text, "owner_pid=") {
		t.Fatalf("ownerless comment row: want %q and no owner_pid in\n%s", want, text)
	}
	launchTextNegatives(t, "ownerless comment", text)
}

// The decoder refuses a window whose published target pid differs from its
// record's and a window record carrying two launch notes.
func TestDecodeTraceLaunchInstancesRefusesTargetAndNoteTampering(t *testing.T) {
	path, _ := launchToolFixture(t)
	bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	r, _ := launchToolCall(t, bus, map[string]any{"source": "path", "path": path, "view": "launch_instances", "pid": 600})
	var window types.ObservationRecord
	var members []types.ObservationRecord
	for _, o := range r.Observations {
		if IsTraceLaunchWindowRecord(o) {
			window = o
		} else {
			members = append(members, o)
		}
	}
	if _, ok := DecodeTraceLaunchInstances(window, members); !ok {
		t.Fatal("fixture call does not decode")
	}
	retarget := window
	retarget.RichNotes = nil
	for _, n := range window.RichNotes {
		if v, ok := strings.CutPrefix(n, types.TraceNoteKeyLaunchInstances+"="); ok {
			var note map[string]any
			if err := json.Unmarshal([]byte(v), &note); err != nil {
				t.Fatal(err)
			}
			note["target_pid"] = 601
			body, _ := json.Marshal(note)
			n = types.TraceNoteKeyLaunchInstances + "=" + string(body)
		}
		retarget.RichNotes = append(retarget.RichNotes, n)
	}
	if _, ok := DecodeTraceLaunchInstances(retarget, members); ok {
		t.Fatal("a window whose published target pid differs from its record decoded")
	}
	doubled := window
	doubled.RichNotes = append([]string(nil), window.RichNotes...)
	for _, n := range window.RichNotes {
		if strings.HasPrefix(n, types.TraceNoteKeyLaunchInstances+"=") {
			doubled.RichNotes = append(doubled.RichNotes, n)
		}
	}
	if _, ok := DecodeTraceLaunchInstances(doubled, members); ok {
		t.Fatal("a window record with two launch notes decoded")
	}
}
