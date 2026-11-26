package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	promptcontext "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/skill/glossarylint"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A semantic row whose marker records a wait is waiting time of the thread
// that records it, not work that thread executed. Every model-facing consumer
// of such a row reads the one stance decision of the projection package.

const (
	hmc378Wait     = "GC: Wait For Completion Alloc"
	hmc378Executed = "H:FullGC::RunPhases;GCReason2"
)

type hmc378Line struct {
	ts   float64
	text string
}

type hmc378Trace struct{ lines []hmc378Line }

func (c *hmc378Trace) add(ts float64, comm string, tid, tgid, cpu int, format string, args ...any) {
	c.lines = append(c.lines, hmc378Line{ts, fmt.Sprintf("%16s-%-5d (%7d) [%03d] .... %.6f: %s", comm, tid, tgid, cpu, ts, fmt.Sprintf(format, args...))})
}

func (c *hmc378Trace) run(ts float64, comm string, tid, tgid, cpu int) {
	c.add(ts, "swapper", 0, 0, cpu, "sched_switch: prev_comm=swapper prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=%s next_pid=%d next_prio=120", comm, tid)
}

func (c *hmc378Trace) sleep(ts float64, comm string, tid, tgid, cpu int) {
	c.add(ts, comm, tid, tgid, cpu, "sched_switch: prev_comm=%s prev_pid=%d prev_prio=120 prev_state=S ==> next_comm=swapper next_pid=0 next_prio=120", comm, tid)
}

func (c *hmc378Trace) span(start, end float64, comm string, tid, tgid, cpu int, name string) {
	c.add(start, comm, tid, tgid, cpu, "tracing_mark_write: B|%d|%s", tgid, name)
	c.add(end, comm, tid, tgid, cpu, "tracing_mark_write: E|%d", tgid)
}

// hmc378WaitCapture: main-100 records a collection wait over [10.010, 10.250)
// and sleeps inside it until relay-200 wakes it at 10.2005; relay-200 records
// the same wait over its own sleep, which the collector HeapTaskDaemon-150
// ends. js-300 of the same process runs a collection of its own over
// [10.020, 10.060).
func hmc378WaitCapture(t *testing.T) string {
	t.Helper()
	var c hmc378Trace
	c.run(10.000000, "main", 100, 100, 1)
	c.run(10.000200, "relay", 200, 100, 2)
	c.run(10.000100, "HeapTaskDaemon", 150, 100, 3)
	c.run(10.000300, "js", 300, 100, 0)
	c.span(10.005000, 10.199900, "HeapTaskDaemon", 150, 100, 3, "Background concurrent copying GC")
	c.span(10.010000, 10.250000, "main", 100, 100, 1, hmc378Wait)
	c.span(10.011000, 10.200300, "relay", 200, 100, 2, hmc378Wait)
	c.span(10.020000, 10.060000, "js", 300, 100, 0, hmc378Executed)
	c.sleep(10.070000, "js", 300, 100, 0)
	c.sleep(10.011500, "relay", 200, 100, 2)
	c.sleep(10.012000, "main", 100, 100, 1)
	c.add(10.200000, "HeapTaskDaemon", 150, 100, 3, "sched_wakeup: comm=relay pid=200 prio=120 target_cpu=002")
	c.sleep(10.200050, "HeapTaskDaemon", 150, 100, 3)
	c.run(10.200100, "relay", 200, 100, 2)
	c.add(10.200500, "relay", 200, 100, 2, "sched_wakeup: comm=main pid=100 prio=120 target_cpu=001")
	c.sleep(10.201000, "relay", 200, 100, 2)
	c.run(10.200600, "main", 100, 100, 1)
	c.sleep(10.300000, "main", 100, 100, 1)
	return c.write(t)
}

