package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	promptcontext "github.com/hanchaoqun/codrax/internal/context"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/traceinput"
	"github.com/hanchaoqun/codrax/internal/types"
)

// HMC §378 RE-B1 rungs (cap) and (unit), R-378-7 §3: the answer request names
// a trace file by its file name and a query by its stored record's
// publication, states each once in the trace-file unit assembled from the
// units the request carries, and changes nothing else. Every test runs the
// public finalizer entry twice on one state, once with the dispatch's
// identity table and once without, and compares the two requests.

// dispatchFinalizerIdentity is dispatchFinalizer with the identity table off
// or on.
func dispatchFinalizerIdentity(t *testing.T, ctx *types.AgentContext, sk *skill.Config, window int, off bool) dynamicContextDispatch {
	t.Helper()
	capture := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errDynamicContextRequestCaptured}, window: window}
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	finalizer := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
		AgentSettings: types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce}}).(*BaseAgent)
	eval := finalizer.eval.(*answerDocumentEvaluator)
	eval.requestIdentityOff = off
	var run dynamicContextDispatch
	_, run.err = finalizer.Execute(ctx, sk)
	run.sent, run.eval = capture.calls, eval
	if capture.calls > 0 {
		run.messages, run.tools = capture.messages, capture.tools
		run.requestSize = llm.EstimateRequestBytes(capture.messages, capture.tools)
		run.dynamic = hmc326DynamicRequestMessage(t, capture)
	}
	return run
}

// dispatchExpandedAndCompacted runs the expanded and the compacted request of
// one state, after a first dispatch that settles what a dispatch records on
// the state, and checks that a further expanded dispatch is the expanded
// request again: the two differ by the table alone.
func dispatchExpandedAndCompacted(t *testing.T, ctx *types.AgentContext, sk *skill.Config, window int) (expanded, compacted dynamicContextDispatch) {
	t.Helper()
	dispatchFinalizerIdentity(t, ctx, sk, window, true)
	expanded = dispatchFinalizerIdentity(t, ctx, sk, window, true)
	compacted = dispatchFinalizerIdentity(t, ctx, sk, window, false)
	again := dispatchFinalizerIdentity(t, ctx, sk, window, true)
	if expanded.dynamic != again.dynamic || expanded.requestSize != again.requestSize {
		t.Fatal("fixture: two expanded dispatches of one settled state differ")
	}
	// The compacted dispatch was not the last: rebuild it so the table and
	// the session registry are its own.
	compacted = dispatchFinalizerIdentity(t, ctx, sk, window, false)
	return expanded, compacted
}

// identityStatement is the trace-file unit as the model reads it.
type identityStatement struct {
	text    string
	files   map[string]string            // file name -> path
	records map[string]map[string]string // publication -> field -> value
}

var (
	identityTraceFileLine   = regexp.MustCompile("^- trace_file=`([^`]+)`; path=`([^`]+)`$")
	identityQueryRecordLine = regexp.MustCompile("^- query_record=`([^`]+)`(.*)$")
	identityRecordField     = regexp.MustCompile("; (tool_call_id|query_scope|payload_ref|raw_ref)=`([^`]*)`")
)

// readIdentityStatement parses the unit out of a dynamic message and returns
// the message without it.
func readIdentityStatement(t *testing.T, dynamic string) (identityStatement, string) {
	t.Helper()
	at := strings.Index(dynamic, types.AnswerRequestIdentityStatementHeading+"\n")
	if at < 0 {
		return identityStatement{}, dynamic
	}
	end := strings.Index(dynamic[at:], "\n\n- ")
	end = at + end + 1 + strings.Index(dynamic[at+end+1:], "\n\n") + 1
	unit := dynamic[at:end]
	statement := identityStatement{text: unit, files: map[string]string{}, records: map[string]map[string]string{}}
	for _, line := range strings.Split(unit, "\n") {
		if m := identityTraceFileLine.FindStringSubmatch(line); m != nil {
			statement.files[m[1]] = m[2]
		} else if m := identityQueryRecordLine.FindStringSubmatch(line); m != nil {
			fields := map[string]string{}
			for _, f := range identityRecordField.FindAllStringSubmatch(m[2], -1) {
				fields[f[1]] = f[2]
			}
			statement.records[m[1]] = fields
		}
	}
	return statement, dynamic[:at] + dynamic[end+1:]
}

// normalizeIdentityLine writes a line of either request with every stated
// path named by its file name and every field that carries a stated record's
// stored result, stored summary or query scope, and every query_record field,
// removed: what is left is what the compaction must not change.
func normalizeIdentityLine(line string, statement identityStatement) string {
	return normalizeIdentityLineFor(line, statement, nil)
}

// identityRowRecords is the records a compacted row names: the publication
// its observation_id starts with and every query_record it carries.
func identityRowRecords(line string) map[string]bool {
	out := map[string]bool{}
	for _, publication := range regexp.MustCompile(`trace_query:publication-[0-9a-f]{64}`).FindAllString(line, -1) {
		out[publication] = true
	}
	return out
}

// normalizeIdentityLineFor is normalizeIdentityLine with only the stored
// fields of the records in rowRecords removed (all stated records when nil):
// a row may leave its stored fields only to a stated record it names.
func normalizeIdentityLineFor(line string, statement identityStatement, rowRecords map[string]bool) string {
	records := statement.records
	if rowRecords != nil {
		records = map[string]map[string]string{}
		for publication, fields := range statement.records {
			if rowRecords[publication] {
				records[publication] = fields
			}
		}
	}
	for name, path := range statement.files {
		line = strings.ReplaceAll(line, path, name)
		// A clamp cut the path short in a row: the fragment stands for it.
		line = regexp.MustCompile(`[^\s|`+"`"+`"=;,\[(]{12,}?\.\.\.\[truncated\]`).ReplaceAllStringFunc(line, func(fragment string) string {
			if strings.HasPrefix(path, strings.TrimSuffix(fragment, "...[truncated]")) {
				return name
			}
			return fragment
		})
	}
	line = regexp.MustCompile(`selector "artifact_spans=[^"]*"`).ReplaceAllString(line, `selector "artifact_spans=<span>"`)
	var values []string
	for _, fields := range records {
		for _, key := range []string{"query_scope", "payload_ref", "raw_ref"} {
			if v := fields[key]; v != "" {
				values = append(values, regexp.QuoteMeta(v))
			}
		}
	}
	if len(values) > 0 {
		alt := strings.Join(values, "|")
		for _, pattern := range []string{
			` \| (?:payload_ref|raw_ref)=(?:` + alt + `)`,
			`"(?:payload_ref|raw_ref|query_scope_id)":"(?:` + alt + `)",?`,
			`[;；] ?(?:query_result|payload|query_scope)="(?:` + alt + `)"`,
			"query_scope=`(?:" + alt + ")`; ",
		} {
			line = regexp.MustCompile(pattern).ReplaceAllString(line, "")
		}
	}
	// A stored result or summary a clamp cut short is a fragment of a stated
	// record's value.
	line = regexp.MustCompile(` \| (?:payload_ref|raw_ref)=[^|`+"`"+`]*?\.\.\.\[truncated\]`).ReplaceAllStringFunc(line, func(field string) string {
		fragment := strings.TrimSuffix(field[strings.Index(field, "=")+1:], "...[truncated]")
		for _, fields := range records {
			for _, key := range []string{"payload_ref", "raw_ref"} {
				if v := fields[key]; v != "" && strings.HasPrefix(v, fragment) {
					return ""
				}
			}
		}
		return field
	})
	line = regexp.MustCompile(` \| query_record=trace_query:publication-[0-9a-f]+`).ReplaceAllString(line, "")
	line = regexp.MustCompile(`,?"query_record":"trace_query:publication-[0-9a-f]+"`).ReplaceAllString(line, "")
	return line
}