// hmc378SelfWaitCapture: main-100 records a collection wait over
// [10.020, 10.060) while it runs, then sleeps from 10.100 until waker-150
// wakes it at 10.200; js-300 runs a collection of its own over
// [10.020, 10.060).
func hmc378SelfWaitCapture(t *testing.T) string {
	t.Helper()
	var c hmc378Trace
	c.run(10.000000, "main", 100, 100, 1)
	c.run(10.000100, "waker", 150, 100, 2)
	c.run(10.000300, "js", 300, 100, 0)
	c.span(10.020000, 10.060000, "main", 100, 100, 1, hmc378Wait)
	c.span(10.020000, 10.060000, "js", 300, 100, 0, hmc378Executed)
	c.sleep(10.070000, "js", 300, 100, 0)
	c.sleep(10.100000, "main", 100, 100, 1)
	c.add(10.200000, "waker", 150, 100, 2, "sched_wakeup: comm=main pid=100 prio=120 target_cpu=001")
	c.run(10.200100, "main", 100, 100, 1)
	c.sleep(10.290000, "main", 100, 100, 1)
	return c.write(t)
}

func (c *hmc378Trace) write(t *testing.T) string {
	t.Helper()
	sort.SliceStable(c.lines, func(i, j int) bool { return c.lines[i].ts < c.lines[j].ts })
	var b strings.Builder
	b.WriteString("# tracer: nop\n")
	for _, line := range c.lines {
		b.WriteString(line.text + "\n")
	}
	path := filepath.Join(t.TempDir(), "synthetic.ftrace")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// hmc378LaneRows returns the row lines (rows and their member lines) of the
// inventory lane whose header starts with header.
func hmc378LaneRows(text, header string) []string {
	var rows []string
	in := false
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(line, header):
			in = true
		case in && (strings.HasPrefix(line, "  - ") || strings.HasPrefix(line, "    - ")):
			rows = append(rows, line)
		case in:
			in = false
		}
	}
	return rows
}

func hmc378RequestText(t *testing.T, ctx *types.AgentContext) (string, string) {
	t.Helper()
	messages, tools := hmc377CaptureFirstRequest(t, ctx)
	var text strings.Builder
	for _, message := range messages {
		text.WriteString(message.Content)
		text.WriteString("\n")
	}
	raw, err := json.Marshal(tools)
	if err != nil {
		t.Fatal(err)
	}
	return text.String(), string(raw)
}