// assertIdentityRoundTrip holds a compacted request to the expanded request
// of the same state: the static messages and the schema are the same bytes;
// the dynamic message carries the unit once, right after its head note, and
// otherwise the same lines, each equal to its expanded line once both are
// normalized; every stated file name and record is used, and nothing used is
// unstated.
func assertIdentityRoundTrip(t *testing.T, name string, expanded, compacted dynamicContextDispatch) identityStatement {
	t.Helper()
	if expanded.sent != 1 || compacted.sent != 1 {
		t.Fatalf("%s: both requests must reach the adapter: %d / %d", name, expanded.sent, compacted.sent)
	}
	if len(expanded.messages) != len(compacted.messages) {
		t.Fatalf("%s: %d messages vs %d", name, len(expanded.messages), len(compacted.messages))
	}
	for i := range expanded.messages {
		if expanded.messages[i].Content == expanded.dynamic {
			continue
		}
		if a, b := expanded.messages[i], compacted.messages[i]; a.Role != b.Role || a.Content != b.Content {
			t.Errorf("%s: message %d (%s) changed; only the dynamic message may", name, i, expanded.messages[i].Role)
		}
	}
	e, _ := json.Marshal(expanded.tools)
	c, _ := json.Marshal(compacted.tools)
	if string(e) != string(c) {
		t.Errorf("%s: the tool schemas changed", name)
	}
	if strings.Contains(expanded.dynamic, types.AnswerRequestIdentityStatementHeading) {
		t.Fatalf("%s: the request without the table states identities", name)
	}
	statement, body := readIdentityStatement(t, compacted.dynamic)
	if statement.text == "" {
		t.Fatalf("%s: the compacted request has no trace-file unit", name)
	}
	if strings.Count(compacted.dynamic, types.AnswerRequestIdentityStatementHeading) != 1 {
		t.Errorf("%s: the unit is stated more than once", name)
	}
	if at := strings.Index(compacted.dynamic, types.AnswerRequestIdentityStatementHeading); at < 0 || compacted.dynamic[:at] != expanded.dynamic[:at] {
		t.Errorf("%s: the head of the dynamic message before the unit changed", name)
	}
	if unitAt := strings.Index(compacted.dynamic, types.AnswerRequestIdentityStatementHeading); unitAt < 0 || compacted.eval.promptBudget.Units[0].Unit != dynamicUnitTraceFilesAndQueryRecords.ID ||
		strings.Contains(compacted.dynamic[:unitAt], "\n### ") {
		t.Errorf("%s: the unit does not stand before every unit whose rows it serves", name)
	}
	el, cl := strings.Split(expanded.dynamic, "\n"), strings.Split(body, "\n")
	if len(el) != len(cl) {
		t.Fatalf("%s: the dynamic message has %d lines without the unit, %d expanded: a row was added or lost", name, len(cl), len(el))
	}
	changed := 0
	for i := range el {
		if el[i] == cl[i] {
			continue
		}
		changed++
		// The expanded line is normalized with the records the compacted
		// row names: a row may leave its stored fields only to those.
		row := identityRowRecords(cl[i])
		if ne, nc := normalizeIdentityLineFor(el[i], statement, row), normalizeIdentityLineFor(cl[i], statement, row); ne != nc {
			at := 0
			for at < len(ne) && at < len(nc) && ne[at] == nc[at] {
				at++
			}
			from := max(0, at-120)
			t.Errorf("%s: line %d changed beyond its identities at byte %d:\n  expanded:  …%.400s\n  compacted: …%.400s", name, i+1, at, ne[from:], nc[from:])
		}
	}
	if changed == 0 {
		t.Errorf("%s: no row was compacted although the unit states identities", name)
	}
	// Closure: a stated file name stands for at least one compacted path, a
	// stated record for at least one row that left its fields to it.
	for file, path := range statement.files {
		if strings.Count(expanded.dynamic, path) <= strings.Count(body, path) || !strings.Contains(body, file) {
			t.Errorf("%s: the file name %q is stated but names no compacted path", name, file)
		}
	}
	named := map[string]bool{}
	for _, m := range regexp.MustCompile(`query_record[=":]+(trace_query:publication-[0-9a-f]+)`).FindAllStringSubmatch(body, -1) {
		named[m[1]] = true
		if statement.records[m[1]] == nil {
			t.Errorf("%s: a row names the unstated record %s", name, m[1])
		}
	}
	// A row left its stored fields to the record it names when its expanded
	// line carries more stored-field keys than its compacted line; the keys
	// are counted, not the values, because a clamp may have cut the value
	// in the expanded line.
	left := map[string]bool{}
	storedKeys := func(line string) int {
		n := 0
		for _, key := range []string{"payload_ref=", "raw_ref=", "query_scope=", `"payload_ref"`, `"raw_ref"`, `"query_scope_id"`, "query_result=", "payload="} {
			n += strings.Count(line, key)
		}
		return n
	}
	for i := range el {
		if el[i] != cl[i] && storedKeys(el[i]) > storedKeys(cl[i]) {
			for _, publication := range regexp.MustCompile(`trace_query:publication-[0-9a-f]{64}`).FindAllString(cl[i], -1) {
				left[publication] = true
			}
		}
	}
	for publication, fields := range statement.records {
		used := named[publication] || left[publication]
		for _, key := range []string{"query_scope", "payload_ref", "raw_ref"} {
			if v := fields[key]; v != "" && strings.Count(expanded.dynamic, v) > strings.Count(body, v) {
				used = true
			}
		}
		if !used {
			t.Errorf("%s: the record %s is stated but no row left a field to it", name, publication)
		}
	}
	// The receipt counts what the unit states, and the session registers
	// the stated file names for answer ingest.
	receipt := compacted.eval.promptBudget.Identity
	unitBytes := -1
	for _, unit := range compacted.eval.promptBudget.Units {
		if unit.Unit == dynamicUnitTraceFilesAndQueryRecords.ID {
			unitBytes = unit.Bytes
		}
	}
	if receipt == nil || receipt.TraceFilesStated != len(statement.files) || receipt.QueryRecordsStated != len(statement.records) || receipt.StatementBytes != unitBytes || unitBytes <= 0 {
		t.Errorf("%s: the receipt %+v does not count the unit (%d files, %d records, unit account %d bytes)", name, receipt, len(statement.files), len(statement.records), unitBytes)
	}
	if compacted.eval.promptBudget.Units[0].Unit != dynamicUnitTraceFilesAndQueryRecords.ID {
		t.Errorf("%s: the unit account does not list the trace-file unit first, where it stands", name)
	}
	if expanded.eval.promptBudget.Identity != nil {
		t.Errorf("%s: the expanded request's receipt counts identities", name)
	}
	return statement
}

func TestFinalizerRequestStatesEachTraceFileAndQueryRecordOnceWithThePreviewPublishedOrNot(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	ctx := dynamicContextRuleState(t)
	roomy := dispatchFinalizerIdentity(t, ctx, sk, dynamicContextRoomyWindow, true)
	for _, alternative := range []struct {
		name      string
		window    int
		published bool
	}{
		{"preview published", dynamicContextRoomyWindow, true},
		{"preview not published", dynamicContextPressuredWindow(roomy), false},
	} {
		t.Run(alternative.name, func(t *testing.T) {
			expanded, compacted := dispatchExpandedAndCompacted(t, ctx, sk, alternative.window)
			for _, run := range []dynamicContextDispatch{expanded, compacted} {
				if run.sent != 1 || !errors.Is(run.err, errDynamicContextRequestCaptured) {
					t.Fatalf("fixture: the request was not captured: sent=%d err=%v", run.sent, run.err)
				}
				if plan := run.eval.promptBudget.NativeLedgerPlan; plan == nil || plan.InventoryPublished != alternative.published {
					t.Fatalf("fixture: preview published = %+v, want %v", plan, alternative.published)
				}
			}
			statement := assertIdentityRoundTrip(t, alternative.name, expanded, compacted)
			if len(statement.files) != 1 || len(statement.records) == 0 {
				t.Fatalf("the unit must state the capture and its query records: %+v", statement)
			}
			// I6: the request is closed over its messages and its schema in
			// either alternative.
			assertRequestClosed(t, alternative.name, compacted)
			// The not-published form's source objects print no observation
			// id, so each names its query record.
			if !alternative.published && !strings.Contains(compacted.dynamic, `"query_record":"trace_query:publication-`) {
				t.Error("the not-published preview's navigation does not name its query record")
			}
			if compacted.requestSize >= expanded.requestSize {
				t.Errorf("the compacted request is not smaller: %d >= %d", compacted.requestSize, expanded.requestSize)
			}
			// The table is frozen with exactly the stated files registered for
			// answer ingest.
			for file, path := range statement.files {
				if got, ok := ctx.Mutable.AnswerRequestTraceFile(file); !ok || got != path {
					t.Errorf("the stated file %q is not registered for ingest: %q %v", file, got, ok)
				}
			}
			if !ctx.AnswerRequestIdentity.Frozen() {
				t.Error("the identity table is not frozen after the first request")
			}
		})
	}
}

// A materialised attachment's records address the materialised file, not the
// capture: no file name is used for them and the unit states none of them.
func TestFinalizerRequestKeepsTheFullPathOfAMaterialisedAttachment(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/hmosperf_hisys_scalars/capture.data")
	if err != nil {
		t.Fatal(err)
	}
	m, err := traceinput.Prepare(context.Background(), traceinput.Options{InputPath: path, RuntimeAnchor: t.TempDir(), PreviewBytes: 16384})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	bus := &types.BusContext{RepoRoot: dir, WorkDir: dir, Mutable: types.NewMutableState("system events"), AttachedTraceMaterial: m, AttachedHitrace: m.Preview(), AttachedHitraceSource: path}
	result, err := (&tool.TraceQuery{}).Execute(bus, json.RawMessage(`{"source":"attached_trace","view":"event_search","event_types":["hi_sysevent"],"time_start":2.0,"time_end":2.08,"limit":40}`))
	if err != nil || !result.Success {
		t.Fatalf("prepared query: %v %+v", err, result)
	}
	ctx := traceEventInventoryPublicContext([]types.ToolResult{result})
	ctx.Stage, ctx.AgentName = types.StageFinalize, types.AgentFinalizer
	// The dispatch carries the attachment it was given, as production's does.
	ctx.AttachedTraceMaterial, ctx.AttachedHitraceSource = m, path
	if m.SinglePhysicalSource() {
		t.Fatal("fixture: the converted capture must be a materialised attachment")
	}
	var addressed string
	for _, record := range answerDocObservationLedger(ctx).Records {
		if record.SourceRef.Kind == types.ObservationSourceRuntimeArtifact && record.SourceRef.Path != "" {
			addressed = record.SourceRef.Path
		}
	}
	if addressed == "" || addressed == path {
		t.Fatalf("fixture: the records must address the materialised file, not the capture: %q", addressed)
	}
	sk := traceTeachingSkill(t, "answer-document-skill")
	compacted := dispatchFinalizerIdentity(t, ctx, sk, dynamicContextRoomyWindow, false)
	if compacted.sent != 1 {
		t.Fatalf("the request was not captured: %v", compacted.err)
	}
	statement, _ := readIdentityStatement(t, compacted.dynamic)
	for file, stated := range statement.files {
		if stated == addressed || file == filepath.Base(addressed) || file == filepath.Base(path) {
			t.Errorf("the unit names the materialised attachment: %s = %s", file, stated)
		}
	}
	if !strings.Contains(compacted.dynamic, addressed) {
		t.Error("the rows no longer carry the materialised file's full path")
	}
	if _, ok := ctx.Mutable.AnswerRequestTraceFile(filepath.Base(path)); ok {
		t.Error("the attachment's file name is registered for ingest although no row used it")
	}
}

// A request without trace publications has no table: it is today's request,
// byte for byte.
func TestFinalizerRequestWithoutTracePublicationsIsTheSameBytesWithTheIdentityTable(t *testing.T) {
	ctx := finalizerNonTraceRequestState(t)
	sk := traceTeachingSkill(t, "answer-document-skill")
	expanded, compacted := dispatchExpandedAndCompacted(t, ctx, sk, dynamicContextRoomyWindow)
	if expanded.sent != 1 || compacted.sent != 1 {
		t.Fatalf("fixture: both requests must reach the adapter: %d / %d", expanded.sent, compacted.sent)
	}
	e, _ := json.Marshal(struct {
		M []llm.Message
		T []llm.ToolSchema
	}{expanded.messages, expanded.tools})
	c, _ := json.Marshal(struct {
		M []llm.Message
		T []llm.ToolSchema
	}{compacted.messages, compacted.tools})
	if string(e) != string(c) {
		for i := range expanded.messages {
			if expanded.messages[i].Content != compacted.messages[i].Content {
				t.Logf("message %d:\n%s", i, hmc376FirstDifferentLine(expanded.messages[i].Content, compacted.messages[i].Content))
			}
		}
		t.Fatal("a request without trace publications changed with the identity table")
	}
	if ctx.AnswerRequestIdentity != nil || compacted.eval.promptBudget.Identity != nil {
		t.Fatal("a request without trace publications has an identity table")
	}
}

// finalizerNonTraceRequestState is a finalizer state whose evidence is a
// current-source read, with no trace publication.
func finalizerNonTraceRequestState(t *testing.T) *types.AgentContext {
	t.Helper()
	bus := b1695DefinitionBus(t, "en")
	return promptcontext.BuildAgentContext(bus, types.AgentFinalizer, types.StageFinalize)
}

// requestStatementOf is the trace-file unit of a request text, empty when the
// request states none.
func requestStatementOf(t *testing.T, text string) identityStatement {
	t.Helper()
	statement, _ := readIdentityStatement(t, text)
	return statement
}