// Public entry: the batch's four exploration views of a synthetic capture,
// then the actual first finalizer request through a capturing adapter.
func TestHMC378FirstRequestListsRecordedWaitsApartFromExecutedWork(t *testing.T) {
	c := hmc377Capture{name: "synthetic", tid: 100, start: 10.0, end: 10.31}
	ctx := hmc377CaptureFinalizerContext(t, c, hmc378WaitCapture(t))
	text, tools := hmc378RequestText(t, ctx)

	waits := hmc378LaneRows(text, "- recorded_semantic_waits (")
	work := hmc378LaneRows(text, "- deterministic_semantic_spans (")
	if strings.Count(text, traceDecisionRecordedWaitsHeader+"\n") != 1 || strings.Count(text, "  "+traceDecisionRecordedWaitsTeaching+"\n") != 1 {
		t.Errorf("the recorded-wait lane is written once with its own teaching: header %d, teaching %d",
			strings.Count(text, traceDecisionRecordedWaitsHeader+"\n"), strings.Count(text, "  "+traceDecisionRecordedWaitsTeaching+"\n"))
	}
	for _, subject := range []string{"main-100", "relay-200"} {
		row := fmt.Sprintf("  - subject=`%s`; semantic_class=`gc_pause`; span=`%s`;", subject, hmc378Wait)
		if !hmc378HasPrefix(waits, row) {
			t.Errorf("the wait of %s is not in the recorded-wait lane: %q", subject, waits)
		}
		if hmc378HasPrefix(work, row) {
			t.Errorf("the wait of %s is listed as executed work: %q", subject, work)
		}
	}
	executed := fmt.Sprintf("  - subject=`js-300`; semantic_class=`gc_pause`; span=`%s`;", hmc378Executed)
	if !hmc378HasPrefix(work, executed) || hmc378HasPrefix(waits, executed) {
		t.Errorf("the executed collection belongs to the work lane only: work=%q waits=%q", work, waits)
	}

	// No row leaves the request: the two lanes hold exactly the rows the one
	// row writer gives for the whole selection.
	var want []string
	for _, projection := range types.CompileTraceCausalProjectionSet(answerDocObservationLedger(ctx)).Projections {
		var b strings.Builder
		for _, node := range traceDecisionSemanticOptimizationSpans(projection, 0) {
			traceDecisionWriteSemanticInventoryRow(&b, node)
		}
		want = append(want, strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")...)
	}
	got := append(append([]string(nil), work...), waits...)
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the lanes do not hold exactly the selected rows:\n got %q\nwant %q", got, want)
	}

	// The one label of the collection family carries the reader scope of each
	// stance its rows have, executed work first; the ranked wait speaks the
	// recorded-wait wording.
	var wantScopes []string
	for _, node := range []types.TraceCausalProjectionNode{{SpanName: hmc378Executed}, {SpanName: hmc378Wait}} {
		permitted, unproved := traceFinalReaderMechanismScopeForNode(node, "gc_pause", true)
		wantScopes = append(wantScopes, fmt.Sprintf("    permitted_reader_mechanism_scope=%q; not_proven_reader_mechanisms=%q. These are evidence boundaries for this exact typed cause family, not a system-authored diagnosis.", permitted, unproved))
	}
	label := fmt.Sprintf("  - permitted_reader_cause_label=%q;", tool.TraceMeasurementNodeTypeDisplayLabel("gc_pause", types.TraceCausalProjectionNode{SemanticClass: "gc_pause"}, true))
	if got := hmc378LabelScopes(text, label); strings.Join(got, "\n") != strings.Join(wantScopes, "\n") {
		t.Errorf("the collection label carries scopes %q, want %q", got, wantScopes)
	}
	waitPermitted, waitUnproved := traceFinalReaderMechanismScopeForNode(types.TraceCausalProjectionNode{SpanName: hmc378Wait}, "gc_pause", true)
	if !strings.Contains(text, fmt.Sprintf("    证据允许的表述：%s；尚未证明：%s。\n", waitPermitted, waitUnproved)) {
		t.Error("the ranked recorded wait does not speak the recorded-wait wording")
	}

	// The description example is the abstract placeholder in both copies.
	example := "线程 A 执行某项工作约 N ms，目标线程在此期间等待 A 完成"
	if !strings.Contains(text, example) || !strings.Contains(tools, example) {
		t.Error("the abstract description example is missing from the selector context or the selector schema")
	}
	for _, surface := range []string{text, tools} {
		if strings.Contains(surface, "HeapTaskDaemon 执行") || strings.Contains(surface, "等待堆锁") {
			t.Error("the first request still teaches the collector-and-lock example")
		}
	}
}

// hmc378LabelScopes returns the scope lines printed under the reader label
// line that starts with label.
func hmc378LabelScopes(text, label string) []string {
	var scopes []string
	in := false
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(line, label):
			in = true
		case in && strings.HasPrefix(line, "    permitted_reader_mechanism_scope="):
			scopes = append(scopes, line)
		case in:
			return scopes
		}
	}
	return scopes
}

func hmc378HasPrefix(lines []string, prefix string) bool {
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

// The lanes read the stance of the row, never its name: a merged row is a
// wait only when every member is, and a fold without a name is read the same
// way. Every selected row is in exactly one lane, in selection order.
func TestHMC378SemanticInventoryLanesReadTheRowStance(t *testing.T) {
	node := func(subject, span string, impact float64) types.TraceCausalProjectionNode {
		return types.TraceCausalProjectionNode{Subject: subject, SpanName: span, SemanticClass: "gc_pause", ImpactMS: impact, LineStart: int(impact), LineEnd: int(impact)}
	}
	waitsFold := node("waits-fold", "", 40)
	waitsFold.MergedCount, waitsFold.MergedRecordsWait = 3, true
	mixedFold := node("mixed-fold", hmc378Wait, 30)
	mixedFold.MergedCount = 3
	projection := types.TraceCausalProjection{SemanticSpans: []types.TraceCausalProjectionNode{
		node("waiter", hmc378Wait, 50), waitsFold, mixedFold, node("worker", hmc378Executed, 20), node("verifier", "VerifyClass com.example.T", 10),
	}}
	var b strings.Builder
	traceDecisionWriteSemanticInventoryLanes(&b, projection)
	text := b.String()
	subjects := func(header string) string {
		var out []string
		for _, row := range hmc378LaneRows(text, header) {
			if strings.HasPrefix(row, "  - subject=`") {
				out = append(out, strings.SplitN(strings.TrimPrefix(row, "  - subject=`"), "`", 2)[0])
			}
		}
		return strings.Join(out, " ")
	}
	// Selection order: by value, rows of vocabulary-classified work off the
	// chain last.
	if got := subjects("- recorded_semantic_waits ("); got != "waits-fold waiter" {
		t.Errorf("recorded-wait lane %q, want %q", got, "waits-fold waiter")
	}
	if got := subjects("- deterministic_semantic_spans ("); got != "mixed-fold verifier worker" {
		t.Errorf("work lane %q, want %q", got, "mixed-fold verifier worker")
	}
	// A projection with one stance writes one lane.
	for _, c := range []struct {
		rows   []types.TraceCausalProjectionNode
		header string
		absent string
	}{
		{[]types.TraceCausalProjectionNode{node("waiter", hmc378Wait, 50)}, traceDecisionRecordedWaitsHeader, traceDecisionSemanticWorkHeader},
		{[]types.TraceCausalProjectionNode{node("worker", hmc378Executed, 20)}, traceDecisionSemanticWorkHeader, traceDecisionRecordedWaitsHeader},
	} {
		var one strings.Builder
		traceDecisionWriteSemanticInventoryLanes(&one, types.TraceCausalProjection{SemanticSpans: c.rows})
		if !strings.Contains(one.String(), c.header) || strings.Contains(one.String(), c.absent) {
			t.Errorf("a one-stance inventory writes only its lane:\n%s", one.String())
		}
	}
}

// The reader-facing handoff prints one label per typed token and, under it,
// the scope of every stance its rows have: once each, whichever pool or
// projection the rows are in. A token outside the semantic scope keeps its
// one scope whatever its rows record.
func TestHMC378ReaderScopeFollowsTheStanceOfEachRow(t *testing.T) {
	semantic := func(span, relevance string) types.TraceCausalProjectionNode {
		return types.TraceCausalProjectionNode{Subject: "t-1", SpanName: span, SemanticClass: "gc_pause", TypeToken: "gc_pause", ChainRelevance: relevance, ImpactMS: 5}
	}
	scope := func(node types.TraceCausalProjectionNode, token string) string {
		permitted, unproved := traceFinalReaderMechanismScopeForNode(node, token, false)
		return fmt.Sprintf("permitted_reader_mechanism_scope=%q; not_proven_reader_mechanisms=%q.", permitted, unproved)
	}
	executedScope := scope(semantic(hmc378Executed, ""), "gc_pause")
	waitScope := scope(semantic(hmc378Wait, ""), "gc_pause")
	if executedScope == waitScope {
		t.Fatal("a recorded wait has a scope of its own")
	}
	for _, c := range []struct {
		label          string
		set            types.TraceCausalProjectionSet
		executed, wait int
	}{
		{"executed only", types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{{SemanticSpans: []types.TraceCausalProjectionNode{semantic(hmc378Executed, "background")}}}}, 1, 0},
		{"waits only", types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{{SemanticSpans: []types.TraceCausalProjectionNode{semantic(hmc378Wait, "on_chain")}}}}, 0, 1},
		{"both, wait first", types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{{
			RankedSeats:   []types.TraceCausalProjectionNode{semantic(hmc378Wait, "on_chain")},
			SemanticSpans: []types.TraceCausalProjectionNode{semantic(hmc378Wait, "on_chain"), semantic(hmc378Executed, "background")},
		}}}, 1, 1},
		{"both, two projections", types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{
			{SemanticSpans: []types.TraceCausalProjectionNode{semantic(hmc378Executed, "background")}},
			{SemanticSpans: []types.TraceCausalProjectionNode{semantic(hmc378Wait, "on_chain")}},
		}}, 1, 1},
	} {
		got := renderTraceFinalReaderFacingLanguageHandoff(c.set, nil, "en")
		if strings.Count(got, "permitted_reader_cause_label=") != 1 {
			t.Errorf("%s: the token speaks one label:\n%s", c.label, got)
		}
		if strings.Count(got, executedScope) != c.executed || strings.Count(got, waitScope) != c.wait {
			t.Errorf("%s: executed scope %d (want %d), wait scope %d (want %d):\n%s", c.label,
				strings.Count(got, executedScope), c.executed, strings.Count(got, waitScope), c.wait, got)
		}
	}
	blocking := types.TraceCausalProjectionNode{Subject: "t-2", SpanName: hmc378Wait, TypeToken: "blocking_span", Object: "blocking_span", ImpactMS: 5, ChainRelevance: "on_chain"}
	got := renderTraceFinalReaderFacingLanguageHandoff(types.TraceCausalProjectionSet{Projections: []types.TraceCausalProjection{{RankedSeats: []types.TraceCausalProjectionNode{blocking}}}}, nil, "en")
	if want := scope(blocking, "blocking_span"); strings.Count(got, want) != 1 || strings.Contains(got, waitScope) {
		t.Errorf("a blocking row keeps the blocking scope once:\n%s", got)
	}
}