// resolveStatedSource is a source object of the request as the model reads it
// through the trace-file unit: a stated file name is its path, and a named
// query record supplies the stored result, stored summary and query scope it
// was left to.
func resolveStatedSource(t *testing.T, statement identityStatement, raw json.RawMessage) types.ObservationSourceRef {
	t.Helper()
	var object map[string]any
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatalf("malformed source object %s: %v", raw, err)
	}
	if record, ok := object["query_record"].(string); ok {
		fields := statement.records[record]
		if fields == nil {
			t.Fatalf("a source object names the unstated query record %s", record)
		}
		for key, json := range map[string]string{"payload_ref": "payload_ref", "raw_ref": "raw_ref", "query_scope": "query_scope_id"} {
			if v := fields[key]; v != "" {
				object[json] = v
			}
		}
		delete(object, "query_record")
	}
	for _, key := range []string{"path", "capture_identity_path"} {
		if v, ok := object[key].(string); ok {
			if path, stated := statement.files[v]; stated {
				object[key] = path
			}
		}
	}
	encoded, _ := json.Marshal(object)
	var ref types.ObservationSourceRef
	if err := json.Unmarshal(encoded, &ref); err != nil {
		t.Fatal(err)
	}
	return ref
}

// statedQueryScopeOf is the query scope a row with this observation id reads
// through the trace-file unit, "" when the unit states no record for it.
func statedQueryScopeOf(statement identityStatement, observationID string) string {
	publication, _, _ := strings.Cut(observationID, "#")
	return statement.records[publication]["query_scope"]
}

// I5: every form of one unit declares the same identities. A unit carried in
// its shorter form names the same trace files and query records as its
// expanded form, in their compact spelling, so the one trace-file unit holds
// for whichever form the plan chose.
func TestFinalizerRequestFormsOfOneUnitStateTheSameIdentities(t *testing.T) {
	capture := filepath.Join(t.TempDir(), "device-a", "first.ftrace")
	run := func(window int) ([]FinalizerRequest, *hmc326BudgetCapture, error) {
		ctx := hmc362RosterContext(t)
		// One trace_query publication of the capture the roster's evidence
		// locations name.
		record := types.ObservationRecord{ID: "trace_query:publication-5a5a#root_cause_rank:1", Origin: types.AnswerEvidenceOriginRuntimeArtifact,
			Producer: "trace_query", Subject: "worker-1", Predicate: "root_cause_rank", Value: "9", GroundingPolicy: types.ClaimGroundingHard,
			SourceRef: types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: capture, ToolCallID: "trace_query[0]", PayloadRef: "/blob/result-5a5a.json"}}
		ctx.Mutable.AppendDispatchToolResult(types.ToolResult{ToolName: "trace_query", Success: true, Observations: []types.ObservationRecord{record}})
		contract := ctx.Mutable.TraceFindingContract()
		for i := range contract.Candidates {
			contract.Candidates[i].Decision.EvidenceRefs = []string{capture + ":12"}
		}
		ctx.Mutable.SetTraceFindingContract(contract)
		registry := tool.NewRegistry()
		registry.Register(&tool.EmitAnswerDocument{})
		registry.Register(&tool.EmitAnswerDocumentPatch{})
		adapter := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("stop at the adapter")}, window: window}
		var seen []FinalizerRequest
		agent := NewFinalizerAgent(&Dependencies{LLM: adapter, Tools: registry, MaxIterations: 1,
			AgentSettings:            types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
			FinalizerRequestObserver: func(request FinalizerRequest) { seen = append(seen, request) }})
		_, err := agent.Execute(ctx, traceTeachingSkill(t, "answer-document-skill"))
		return seen, adapter, err
	}
	wide, adapter, err := run(2_000_000)
	if adapter.calls != 1 || !errors.Is(err, adapter.stop) || len(wide) != 1 {
		t.Fatalf("fixture: roomy request: calls=%d err=%v", adapter.calls, err)
	}
	full := llm.EstimateRequestBytes(adapter.messages, adapter.tools)
	tight, adapter, err := run((full - 1500) * 2 / 7)
	if adapter.calls != 1 || !errors.Is(err, adapter.stop) || len(tight) != 1 {
		t.Fatalf("fixture: the shorter form must be sent: calls=%d err=%v", adapter.calls, err)
	}
	statement := requestStatementOf(t, tight[0].DynamicContext)
	if len(statement.files) == 0 {
		t.Fatal("fixture: the request must state a trace file")
	}
	forms := 0
	for _, unit := range tight[0].DynamicUnits {
		if unit.Expanded == "" {
			continue
		}
		forms++
		for name, path := range statement.files {
			if strings.Contains(unit.Text, path) || strings.Contains(unit.Expanded, path) {
				t.Errorf("unit %s: a form writes the stated path %s in full", unit.Unit, path)
			}
			if strings.Contains(unit.Text, name) != strings.Contains(unit.Expanded, name) {
				t.Errorf("unit %s: one form names %s and the other does not", unit.Unit, name)
			}
		}
		for publication := range statement.records {
			if strings.Contains(unit.Text, publication) != strings.Contains(unit.Expanded, publication) {
				t.Errorf("unit %s: one form names the record %s and the other does not", unit.Unit, publication)
			}
		}
	}
	if forms == 0 {
		t.Fatal("fixture: no unit is carried in its shorter form")
	}
}

// assertRequestsByteIdentical requires the expanded and the compacted request
// of one state to be the same bytes, messages and schema.
func assertRequestsByteIdentical(t *testing.T, name string, expanded, compacted dynamicContextDispatch) {
	t.Helper()
	if expanded.sent != 1 || compacted.sent != 1 {
		t.Fatalf("%s: both requests must reach the adapter: %d / %d (%v / %v)", name, expanded.sent, compacted.sent, expanded.err, compacted.err)
	}
	e, _ := json.Marshal(struct {
		M []llm.Message
		T []llm.ToolSchema
	}{expanded.messages, expanded.tools})
	c, _ := json.Marshal(struct {
		M []llm.Message
		T []llm.ToolSchema
	}{compacted.messages, compacted.tools})
	if string(e) != string(c) {
		for i := range expanded.messages {
			if i < len(compacted.messages) && expanded.messages[i].Content != compacted.messages[i].Content {
				t.Logf("%s: message %d:\n%s", name, i, hmc376FirstDifferentLine(expanded.messages[i].Content, compacted.messages[i].Content))
			}
		}
		t.Fatalf("%s: the request changed with the identity table", name)
	}
	if compacted.eval.promptBudget == nil || compacted.eval.promptBudget.Identity != nil || strings.Contains(compacted.dynamic, types.AnswerRequestIdentityStatementHeading) {
		t.Fatalf("%s: a request without trace publications states identities", name)
	}
}

// R-378-4 ruling 12 / design §12: the answer requests of log triage and of
// perf triage carry no trace_query publication, so they are today's bytes
// with the identity table.
func TestFinalizerLogAndPerfTriageRequestsAreTheSameBytesWithTheIdentityTable(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	logState := func() *types.AgentContext {
		bus := emitHMC222Log(t, "panic: runtime error: invalid memory address or nil pointer dereference\n[signal SIGSEGV: segmentation violation code=0x1 addr=0x0 pc=0x401000]\n",
			[]map[string]any{{"type": "runtime error: invalid memory address or nil pointer dereference", "message": "invalid memory address or nil pointer dereference", "frames": []any{}}})
		return promptcontext.BuildAgentContext(bus, types.AgentFinalizer, types.StageFinalize)
	}
	expanded, compacted := dispatchExpandedAndCompacted(t, logState(), sk, dynamicContextRoomyWindow)
	assertRequestsByteIdentical(t, "log triage", expanded, compacted)

	bus := &types.BusContext{Mutable: types.NewMutableState("meta"), AttachedHitrace: "events without verified metadata"}
	if result, err := (&tool.EmitPerfTrace{}).Execute(bus, json.RawMessage(`{"meta":{"source":"hitrace","duration_ms":4321,"app_pid":9876,"signals":["render-miss"]},"frames":[{"frame_no":1,"ts_ms":1,"duration_ms":1}]}`)); err != nil || !result.Success {
		t.Fatalf("fixture: perf triage emit: %v %+v", err, result)
	}
	ctx := traceEventInventoryPublicContext(nil)
	ctx.Stage, ctx.AgentName = types.StageFinalize, types.AgentFinalizer
	ctx.PerfTrace = bus.Mutable.PerfTrace()
	ctx.AnalysisIR.RequestModel.PerfTrace = ctx.PerfTrace
	ctx.Mutable.SetPerfTrace(ctx.PerfTrace)
	expanded, compacted = dispatchExpandedAndCompacted(t, ctx, sk, dynamicContextRoomyWindow)
	assertRequestsByteIdentical(t, "perf triage", expanded, compacted)
}

// The identity table is set by the answer-composition dispatch alone: no
// other code assigns the dispatch's table, so every other stage's request is
// today's bytes by construction (design §12, P6).
func TestAnswerRequestIdentityIsSetOnlyByTheAnswerDispatch(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	assignments := map[string]int{}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		assignments[file] += strings.Count(string(raw), "ctx.AnswerRequestIdentity = ")
	}
	for file, n := range assignments {
		if n > 0 && file != "answer_document_evaluator.go" {
			t.Errorf("%s assigns the answer request's identity table", file)
		}
	}
	if assignments["answer_document_evaluator.go"] != 2 {
		t.Errorf("the answer dispatch resets and sets its table once each, found %d assignments", assignments["answer_document_evaluator.go"])
	}
}

// A query whose only row is its event inventory is named by the preview when
// the preview is published and by the preview's navigation when it is not:
// each closed alternative states the record its own form names, so the unit
// is closed in both (I6), with no other row to state it.
func TestFinalizerRequestStatesTheRecordOnlyThePreviewOrItsNavigationNames(t *testing.T) {
	state := func() *types.AgentContext {
		ctx := dynamicContextRuleState(t)
		artifacts := *ctx.Mutable.TurnAArtifacts()
		results := make([]types.ToolResult, 0, len(artifacts.ToolResults))
		for _, result := range artifacts.ToolResults {
			var kept []types.ObservationRecord
			for _, record := range result.Observations {
				if types.IsValidTraceEventSearchInventoryRecord(record) {
					kept = append(kept, record)
				}
			}
			result.Observations = kept
			results = append(results, result)
		}
		artifacts.ToolResults = results
		ctx.Mutable.SetTurnAArtifacts(artifacts)
		return ctx
	}
	sk := traceTeachingSkill(t, "answer-document-skill")
	roomy := dispatchFinalizerIdentity(t, state(), sk, dynamicContextRoomyWindow, true)
	for _, alternative := range []struct {
		name      string
		window    int
		published bool
	}{
		{"preview published", dynamicContextRoomyWindow, true},
		{"preview not published", dynamicContextPressuredWindow(roomy), false},
	} {
		t.Run(alternative.name, func(t *testing.T) {
			ctx := state()
			expanded, compacted := dispatchExpandedAndCompacted(t, ctx, sk, alternative.window)
			if plan := compacted.eval.promptBudget.NativeLedgerPlan; plan == nil || plan.InventoryPublished != alternative.published {
				t.Fatalf("fixture: preview published = %+v, want %v", plan, alternative.published)
			}
			statement := assertIdentityRoundTrip(t, alternative.name, expanded, compacted)
			if !strings.Contains(compacted.dynamic, `"query_record":"trace_query:publication-`) {
				t.Fatalf("fixture: the inventory's source object must name its record")
			}
			if len(statement.records) == 0 {
				t.Fatal("the record only the preview's form names is not stated")
			}
			assertRequestClosed(t, alternative.name, compacted)
		})
	}
}