// Bounded fact requests: a recorded wait is stated as a wait of its host, and
// the target's own recorded wait is never its observed work. Public entry: the
// attached capture through trace_query, then the finalizer context the way the
// dispatch builds it.
func TestHMC378BoundedSemanticFactsStateRecordedWaitsAsWaits(t *testing.T) {
	for _, c := range []struct {
		name, capture, targetScope string
	}{
		// The target's wait is on its dependency chain: the existing chain
		// record scope stays, the stance joins it.
		{"on the chain", hmc378WaitCapture(t), "other_thread_chain_record"},
		// The target's wait lies outside its chain window.
		{"outside the chain", hmc378SelfWaitCapture(t), "target_thread_recorded_wait"},
	} {
		t.Run(c.name, func(t *testing.T) {
			hosts := hmc378BoundedFactHosts(t, c.capture)
			target, ok := hosts["main-100"]
			if !ok || !strings.Contains(target, "host_scope="+c.targetScope+";") || !strings.HasSuffix(target, "; span_stance=recorded_wait") || strings.Contains(target, "observed_work") {
				t.Errorf("the target's recorded wait is stated as a wait of its host: %q", target)
			}
			if relay, ok := hosts["relay-200"]; ok && (!strings.HasSuffix(relay, "; span_stance=recorded_wait") || strings.Contains(relay, "observed_work")) {
				t.Errorf("the relay's recorded wait is stated as a wait: %q", relay)
			}
			if executed, ok := hosts["js-300"]; ok && strings.Contains(executed, "span_stance=") {
				t.Errorf("executed work carries no wait stance: %q", executed)
			}
		})
	}
}