// Twenty-one queries of one capture: the coverage row lists the sources of
// six of them, and some queries are named by nothing but their own ledger
// rows. Each such row leaves its stored fields only to the record it names,
// so the record of every query a listed row names is stated, and a row whose
// record were left out would differ from its expanded line. (§391 B3
// re-statement: a query whose listed rows were all repeated publications of
// another query's window tables, now listed once under that query, has no
// listed row, so nothing names it and its record is not stated.)
func TestFinalizerRequestStatesTheRecordOfAQueryOnlyItsLedgerRowsName(t *testing.T) {
	data, err := os.ReadFile("../../eval/cases/trace_query_wakeup_background_demotion.case")
	if err != nil {
		t.Fatal(err)
	}
	_, trace, _ := strings.Cut(string(data), "HTRACE='")
	trace, _, _ = strings.Cut(trace, "\n'\n")
	ctx, results := hmc302MeasurementContextFromQueries(t, trace, []float64{2.005, 2.0075, 2.01, 2.0125, 2.015, 2.0175, 2.02}, 0)
	coverage := types.BuildTraceObservationCoverage(answerDocObservationLedger(ctx))
	if len(results) != 21 || len(coverage.SourceRefValues) >= len(results) {
		t.Fatalf("fixture: 21 queries, more than the coverage row lists: %d queries, %d coverage sources", len(results), len(coverage.SourceRefValues))
	}
	sk := traceTeachingSkill(t, "answer-document-skill")
	expanded, compacted := dispatchExpandedAndCompacted(t, ctx, sk, dynamicContextRoomyWindow)
	statement := assertIdentityRoundTrip(t, "twenty-one queries", expanded, compacted)
	// The queries a listed row names: the publications the compacted rows
	// carry (as an observation id or a query_record reference).
	_, body := readIdentityStatement(t, compacted.dynamic)
	named := map[string]bool{}
	for _, publication := range regexp.MustCompile(`trace_query:publication-[0-9a-f]{64}`).FindAllString(body, -1) {
		named[publication] = true
	}
	twins := types.TraceWindowTableRecordTwinsForAgentContext(ctx)
	unnamed := 0
	for _, result := range results {
		publication, _, _ := strings.Cut(result.Observations[0].ID, "#")
		if named[publication] {
			if statement.records[publication] == nil {
				t.Errorf("the record of a query a listed row names is not stated: %s", publication)
			}
			continue
		}
		unnamed++
		repeated := false
		for _, record := range result.Observations {
			repeated = repeated || twins[record.ID] != ""
		}
		if !repeated {
			t.Errorf("a query no listed row names publishes no repeated window table: %s", publication)
		}
	}
	if len(statement.records) != len(named) || len(named)+unnamed != len(results) || unnamed == 0 {
		t.Errorf("the request states %d records; %d of the %d queries are named by a listed row, %d only repeat another query's tables", len(statement.records), len(named), len(results), unnamed)
	}
}

// identityInventoryState is a finalizer state with n event inventories of one
// capture, each the only row of its query.
func identityInventoryState(t *testing.T, n int) *types.AgentContext {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "scoped-business.trace")
	source := "main-11 (11) [000] .... 1.000000: tracing_mark_write: B|11|jank_event_sync: start_ts=920000000, end_ts=980000000, jank_frames=3, appid=11\n" +
		"main-22 (22) [001] .... 1.081000: tracing_mark_write: B|22|jank_event_sync: start_ts=980000000, end_ts=1080000000, jank_frames=4, appid=22\n" +
		"main-11 (11) [000] .... 1.161000: tracing_mark_write: B|11|jank_event_sync: start_ts=1100000000, end_ts=1160000000, jank_frames=5, appid=11\n" +
		"main-22 (22) [001] .... 1.421000: tracing_mark_write: B|22|jank_event_sync: start_ts=1320000000, end_ts=1420000000, jank_frames=7, appid=22\n"
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	var results []types.ToolResult
	for i := 0; i < n; i++ {
		wire, _ := json.Marshal(map[string]any{"source": "path", "path": path, "view": "event_search", "time_start": "1.000000",
			"time_end": strconv.FormatFloat(1.2+0.04*float64(i), 'f', 6, 64), "limit": 40})
		result, err := (&tool.TraceQuery{}).Execute(&types.BusContext{RepoRoot: dir, WorkDir: dir}, wire)
		if err != nil || !result.Success {
			t.Fatalf("public event_search failed: %v / %s", err, result.Summary)
		}
		results = append(results, result)
	}
	ctx := traceEventInventoryPublicContext(results)
	ctx.Stage, ctx.AgentName = types.StageFinalize, types.AgentFinalizer
	start, end := 1.0, 1.5
	ctx.AnalysisIR.RequestModel.Intent = types.IntentReturnValue
	ctx.AnalysisIR.RequestModel.RuntimeQuestionProfile = &types.RuntimeQuestionProfile{Scope: types.RuntimeQuestionScopeBoundedFactSet,
		FactFamilies: []types.RuntimeQuestionFactFamily{types.RuntimeQuestionFactCountOrDuration, types.RuntimeQuestionFactOccurrenceTime}}
	ctx.AnalysisIR.RequestModel.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow,
		TimeStart: &start, TimeEnd: &end, SourceQuote: "[1,1.5) seconds"}
	return ctx.ShallowClone()
}

// Eight event inventories of one capture, more than the coverage row lists:
// with the preview published, the preview's source objects are what names
// the records of the queries the coverage row leaves out, so the published
// alternative states them; without it, the navigation and the ledger rows
// name them. Either way every query's record is stated and every row expands
// to its line.
func TestFinalizerRequestStatesTheRecordsOfMoreInventoriesThanTheCoverageRowLists(t *testing.T) {
	const queries = 8
	sk := traceTeachingSkill(t, "answer-document-skill")
	roomy := dispatchFinalizerIdentity(t, identityInventoryState(t, queries), sk, dynamicContextRoomyWindow, true)
	if roomy.sent != 1 {
		t.Fatalf("fixture: the roomy request was not captured: %v", roomy.err)
	}
	for _, alternative := range []struct {
		name      string
		window    int
		published bool
	}{
		{"preview published", dynamicContextRoomyWindow, true},
		{"preview not published", dynamicContextPressuredWindow(roomy), false},
	} {
		t.Run(alternative.name, func(t *testing.T) {
			ctx := identityInventoryState(t, queries)
			if coverage := types.BuildTraceObservationCoverage(answerDocObservationLedger(ctx)); len(coverage.SourceRefValues) >= queries {
				t.Fatalf("fixture: the coverage row lists %d sources of %d queries", len(coverage.SourceRefValues), queries)
			}
			expanded, compacted := dispatchExpandedAndCompacted(t, ctx, sk, alternative.window)
			if plan := compacted.eval.promptBudget.NativeLedgerPlan; plan == nil || plan.InventoryPublished != alternative.published {
				t.Fatalf("fixture: preview published = %+v, want %v", plan, alternative.published)
			}
			if statement := assertIdentityRoundTrip(t, alternative.name, expanded, compacted); len(statement.records) != queries {
				t.Errorf("the request states %d of the %d queries' records", len(statement.records), queries)
			}
		})
	}
}

// The identity table is the answer dispatch's: the same evaluator run at any
// other stage carries none, so its request keeps every full path and locator
// even with trace publications in its state.
func TestAnswerRequestIdentityTableIsNilOutsideTheAnswerStage(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	for _, stage := range []types.PipelineStage{types.StageExplore, types.StagePerfTriage, types.StageLogTriage} {
		ctx := dynamicContextRuleState(t)
		ctx.Stage = stage
		expanded := dispatchFinalizerIdentity(t, ctx, sk, dynamicContextRoomyWindow, true)
		withTable := dispatchFinalizerIdentity(t, ctx, sk, dynamicContextRoomyWindow, false)
		if ctx.AnswerRequestIdentity != nil {
			t.Errorf("%s: the dispatch left an identity table on the context", stage)
		}
		if withTable.sent != 1 || strings.Contains(withTable.dynamic, types.AnswerRequestIdentityStatementHeading) || withTable.dynamic != expanded.dynamic {
			t.Errorf("%s: a dispatch outside the answer stage states or compacts identities (sent %d)", stage, withTable.sent)
		}
	}
	// The same state at the answer stage does state them.
	ctx := dynamicContextRuleState(t)
	if run := dispatchFinalizerIdentity(t, ctx, sk, dynamicContextRoomyWindow, false); !strings.Contains(run.dynamic, types.AnswerRequestIdentityStatementHeading) {
		t.Fatal("fixture: the answer stage's request states no identity")
	}
}

// The coverage row names each query it lists by its record and its trace file
// by its file name: no stated path and no stored field of a stated record is
// left on it.
func TestFinalizerRequestNamesTheCoverageRowSourcesByTraceFileAndRecord(t *testing.T) {
	sk := traceTeachingSkill(t, "answer-document-skill")
	ctx := dynamicContextRuleState(t)
	expanded, compacted := dispatchExpandedAndCompacted(t, ctx, sk, dynamicContextRoomyWindow)
	statement := assertIdentityRoundTrip(t, "coverage row", expanded, compacted)
	coverageLine := func(dynamic string) string {
		for _, line := range strings.Split(dynamic, "\n") {
			if strings.HasPrefix(line, "- trace_query_calls=") && strings.Contains(line, "; sources=`") {
				return line
			}
		}
		return ""
	}
	e, c := coverageLine(expanded.dynamic), coverageLine(compacted.dynamic)
	if e == "" || c == "" || !strings.Contains(e, "payload_ref=") {
		t.Fatalf("fixture: the coverage row with its sources is missing or carries no stored field:\n  expanded:  %.300s\n  compacted: %.300s", e, c)
	}
	_, listed, _ := strings.Cut(c, "; sources=`")
	sources := len(strings.Split(listed, "`, `"))
	if listed == "" || strings.Count(c, "query_record=") != sources {
		t.Errorf("each coverage source must name its record: %d sources, %d query_record fields: %.600s", sources, strings.Count(c, "query_record="), c)
	}
	for name, path := range statement.files {
		if strings.Contains(c, path) || !strings.Contains(c, "path="+name) {
			t.Errorf("the coverage row does not name %s by its file name: %.600s", path, c)
		}
	}
	for publication, fields := range statement.records {
		for _, key := range []string{"payload_ref", "raw_ref", "query_scope"} {
			if v := fields[key]; v != "" && strings.Contains(c, v) {
				t.Errorf("the coverage row repeats the %s of %s", key, publication)
			}
		}
	}
}