// hmc378BoundedFactHosts renders the bounded fact inventory of a capture for a
// duration question about main-100 and returns each host line by host.
func hmc378BoundedFactHosts(t *testing.T, capture string) map[string]string {
	t.Helper()
	dir := t.TempDir()
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "capture.ftrace")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	start, end := 10.0, 10.31
	bus := &types.BusContext{RepoRoot: dir, WorkDir: filepath.Join(dir, ".codrax", "blob", "hmc378"),
		AttachedHitrace: string(raw), AttachedHitraceSource: "generic_ftrace", Mutable: types.NewMutableState("Bounded trace facts"),
		RuntimeArtifactPreflight: types.RuntimeArtifactPreflightProfile{Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: path, Carrier: "attachment"}}},
		AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
			RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet, FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration}},
			RuntimeTargets:         []types.RuntimeTarget{{Kind: types.RuntimeTargetKindThread, PID: 100, Thread: "main-100", Source: "user_explicit"}},
			RuntimeArtifactScopeProfile: &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow,
				TimeStart: &start, TimeEnd: &end, SourceQuote: "10.000000..10.310000"},
		}},
	}
	params := json.RawMessage(`{"source":"attached_trace","view":"root_cause_rank","pid":100,"time_start":10,"time_end":10.31}`)
	result, err := (&tool.TraceQuery{}).Execute(bus, params)
	if err != nil || !result.Success || result.TraceQuerySourceRead.Path() == "" {
		t.Fatalf("the query must publish a physical-source receipt: %v %+v", err, result.Summary)
	}
	bus.Mutable.AppendDispatchToolResult(result)
	got := renderAnswerDocTraceDecisionHandoff(promptcontext.BuildAgentContext(bus, types.AgentFinalizer, types.StageFinalize))
	if !strings.Contains(got, "Bounded Semantic Span Facts") || !strings.Contains(got, "These are measured semantic span records") ||
		!strings.Contains(got, "A row with span_stance=recorded_wait is waiting time its host thread recorded while another thread worked") {
		t.Fatalf("the bounded fact inventory and its stance sentence were not rendered:\n%s", got)
	}
	hosts := map[string]string{}
	for _, line := range strings.Split(got, "\n") {
		if strings.HasPrefix(line, "  host=") {
			hosts[strings.SplitN(strings.TrimPrefix(line, "  host=\""), "\"", 2)[0]] = line
		}
	}
	return hosts
}

// One source per teaching sentence: the trace_query description, its
// parameter schema, the trace skill item and the explorer's work-relation note
// each quote the recorded-wait teaching once, and no surface keeps the
// unqualified mandate it replaced. Every new model-facing text passes the
// project's jargon scanner.
func TestHMC378RecordedWaitTeachingHasOneSourceOnEveryInvestigationSurface(t *testing.T) {
	explorer := renderExplorerRuntimeQuestionScopeWorkflow(&types.AgentContext{AnalysisIR: &types.AnalysisIR{RequestModel: types.RequestModel{
		RuntimeQuestionProfile: &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeCausalDiagnosis, RuntimeWorkRelationRequested: true},
	}}})
	var item string
	for _, tierB := range traceTeachingSkill(t, "explore-skill").WorkflowTierB {
		if strings.HasPrefix(tierB.Body, "TRACE SEMANTIC SPAN ROOT CAUSES:") {
			item = tierB.Body
		}
	}
	surfaces := map[string]string{
		"description": (&tool.TraceQuery{}).Description(),
		"parameters":  string((&tool.TraceQuery{}).Parameters()),
		"skill item":  item,
		"explorer":    explorer,
	}
	for name, surface := range surfaces {
		if strings.Count(surface, skill.TraceRecordedWaitTeaching) != 1 {
			t.Errorf("%s quotes the recorded-wait teaching %d times, want once", name, strings.Count(surface, skill.TraceRecordedWaitTeaching))
		}
		for _, retired := range []string{"Every semantic row remains a deterministic optimization point", "while every semantic row stays a deterministic optimization point"} {
			if strings.Contains(surface, retired) {
				t.Errorf("%s keeps the unqualified mandate %q", name, retired)
			}
		}
	}
	if !strings.Contains(item, "from trace_semantic_span (as a deterministic optimization point, or as a recorded wait when it is one) together with its raw share") {
		t.Error("the skill item's mention mandate does not name the recorded wait")
	}
	zhPermitted, zhUnproved := traceFinalReaderMechanismScopeForNode(types.TraceCausalProjectionNode{SpanName: hmc378Wait}, "gc_pause", true)
	enPermitted, enUnproved := traceFinalReaderMechanismScopeForNode(types.TraceCausalProjectionNode{SpanName: hmc378Wait}, "gc_pause", false)
	for name, text := range map[string]string{
		"teaching": skill.TraceRecordedWaitTeaching, "lane header": traceDecisionRecordedWaitsHeader, "lane teaching": traceDecisionRecordedWaitsTeaching,
		"scope zh": zhPermitted + zhUnproved, "scope en": enPermitted + enUnproved,
		"description example": types.TraceRootCauseDescriptionTeaching(),
	} {
		if hits := glossarylint.ScanText(name, text); len(hits) > 0 {
			t.Errorf("%s carries internal terms: %v", name, hits)
		}
	}
}
