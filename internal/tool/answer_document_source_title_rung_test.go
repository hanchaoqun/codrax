package tool

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/toolparam"
	"github.com/hanchaoqun/codrax/internal/types"
)

// HMC §378 RE-B1, R-378-7a: the source-owned title rule of the answer schema
// is written once per typed subset instead of once per selector. These tests
// compare the schema the product builds with today's per-selector form on the
// public entries (the tools' ParametersFor, EmitAnswerDocument.Execute,
// EmitAnswerDocumentPatch.Execute and the recovered-blocks path), on
// contracts mixing source-owned plain choices, un-owned plain choices and one
// owned plus one un-owned event inventory, all published by real trace_query
// calls. Today's form is rebuilt by sourceTitleBranchesBeforeTheRung, the
// per-selector code of f558c681e copied verbatim, so the comparison does not
// depend on the product function it judges.

// sourceTitleBranchesBeforeTheRung is the title rule as f558c681e wrote it
// (internal/tool/answer_document_source_title.go), one if/then per choice
// whose current source owns the heading.
func sourceTitleBranchesBeforeTheRung(choices []types.RuntimeMeasurementTable) []map[string]any {
	return sourceTitleBranchesBeforeTheRungOwnedBy(choices, func(table types.RuntimeMeasurementTable) bool {
		_, _, ok := table.NativeSourcePresentation("")
		return ok
	})
}

// sourceTitleBranchesBeforeTheRungOwnedBy is the same copy with the ownership
// test, which f558c681e wrote inline as NativeSourcePresentation, given as
// owned: the boundary test of the form choice needs universes no publication
// produces.
func sourceTitleBranchesBeforeTheRungOwnedBy(choices []types.RuntimeMeasurementTable, owned func(types.RuntimeMeasurementTable) bool) []map[string]any {
	var conditions []map[string]any
	for _, table := range choices {
		if !owned(table) {
			continue
		}
		selector := map[string]any{
			"required": []string{"observation_id", "view"},
			"properties": map[string]any{
				"observation_id": map[string]any{"const": table.ObservationID},
				"view":           map[string]any{"const": string(table.View)},
			},
		}
		conditions = append(conditions, map[string]any{
			"if": map[string]any{"required": []string{"runtime_measurement"},
				"properties": map[string]any{"runtime_measurement": selector}},
			"then": map[string]any{"properties": map[string]any{"title": map[string]any{"maxLength": 0}}},
		})
	}
	return conditions
}

const sourceTitleThenBody = `{"properties":{"title":{"maxLength":0}}}`

func sourceTitleDecode(t *testing.T, raw []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return v
}

func sourceTitleMarshal(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// sourceTitleSpan is where a built schema holds the title rule: the allOf of
// one block item, from index for count entries.
type sourceTitleSpan struct {
	Item     string
	Index    int
	Count    int
	Branches []any
	AllOf    []any
}

// sourceTitleRuleSpans finds every block item allOf holding an entry whose
// then-body is the title rule. The entries must be contiguous.
func sourceTitleRuleSpans(t *testing.T, root any) []sourceTitleSpan {
	t.Helper()
	var spans []sourceTitleSpan
	var walk func(node any, path string)
	walk = func(node any, path string) {
		switch n := node.(type) {
		case map[string]any:
			if all, ok := n["allOf"].([]any); ok {
				first, count := -1, 0
				for i, entry := range all {
					m, _ := entry.(map[string]any)
					if m == nil || m["then"] == nil || string(sourceTitleMarshal(t, m["then"])) != sourceTitleThenBody {
						continue
					}
					if first < 0 {
						first = i
					} else if i != first+count {
						t.Fatalf("%s: title branches are not contiguous (%d after %d..%d)", path, i, first, first+count-1)
					}
					count++
				}
				if first >= 0 {
					spans = append(spans, sourceTitleSpan{Item: path, Index: first, Count: count, Branches: append([]any(nil), all[first:first+count]...), AllOf: all})
				}
			}
			for _, k := range referenceSortedKeys(n) {
				if k == "$defs" {
					continue
				}
				walk(n[k], path+"/"+k)
			}
		case []any:
			for i, child := range n {
				walk(child, fmt.Sprintf("%s/%d", path, i))
			}
		}
	}
	walk(root, "")
	return spans
}

// sourceTitleTodayForm rebuilds today's schema from a built one: the title
// rule of every block item is replaced by today's per-selector branches. The
// built schema must re-encode to its own bytes, so nothing outside the
// replaced entries can differ.
func sourceTitleTodayForm(t *testing.T, built json.RawMessage, choices []types.RuntimeMeasurementTable) (json.RawMessage, []sourceTitleSpan) {
	t.Helper()
	root := sourceTitleDecode(t, built)
	if !bytes.Equal(sourceTitleMarshal(t, root), built) {
		t.Fatal("the built schema does not re-encode to its own bytes; the rebuild of today's form could move other bytes")
	}
	today := sourceTitleDecode(t, sourceTitleMarshal(t, sourceTitleBranchesBeforeTheRung(choices)))
	todayBranches, _ := today.([]any)
	spans := sourceTitleRuleSpans(t, root)
	if len(todayBranches) == 0 && len(spans) > 0 {
		t.Fatalf("no choice is source-owned, yet the schema holds a title rule at %s", spans[0].Item)
	}
	for _, span := range spans {
		replaced := append(append(append([]any(nil), span.AllOf[:span.Index]...), todayBranches...), span.AllOf[span.Index+span.Count:]...)
		sourceTitleSetAllOf(t, root, span.Item, replaced)
	}
	return sourceTitleMarshal(t, root), spans
}

func sourceTitleSetAllOf(t *testing.T, root any, path string, allOf []any) {
	t.Helper()
	node := root
	for _, token := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if token == "" {
			continue
		}
		switch n := node.(type) {
		case map[string]any:
			node = n[token]
		case []any:
			var i int
			fmt.Sscanf(token, "%d", &i)
			node = n[i]
		}
	}
	node.(map[string]any)["allOf"] = allOf
}

// sourceTitleNoBoolean fails when a boolean schema or boolean keyword value
// stands anywhere in the title branch (R-378-7a 2: positive forms only).
func sourceTitleNoBoolean(t *testing.T, label string, branch any) {
	t.Helper()
	var walk func(any, string)
	walk = func(node any, path string) {
		switch n := node.(type) {
		case bool:
			t.Errorf("%s: the title branch holds the boolean %t at %s", label, n, path)
		case map[string]any:
			for _, k := range referenceSortedKeys(n) {
				walk(n[k], path+"/"+k)
			}
		case []any:
			for i, child := range n {
				walk(child, fmt.Sprintf("%s/%d", path, i))
			}
		}
	}
	walk(branch, "")
}

// sourceTitleNoEmptyEnum fails on an enum without members anywhere in the
// branch: toolparam ignores "enum": [] while the standard rejects everything,
// so an empty enum would split the two validators silently.
func sourceTitleNoEmptyEnum(t *testing.T, label string, branch any) {
	t.Helper()
	var walk func(any)
	walk = func(node any) {
		switch n := node.(type) {
		case map[string]any:
			if enum, ok := n["enum"].([]any); ok && len(enum) == 0 {
				t.Errorf("%s: the title branch holds an empty enum", label)
			}
			for _, child := range n {
				walk(child)
			}
		case []any:
			for _, child := range n {
				walk(child)
			}
		}
	}
	walk(branch)
}

// sourceTitleForm names the structure of a title branch's condition.
func sourceTitleForm(t *testing.T, span sourceTitleSpan) string {
	t.Helper()
	if span.Count > 1 {
		return "per_selector"
	}
	cond, _ := span.Branches[0].(map[string]any)["if"].(map[string]any)
	if string(sourceTitleMarshal(t, cond)) == `{"required":["runtime_measurement"]}` {
		return "presence"
	}
	props, _ := cond["properties"].(map[string]any)
	rm, _ := props["runtime_measurement"].(map[string]any)
	if id := sourceTitleMap(sourceTitleMap(rm["properties"])["observation_id"]); id["const"] != nil {
		// today's form with a single source-owned choice
		return "per_selector"
	}
	switch {
	case rm == nil:
		return "unknown"
	case rm["enum"] != nil && len(rm) == 1:
		return "plain_enum"
	case rm["if"] != nil && rm["else"] != nil && rm["then"] == nil:
		return "selection_all_owned"
	case rm["if"] != nil && rm["else"] != nil && rm["then"] != nil:
		return "selection_partly_owned"
	case rm["required"] != nil && rm["if"] == nil:
		return "selection_only"
	}
	return "unknown"
}

// --- contracts published by real trace_query calls ----------------------

// sourceTitleRungPublications are the four publications the mixed contracts
// are made of. Source-owned ones are queried through the run's trace input
// preparer, which records the source generation their headings bind to; the
// un-owned ones through a context without it, as an unprepared source is.
var sourceTitleRungPublications = []string{"owned_measurements", "owned_events", "unowned_events", "unowned_io"}

const sourceTitleRungIOTrace = "first-11 (11) [000] .... 1.000000: block_rq_issue: 8,0 R 4096 () 8 + 8 [first]\n" +
	"second-22 (22) [001] .... 1.002000: block_rq_issue: 8,0 R 4096 () 16 + 8 [second]\n" +
	"irq-2 (2) [000] .... 1.004000: block_rq_complete: 8,0 R () 8 + 8 [0]\n" +
	"irq-2 (2) [001] .... 1.005000: block_rq_complete: 8,0 R () 16 + 8 [0]\n"

// sourceTitleRungBus publishes the named publications into one run and
// returns its context; the turn artifacts hold exactly those results.
func sourceTitleRungBus(t *testing.T, names ...string) *types.BusContext {
	t.Helper()
	bus, _, _ := hmc17NamedPathContext(t)
	write := func(name string, body []byte) string {
		path := filepath.Join(bus.RepoRoot, name)
		if err := os.WriteFile(path, body, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	fixture := func(name, rel string) string {
		body, err := os.ReadFile("../../eval/fixtures/" + rel)
		if err != nil {
			t.Fatal(err)
		}
		return write(name, body)
	}
	start, end := 1.0, 2.0
	rm := nativeFactDisplayRequest(types.RequestedAnswerDimensionObservedValue)
	rm.DiagramHint = &types.DiagramHint{Kind: types.DiagramFlow}
	rm.RuntimeArtifactScopeProfile = &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, TimeStart: &start, TimeEnd: &end, SourceQuote: "1 to 2 seconds"}
	bus.AnalysisIR = &types.AnalysisIR{RequestModel: rm, AnswerContract: types.AnswerContract{Language: "zh"}}
	bus.Mutable.SetRequestModel(rm)
	unprepared := func() *types.BusContext {
		mu := types.NewMutableState("inspect selected capture")
		mu.SetRequestModel(rm)
		return &types.BusContext{RepoRoot: bus.RepoRoot, WorkDir: bus.RepoRoot, Mutable: mu, AnalysisIR: bus.AnalysisIR}
	}
	var results []types.ToolResult
	for _, name := range names {
		var result types.ToolResult
		switch name {
		case "owned_measurements":
			result = hmc17NamedQuery(t, bus, map[string]any{"source": "path", "path": fixture("current.data", "hmosperf_dual_capture_metadata/current.data"), "view": "measurements", "time_start": 1, "time_end": 2})
		case "owned_events":
			result = hmc17NamedQuery(t, bus, map[string]any{"source": "path", "path": fixture("events.data", "hmosperf_dual_measurements/current.data"), "view": "event_search", "event_types": []string{"measure_interval"}})
		case "unowned_events":
			body, err := os.ReadFile(filepath.Join(eventSearchInventoryPublicContext(t).RepoRoot, "events.systrace"))
			if err != nil {
				t.Fatal(err)
			}
			result = hmc17NamedQuery(t, unprepared(), map[string]any{"source": "path", "path": write("events.systrace", body), "view": "event_search"})
		case "unowned_io":
			result = hmc17NamedQuery(t, unprepared(), map[string]any{"source": "path", "path": write("io.systrace", []byte(sourceTitleRungIOTrace)), "view": "window_stats", "time_start": 1, "time_end": 2})
		default:
			t.Fatalf("no publication %q", name)
		}
		if !result.Success {
			t.Fatalf("%s: %s", name, result.Summary)
		}
		results = append(results, result)
	}
	bus.Mutable.SetTurnAArtifacts(types.TurnAArtifacts{ToolResults: results})
	return bus
}

func sourceTitleAgentContext(bus *types.BusContext) *types.AgentContext {
	return &types.AgentContext{RepoRoot: bus.RepoRoot, WorkDir: bus.WorkDir, Language: "zh", AgentName: types.AgentFinalizer,
		Stage: types.StageFinalize, Mutable: bus.Mutable, AnalysisIR: bus.AnalysisIR}
}

// sourceTitleOwnership is the typed partition of a contract the title rule
// reads: which plain choices and which event inventories are source-owned.
type sourceTitleOwnership struct {
	Choices, OwnedPlain, Events, OwnedEvents int
}

func sourceTitleOwnershipOf(view *types.AnswerSemanticView) sourceTitleOwnership {
	var o sourceTitleOwnership
	for _, table := range view.RuntimeMeasurementContract.Choices() {
		_, _, owned := table.NativeSourcePresentation("")
		o.Choices++
		if owned {
			o.OwnedPlain++
		}
		if table.EventData != nil {
			o.Events++
			if owned {
				o.OwnedEvents++
			}
		}
	}
	return o
}

// --- generated instances ---------------------------------------------------

// sourceTitleUniverse is what the generator reads back from today's schema:
// the admitted selectors and the block vocabulary.
type sourceTitleUniverse struct {
	Pairs        []map[string]any
	SelectionIDs []string
	RowIDs       map[string][]string
	FieldKeys    map[string][]string
	Kinds        []string
	Calibers     []string
	Roles        []string
}

func sourceTitleMap(v any) map[string]any { m, _ := v.(map[string]any); return m }

func sourceTitleStrings(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func sourceTitleUniverseOf(t *testing.T, full json.RawMessage) sourceTitleUniverse {
	t.Helper()
	root := sourceTitleMap(sourceTitleDecode(t, full))
	item := sourceTitleMap(sourceTitleMap(sourceTitleMap(root["properties"])["blocks"])["items"])
	props := sourceTitleMap(item["properties"])
	u := sourceTitleUniverse{RowIDs: map[string][]string{}, FieldKeys: map[string][]string{},
		Kinds: sourceTitleStrings(sourceTitleMap(props["kind"])["enum"]), Calibers: sourceTitleStrings(sourceTitleMap(props["trace_causal_claim_caliber"])["enum"]),
		Roles: sourceTitleStrings(sourceTitleMap(props["surface_role"])["enum"])}
	rm := sourceTitleMap(props["runtime_measurement"])
	base := rm
	if e := sourceTitleMap(rm["else"]); e != nil {
		base = e
	}
	list, _ := base["enum"].([]any)
	for _, pair := range list {
		u.Pairs = append(u.Pairs, sourceTitleMap(pair))
	}
	if then := sourceTitleMap(rm["then"]); then != nil {
		u.SelectionIDs = sourceTitleStrings(sourceTitleMap(sourceTitleMap(then["properties"])["observation_id"])["enum"])
		branches, _ := then["allOf"].([]any)
		for _, branch := range branches {
			b := sourceTitleMap(branch)
			id, _ := sourceTitleMap(sourceTitleMap(sourceTitleMap(b["if"])["properties"])["observation_id"])["const"].(string)
			selection := sourceTitleMap(sourceTitleMap(sourceTitleMap(b["then"])["properties"])["event_selection"])
			sp := sourceTitleMap(selection["properties"])
			u.RowIDs[id] = sourceTitleStrings(sourceTitleMap(sourceTitleMap(sp["row_ids"])["items"])["enum"])
			u.FieldKeys[id] = sourceTitleStrings(sourceTitleMap(sourceTitleMap(sp["field_keys"])["items"])["enum"])
		}
	}
	return u
}

var sourceTitleAbsent = &struct{}{}

func (u sourceTitleUniverse) selection(r *rand.Rand, id string) map[string]any {
	s := map[string]any{}
	rows, fields := u.RowIDs[id], u.FieldKeys[id]
	switch r.Intn(7) {
	case 1:
		if len(rows) > 0 {
			s["row_ids"] = []any{rows[r.Intn(len(rows))]}
		}
	case 2:
		if len(fields) > 0 {
			s["field_keys"] = []any{fields[r.Intn(len(fields))]}
		}
	case 3:
		if len(fields) > 0 {
			s["group_by"] = []any{fields[r.Intn(len(fields))]}
		}
	case 4:
		s["row_ids"] = []any{"event-not-published"}
	case 5:
		s["unknown_selection_field"] = true
	case 6:
		s["row_ids"] = []any{}
	}
	return s
}

// selector draws one runtime_measurement value and names its class: listed,
// unlisted, extra or missing fields, wrong types, event selections valid and
// not, or absent.
func (u sourceTitleUniverse) selector(r *rand.Rand) (any, string) {
	pick := func() map[string]any {
		c := u.Pairs[r.Intn(len(u.Pairs))]
		return map[string]any{"observation_id": c["observation_id"], "view": c["view"]}
	}
	views := []string{"summary", "members", "distribution", "timeline", "changes", "bogus"}
	x := r.Intn(100)
	switch {
	case len(u.Pairs) > 0 && x < 30:
		return pick(), "listed"
	case len(u.SelectionIDs) > 0 && x < 42:
		id := u.SelectionIDs[r.Intn(len(u.SelectionIDs))]
		value := map[string]any{"observation_id": id, "view": "members", "event_selection": u.selection(r, id)}
		switch r.Intn(8) {
		case 1:
			value["view"] = "summary"
			return value, "event_selection_other_view"
		case 2:
			delete(value, "view")
			return value, "event_selection_without_view"
		case 3:
			value["event_selection"] = nil
			return value, "event_selection_null"
		case 4:
			value["unknown_selector_field"] = 1
			return value, "event_selection_extra_field"
		}
		return value, "event_selection"
	case len(u.Pairs) > 0 && x < 48:
		s := pick()
		s["view"] = views[r.Intn(len(views))]
		return s, "listed_id_other_view"
	case len(u.Pairs) > 0 && x < 54:
		s := pick()
		id, _ := s["observation_id"].(string)
		switch r.Intn(3) {
		case 0:
			s["observation_id"] = id + ".not-current"
		case 1:
			s["observation_id"] = id[:len(id)/2]
		default:
			s["observation_id"] = "trace_query:publication-0000000000000000#thread_timeline_observation"
		}
		return s, "unlisted_id"
	case len(u.Pairs) > 0 && x < 59:
		s := pick()
		s["unknown_selector_field"] = 1
		return s, "extra_field"
	case len(u.Pairs) > 0 && x < 64:
		s := pick()
		s["event_selection"] = u.selection(r, "")
		return s, "event_selection_on_listed"
	case len(u.Pairs) > 0 && x < 69:
		s := pick()
		switch r.Intn(3) {
		case 0:
			delete(s, "view")
		case 1:
			delete(s, "observation_id")
		default:
			s = map[string]any{}
		}
		return s, "missing_field"
	case x < 76:
		switch r.Intn(7) {
		case 0:
			return "trace_query:publication-x#y", "wrong_type"
		case 1:
			return []any{}, "wrong_type"
		case 2:
			return nil, "wrong_type"
		case 3:
			return true, "wrong_type"
		case 4:
			return json.Number("3"), "wrong_type"
		case 5:
			if len(u.Pairs) > 0 {
				s := pick()
				s["observation_id"] = json.Number("5")
				return s, "wrong_type"
			}
		default:
			if len(u.Pairs) > 0 {
				s := pick()
				s["view"] = nil
				return s, "wrong_type"
			}
		}
		return nil, "wrong_type"
	}
	return sourceTitleAbsent, "absent"
}

func (u sourceTitleUniverse) block(r *rand.Rand, index int) (map[string]any, string) {
	kinds := append([]string{"table", "table", "summary", "diagram", "bogus_kind"}, u.Kinds...)
	b := map[string]any{"id": fmt.Sprintf("b%d", index), "kind": kinds[r.Intn(len(kinds))]}
	selector, class := u.selector(r)
	if selector != sourceTitleAbsent {
		b["runtime_measurement"] = selector
	}
	titles := []any{sourceTitleAbsent, sourceTitleAbsent, "", "", " ", "x", "​", "另一份采集：baseline.data", json.Number("5"), nil, []any{}, map[string]any{}}
	if title := titles[r.Intn(len(titles))]; title != sourceTitleAbsent {
		b["title"] = title
	}
	if r.Intn(4) == 0 {
		b["text"] = []string{"", "x", "Only source-bound observed facts are reported."}[r.Intn(3)]
	}
	if r.Intn(6) == 0 {
		b["items"] = []any{[]any{}, []any{map[string]any{"text": "row"}}}[r.Intn(2)]
	}
	if r.Intn(8) == 0 {
		b["columns"] = []any{[]any{}, []any{"a"}}[r.Intn(2)]
	}
	if r.Intn(8) == 0 {
		b["claim_uses"] = []any{}
	}
	if len(u.Calibers) > 0 && r.Intn(6) == 0 {
		b["trace_causal_claim_caliber"] = u.Calibers[r.Intn(len(u.Calibers))]
	}
	if len(u.Roles) > 0 && r.Intn(6) == 0 {
		b["surface_role"] = u.Roles[r.Intn(len(u.Roles))]
	}
	if r.Intn(25) == 0 {
		b["unknown_block_field"] = 1
	}
	if r.Intn(16) == 0 && selector != sourceTitleAbsent {
		// A selector in a nested position: inside an item, not on the block.
		// The blocks[].items[] schema is open (no additionalProperties), so
		// both forms accept it there whatever its title; neither form's
		// condition reads items[]. The executor's quarantine strips it.
		delete(b, "runtime_measurement")
		b["items"] = []any{map[string]any{"text": "row", "runtime_measurement": selector}}
		class = "nested_in_item"
	}
	return b, class
}

// --- judging ----------------------------------------------------------------

// sourceTitleJudge holds the two forms of one tool schema under both
// validators: toolparam on the canonical tree (what Go validates) and the
// reference evaluator on the canonical tree and on the wire form.
type sourceTitleJudge struct {
	Today, Rung         json.RawMessage
	TodayWire, RungWire json.RawMessage
	ref                 [4]*referenceSchemaEvaluator
	at                  map[string][2]json.RawMessage
}

// schemasAt returns today's and the rung's canonical subschema at a pointer.
func (j *sourceTitleJudge) schemasAt(t *testing.T, pointer string) (json.RawMessage, json.RawMessage) {
	t.Helper()
	if j.at == nil {
		j.at = map[string][2]json.RawMessage{}
	}
	pair, ok := j.at[pointer]
	if !ok {
		pair = [2]json.RawMessage{sourceTitleAt(t, j.Today, pointer), sourceTitleAt(t, j.Rung, pointer)}
		j.at[pointer] = pair
	}
	return pair[0], pair[1]
}

func newSourceTitleJudge(t *testing.T, tool string, today, rung json.RawMessage) *sourceTitleJudge {
	t.Helper()
	j := &sourceTitleJudge{Today: today, Rung: rung}
	wire := llm.CompactToolSchemas([]llm.ToolSchema{{Name: tool, Parameters: today}, {Name: tool, Parameters: rung}})
	j.TodayWire, j.RungWire = wire[0].Parameters, wire[1].Parameters
	for i, raw := range []json.RawMessage{j.Today, j.Rung, j.TodayWire, j.RungWire} {
		ref, err := newReferenceSchemaEvaluator(raw)
		if err != nil {
			t.Fatalf("%s: the reference evaluator refuses form %d: %v", tool, i, err)
		}
		j.ref[i] = ref
	}
	return j
}

func sourceTitleAt(t *testing.T, raw json.RawMessage, pointer string) json.RawMessage {
	t.Helper()
	if pointer == "" {
		return raw
	}
	node := sourceTitleDecode(t, raw)
	for _, token := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		node = sourceTitleMap(node)[token]
	}
	return sourceTitleMarshal(t, node)
}

type sourceTitleTally struct {
	Instances       int
	Classes         map[string]int
	Mismatches      []string
	MessageCompared int
	MessageReran    int
	Accepted        map[string]int
}

func newSourceTitleTally() *sourceTitleTally {
	return &sourceTitleTally{Classes: map[string]int{}, Accepted: map[string]int{}}
}

func sourceTitleMessage(raw, schema json.RawMessage) (bool, string) {
	if err := toolparam.Validate(raw, schema); err != nil {
		return false, err.Error()
	}
	return true, ""
}

// judge compares one instance at one level. toolparam reports the first
// violation and visits object members in Go map order, so an instance with
// several violations has a set of possible messages: unequal single-run
// messages are compared as sets over repeated runs before a difference is
// called.
func (j *sourceTitleJudge) judge(t *testing.T, tally *sourceTitleTally, level, pointer, class string, instance any, messages bool) {
	t.Helper()
	raw := sourceTitleMarshal(t, instance)
	today, rung := j.schemasAt(t, pointer)
	tpToday, msgToday := sourceTitleMessage(raw, today)
	tpRung, msgRung := sourceTitleMessage(raw, rung)
	var verdict [4]bool
	for i, ref := range j.ref {
		ok, err := ref.Validate(pointer, raw)
		if err != nil {
			t.Fatalf("%s: reference evaluator: %v", level, err)
		}
		verdict[i] = ok
	}
	tally.Instances++
	tally.Classes[level+":"+class]++
	if tpToday {
		tally.Accepted[level+":toolparam"]++
	}
	if verdict[0] {
		tally.Accepted[level+":reference"]++
	}
	bad := func(what string) {
		if len(tally.Mismatches) < 12 {
			tally.Mismatches = append(tally.Mismatches, fmt.Sprintf("%s %s class=%s %s", level, what, class, raw))
		} else {
			tally.Mismatches = append(tally.Mismatches, "")
		}
	}
	if tpToday != tpRung {
		bad(fmt.Sprintf("toolparam today=%t rung=%t", tpToday, tpRung))
	}
	if verdict[0] != verdict[1] {
		bad(fmt.Sprintf("reference today=%t rung=%t", verdict[0], verdict[1]))
	}
	if verdict[2] != verdict[0] || verdict[3] != verdict[1] {
		bad(fmt.Sprintf("wire differs from canonical: today %t/%t rung %t/%t", verdict[0], verdict[2], verdict[1], verdict[3]))
	}
	if tpToday || tpRung || !messages {
		return
	}
	tally.MessageCompared++
	if msgToday == msgRung {
		return
	}
	if len(tally.Mismatches) > 0 {
		// The comparison has already failed. A message set takes up to 4,000
		// re-runs and cannot change that, so a wrong schema fails in seconds
		// instead of running out the test's time.
		return
	}
	tally.MessageReran++
	todaySet, rungSet := map[string]bool{msgToday: true}, map[string]bool{msgRung: true}
	same := func() bool {
		if len(todaySet) != len(rungSet) {
			return false
		}
		for m := range todaySet {
			if !rungSet[m] {
				return false
			}
		}
		return true
	}
	for k := 0; k < 4000 && (k < 64 || !same()); k++ {
		_, a := sourceTitleMessage(raw, today)
		_, b := sourceTitleMessage(raw, rung)
		todaySet[a], rungSet[b] = true, true
	}
	if !same() {
		bad(fmt.Sprintf("toolparam messages today=%v rung=%v", referenceSortedKeys(todaySet), referenceSortedKeys(rungSet)))
	}
}

// judgeToolparam compares toolparam alone (verdict and message set) on the
// judge's canonical schemas, for a level the reference evaluator has no
// separate wire form of.
func (j *sourceTitleJudge) judgeToolparam(t *testing.T, tally *sourceTitleTally, level, class string, instance any) {
	t.Helper()
	raw := sourceTitleMarshal(t, instance)
	tpToday, msgToday := sourceTitleMessage(raw, j.Today)
	tpRung, msgRung := sourceTitleMessage(raw, j.Rung)
	tally.Instances++
	tally.Classes[level+":"+class]++
	if tpToday != tpRung {
		tally.Mismatches = append(tally.Mismatches, fmt.Sprintf("%s toolparam today=%t rung=%t %s", level, tpToday, tpRung, raw))
		return
	}
	if tpToday || msgToday == msgRung || len(tally.Mismatches) > 0 {
		return
	}
	todaySet, rungSet := map[string]bool{msgToday: true}, map[string]bool{msgRung: true}
	for k := 0; k < 4000 && (k < 64 || fmt.Sprint(referenceSortedKeys(todaySet)) != fmt.Sprint(referenceSortedKeys(rungSet))); k++ {
		_, a := sourceTitleMessage(raw, j.Today)
		_, b := sourceTitleMessage(raw, j.Rung)
		todaySet[a], rungSet[b] = true, true
	}
	if fmt.Sprint(referenceSortedKeys(todaySet)) != fmt.Sprint(referenceSortedKeys(rungSet)) {
		tally.Mismatches = append(tally.Mismatches, fmt.Sprintf("%s toolparam messages today=%v rung=%v %s", level, referenceSortedKeys(todaySet), referenceSortedKeys(rungSet), raw))
	}
}

func (tally *sourceTitleTally) report(t *testing.T, label string) {
	t.Helper()
	if len(tally.Mismatches) > 0 {
		var shown []string
		for _, m := range tally.Mismatches {
			if m != "" {
				shown = append(shown, m)
			}
		}
		t.Errorf("%s: %d of %d instances judged differently by today's form and the rung:\n%s", label, len(tally.Mismatches), tally.Instances, strings.Join(shown, "\n"))
	}
	t.Logf("%s: %d instances, accepted %v, message sets compared %d (re-run %d), classes %d", label, tally.Instances, tally.Accepted, tally.MessageCompared, tally.MessageReran, len(tally.Classes))
}

// sourceTitleCompare generates instances for both answer tools and judges
// each under today's form and the rung: every generated block against the
// block item of both tools, verdicts and toolparam message sets, and the
// documents they make up, verdicts. A document's first violation is the
// first failing member in toolparam's visiting order, which both forms share;
// for blocks[] and replace_blocks/add_blocks it is the message of the first
// failing block, so equal message sets of every block give equal message
// sets of the document.
func sourceTitleCompare(t *testing.T, label string, full, patch *sourceTitleJudge, n int, seed int64) *sourceTitleTally {
	t.Helper()
	u := sourceTitleUniverseOf(t, full.Today)
	r := rand.New(rand.NewSource(seed))
	tally := newSourceTitleTally()
	lead := map[string]any{"id": "lead", "kind": "summary", "text": "Only source-bound observed facts are reported."}
	patchItem := "/properties/replace_blocks/items"
	if sourceTitleMap(sourceTitleMap(sourceTitleMap(sourceTitleDecode(t, patch.Today))["properties"])["replace_blocks"]) == nil {
		t.Fatal("the patch schema publishes no replace_blocks")
	}
	for i := 0; i < n; i++ {
		block, class := u.block(r, i)
		second, secondClass := u.block(r, i+n)
		for _, b := range []struct {
			block map[string]any
			class string
		}{{block, class}, {second, secondClass}} {
			full.judge(t, tally, "block", "/properties/blocks/items", b.class, b.block, true)
			patch.judge(t, tally, "patch_block", patchItem, b.class, b.block, true)
		}
		blocks := []any{block}
		if r.Intn(2) == 0 {
			blocks = append(blocks, second)
		}
		if r.Intn(2) == 0 {
			blocks = append([]any{lead}, blocks...)
		}
		doc := map[string]any{"blocks": blocks}
		if r.Intn(30) == 0 {
			doc["runtime_measurement"] = block["runtime_measurement"]
		}
		full.judge(t, tally, "emit_answer_document", "", class+"|"+secondClass, doc, false)
		field := []string{"replace_blocks", "add_blocks"}[r.Intn(2)]
		patch.judge(t, tally, "emit_answer_document_patch", "", class+"|"+secondClass, map[string]any{field: blocks}, false)
	}
	tally.report(t, label)
	return tally
}

// --- the mixed contracts ----------------------------------------------------

type sourceTitleVariant struct {
	Name         string
	Publications []string
	Form         string
	Ownership    sourceTitleOwnership
}

// Every structural form the title rule can take on a real contract has a
// variant here. The condition with only an event-selection part needs a
// source-owned event inventory whose plain pair is not source-owned, which a
// contract cannot hold (both forms bind the same table, see
// TestSourceTitleSelectionOwnershipImpliesItsPlainPair); the algebra test
// builds it.
var sourceTitleVariants = []sourceTitleVariant{
	{"every_choice_owned", []string{"owned_measurements", "owned_events"}, "presence", sourceTitleOwnership{}},
	{"owned_plain_and_an_unowned_inventory", []string{"owned_measurements", "unowned_events"}, "plain_enum", sourceTitleOwnership{}},
	{"owned_inventory_and_unowned_plain", []string{"owned_measurements", "owned_events", "unowned_io"}, "selection_all_owned", sourceTitleOwnership{}},
	{"mixed_full", []string{"owned_measurements", "unowned_io", "owned_events", "unowned_events"}, "selection_partly_owned", sourceTitleOwnership{}},
	{"owned_and_unowned_inventory", []string{"owned_events", "unowned_events"}, "selection_partly_owned", sourceTitleOwnership{}},
	{"nothing_owned", []string{"unowned_io", "unowned_events"}, "none", sourceTitleOwnership{}},
}

type sourceTitleBuilt struct {
	Bus           *types.BusContext
	View          *types.AnswerSemanticView
	Full, Patch   *sourceTitleJudge
	Spans         []sourceTitleSpan
	PatchSpans    []sourceTitleSpan
	Form          string
	Ownership     sourceTitleOwnership
	RecoveredRung json.RawMessage
	RecoveredDay  json.RawMessage
}

func sourceTitleBuild(t *testing.T, variant sourceTitleVariant) sourceTitleBuilt {
	t.Helper()
	bus := sourceTitleRungBus(t, variant.Publications...)
	view := types.BuildAnswerSemanticViewForBusContext(bus)
	if view == nil || !view.RuntimeMeasurementContract.Active() {
		t.Fatal("the publications did not form a measurement contract")
	}
	choices := view.RuntimeMeasurementContract.Choices()
	agentCtx := sourceTitleAgentContext(bus)
	full := (&EmitAnswerDocument{}).ParametersFor(agentCtx)
	patch := (&EmitAnswerDocumentPatch{}).ParametersFor(agentCtx)
	fullToday, spans := sourceTitleTodayForm(t, full, choices)
	patchToday, patchSpans := sourceTitleTodayForm(t, patch, choices)
	recovered := BuildAnswerDocumentParametersFor(types.BuildAnswerSemanticViewForBusContext(bus), runtimeDiagramRelationsForContext(bus))
	recoveredToday, _ := sourceTitleTodayForm(t, recovered, choices)
	b := sourceTitleBuilt{Bus: bus, View: view, Spans: spans, PatchSpans: patchSpans, Ownership: sourceTitleOwnershipOf(view),
		Full: newSourceTitleJudge(t, "emit_answer_document", fullToday, full), Patch: newSourceTitleJudge(t, "emit_answer_document_patch", patchToday, patch),
		RecoveredRung: sourceTitleAt(t, recovered, "/properties/blocks"), RecoveredDay: sourceTitleAt(t, recoveredToday, "/properties/blocks")}
	b.Form = "none"
	if len(spans) > 0 {
		b.Form = sourceTitleForm(t, spans[0])
	}
	return b
}

// TestSourceTitleRungPublicEntriesOnMixedContracts is the landing test of
// R-378-7a 4: on every variant the schemas both answer tools publish are
// judged against today's per-selector form on generated instances, block
// items and whole documents, under toolparam and the reference evaluator,
// canonical and on the wire; the recovered-blocks path gives today's verdict;
// and the public executors reject a title on a source-owned table and on a
// source-owned event selection.
func TestSourceTitleRungPublicEntriesOnMixedContracts(t *testing.T) {
	for i, variant := range sourceTitleVariants {
		variant := variant
		t.Run(variant.Name, func(t *testing.T) {
			b := sourceTitleBuild(t, variant)
			t.Logf("ownership %+v; form %s; full %d → %d B canonical, %d → %d B wire; patch %d → %d B canonical, %d → %d B wire",
				b.Ownership, b.Form, len(b.Full.Today), len(b.Full.Rung), len(b.Full.TodayWire), len(b.Full.RungWire),
				len(b.Patch.Today), len(b.Patch.Rung), len(b.Patch.TodayWire), len(b.Patch.RungWire))
			sourceTitleStructuralPins(t, b)
			if b.Form != variant.Form {
				t.Errorf("the title rule takes the form %s on %+v, want %s", b.Form, b.Ownership, variant.Form)
			}
			tally := sourceTitleCompare(t, variant.Name, b.Full, b.Patch, 300, 378+int64(i))
			for _, class := range []string{"block:listed", "block:unlisted_id", "block:extra_field", "block:missing_field", "block:wrong_type", "block:nested_in_item", "block:absent"} {
				if tally.Classes[class] == 0 {
					t.Errorf("no generated block of class %s", class)
				}
			}
			if b.Ownership.Events > 0 && tally.Classes["block:event_selection"] == 0 {
				t.Error("no generated event selection on a contract that publishes event inventories")
			}
			sourceTitleRecoveredPath(t, b, 150, 1378+int64(i))
			sourceTitleExecutors(t, b)
		})
	}
}

// sourceTitleStructuralPins: one title branch with today's then-body, no
// boolean schema and no empty enum in it, before every other rule that
// reads runtime_measurement; never larger than today's form, canonical or
// on the wire; today's bytes exactly where nothing is source-owned.
func sourceTitleStructuralPins(t *testing.T, b sourceTitleBuilt) {
	t.Helper()
	for _, judge := range []struct {
		name  string
		j     *sourceTitleJudge
		spans []sourceTitleSpan
		items int
	}{{"emit_answer_document", b.Full, b.Spans, 1}, {"emit_answer_document_patch", b.Patch, b.PatchSpans, 2}} {
		if b.Form == "none" {
			if !bytes.Equal(judge.j.Rung, judge.j.Today) {
				t.Errorf("%s: no choice is source-owned, yet the schema differs from today's", judge.name)
			}
			continue
		}
		if len(judge.spans) != judge.items {
			t.Fatalf("%s: the title rule stands in %d block items, want %d", judge.name, len(judge.spans), judge.items)
		}
		for _, span := range judge.spans {
			label := judge.name + span.Item
			if b.Form != "per_selector" && span.Count != 1 {
				t.Errorf("%s: %d title branches, want one", label, span.Count)
			}
			for _, branch := range span.Branches {
				sourceTitleNoBoolean(t, label, branch.(map[string]any)["if"])
				sourceTitleNoEmptyEnum(t, label, branch)
				if got := string(sourceTitleMarshal(t, branch.(map[string]any)["then"])); got != sourceTitleThenBody {
					t.Errorf("%s: then-body %s, want today's %s", label, got, sourceTitleThenBody)
				}
				if len(branch.(map[string]any)) != 2 {
					t.Errorf("%s: the title branch carries keywords besides if/then", label)
				}
			}
			// Position. Today's first title branch stands after every entry
			// written before the measurement field and directly before the
			// field's own rules (the requested-dimension rule, the fact rules,
			// the payload rule), each of which reads the selector. Today's form
			// above is rebuilt at the rule's own position, so the position is
			// pinned here: no entry before the rule reads the selector, and the
			// entry right after it does.
			for k := 0; k < span.Index; k++ {
				if sourceTitleReadsSelector(t, span.AllOf[k]) {
					t.Errorf("%s: allOf[%d] reads the selector before the title rule at %d", label, k, span.Index)
				}
			}
			if next := span.Index + span.Count; next >= len(span.AllOf) || !sourceTitleReadsSelector(t, span.AllOf[next]) {
				t.Errorf("%s: the title rule at %d is not followed by the measurement field's own rules", label, span.Index)
			}
		}
		switch {
		case b.Form == "per_selector":
			if !bytes.Equal(judge.j.Rung, judge.j.Today) {
				t.Errorf("%s: today's form was kept but its bytes differ from today's", judge.name)
			}
		case len(judge.j.Rung) >= len(judge.j.Today):
			t.Errorf("%s: the rung was written although it is not smaller (%d ≥ %d B)", judge.name, len(judge.j.Rung), len(judge.j.Today))
		}
		if len(judge.j.RungWire) > len(judge.j.TodayWire) {
			t.Errorf("%s: the rung grows the wire form (%d > %d B)", judge.name, len(judge.j.RungWire), len(judge.j.TodayWire))
		}
	}
	// Descriptions are byte-identical: the teaching is appended once
	// exactly when some choice is source-owned.
	teaching := strings.Count(string(b.Full.Rung), sourceTitleEscaped(t, types.RuntimeMeasurementSourceTitleTeaching))
	if want := map[bool]int{true: 1, false: 0}[b.Ownership.OwnedPlain > 0]; teaching != want {
		t.Errorf("the title teaching stands %d times in the full schema, want %d", teaching, want)
	}
}

// sourceTitleReadsSelector: the allOf entry's condition reads the block's
// selector (runtime_measurement or requested_dimension_indices).
func sourceTitleReadsSelector(t *testing.T, entry any) bool {
	t.Helper()
	cond := string(sourceTitleMarshal(t, sourceTitleMap(entry)["if"]))
	return strings.Contains(cond, `"runtime_measurement"`) || strings.Contains(cond, `"requested_dimension_indices"`)
}

func sourceTitleEscaped(t *testing.T, s string) string {
	t.Helper()
	raw := sourceTitleMarshal(t, s)
	return string(raw[1 : len(raw)-1])
}

// sourceTitleRecoveredPath: a JSON-encoded blocks[] is validated against the
// blocks schema the bus projects (validateRecoveredAnswerBlocksAgainstDispatchSchema).
// Its verdict equals today's form's on every generated document, its message
// is one the rung's blocks schema gives, and the rung's message set equals
// today's.
func sourceTitleRecoveredPath(t *testing.T, b sourceTitleBuilt, n int, seed int64) {
	t.Helper()
	u := sourceTitleUniverseOf(t, b.Full.Today)
	r := rand.New(rand.NewSource(seed))
	judge := &sourceTitleJudge{Today: b.RecoveredDay, Rung: b.RecoveredRung}
	tally := newSourceTitleTally()
	differ := 0
	for i := 0; i < n; i++ {
		block, class := u.block(r, i)
		blocks := []any{block}
		if r.Intn(2) == 0 {
			blocks = append([]any{map[string]any{"id": "lead", "kind": "summary", "text": "Recorded facts."}}, blocks...)
		}
		raw := sourceTitleMarshal(t, map[string]any{"blocks": blocks})
		got := validateRecoveredAnswerBlocksAgainstDispatchSchema(b.Bus, raw)
		blocksRaw := sourceTitleMarshal(t, blocks)
		wantOK, _ := sourceTitleMessage(blocksRaw, b.RecoveredDay)
		if (got == nil) != wantOK {
			differ++
			if differ < 6 {
				t.Errorf("recovered blocks %s: path verdict %v, today's form accepts=%t", blocksRaw, got, wantOK)
			}
			continue
		}
		if got != nil {
			seen := false
			for k := 0; k < 400 && !seen; k++ {
				_, m := sourceTitleMessage(blocksRaw, b.RecoveredRung)
				seen = m == got.Error()
			}
			if !seen {
				differ++
				t.Errorf("recovered blocks %s: the path said %q, which the rung's blocks schema never says", blocksRaw, got)
			}
		}
		judge.judgeToolparam(t, tally, "recovered_blocks", class, blocks)
	}
	if differ > 0 || len(tally.Mismatches) > 0 {
		t.Errorf("the recovered-blocks path differs from today's form on %d of %d documents; message sets %v", differ, n, tally.Mismatches)
	}
}

// sourceTitleExecutors drives the public executors (strict decode with the
// executor's own quarantine and recovery steps, not a reduced decoder): a
// title on a source-owned
// table and on a source-owned event selection is rejected by emit, patch and
// the recovered-blocks path, and by both schema forms; a title on an
// un-owned selector is admitted by both schema forms.
func sourceTitleExecutors(t *testing.T, b sourceTitleBuilt) {
	t.Helper()
	var ownedTable, ownedEvent, unownedTable, unownedEvent *types.RuntimeMeasurementTable
	for _, table := range b.View.RuntimeMeasurementContract.Choices() {
		table := table
		_, _, owned := table.NativeSourcePresentation("")
		switch {
		case table.EventData != nil && owned && ownedEvent == nil:
			ownedEvent = &table
		case table.EventData != nil && !owned && unownedEvent == nil:
			unownedEvent = &table
		case table.EventData == nil && owned && ownedTable == nil && table.View == types.RuntimeMeasurementMembers:
			ownedTable = &table
		case table.EventData == nil && !owned && unownedTable == nil:
			unownedTable = &table
		}
	}
	lead := map[string]any{"id": "lead", "kind": "summary", "text": "Recorded facts retain their original source."}
	selector := func(table *types.RuntimeMeasurementTable, event bool, title string) map[string]any {
		rm := map[string]any{"observation_id": table.ObservationID, "view": string(table.View)}
		if event {
			rm["event_selection"] = map[string]any{}
		}
		block := map[string]any{"id": "facts", "kind": "table", "runtime_measurement": rm}
		if title != "" {
			block["title"] = title
		}
		return block
	}
	schemaVerdicts := func(block map[string]any) (bool, bool) {
		raw := sourceTitleMarshal(t, map[string]any{"blocks": []any{lead, block}})
		today, _ := sourceTitleMessage(raw, b.Full.Today)
		rung, _ := sourceTitleMessage(raw, b.Full.Rung)
		return today, rung
	}
	rejected := func(label string, table *types.RuntimeMeasurementTable, event bool) {
		if table == nil {
			return
		}
		control := selector(table, event, "")
		titled := selector(table, event, "Current recorded measurements")
		if today, rung := schemaVerdicts(titled); today || rung {
			t.Errorf("%s with a title: today's schema accepts=%t, the rung accepts=%t; both must reject", label, today, rung)
		}
		if today, rung := schemaVerdicts(control); today != rung {
			t.Errorf("%s without a title: today's schema accepts=%t, the rung accepts=%t", label, today, rung)
		}
		accepted := b1659bExecuteAnswer(t, b.Bus, map[string]any{"blocks": []any{lead, control}}, false)
		if !accepted.Success {
			t.Fatalf("%s without a title was refused by the executor: %s", label, accepted.Summary)
		}
		if out := b1659bExecuteAnswer(t, b.Bus, map[string]any{"blocks": []any{lead, titled}}, false); out.Success || !strings.Contains(out.Summary, "title") {
			t.Errorf("%s: EmitAnswerDocument.Execute did not reject the title: %s", label, out.Summary)
		}
		if out := b1659bExecuteAnswer(t, b.Bus, map[string]any{"replace_blocks": []any{titled}}, true); out.Success || !strings.Contains(out.Summary, "title") {
			t.Errorf("%s: EmitAnswerDocumentPatch.Execute did not reject the title: %s", label, out.Summary)
		}
		if out := b1659bExecuteAnswer(t, b.Bus, map[string]any{"replace_blocks": []any{control}}, true); !out.Success {
			t.Errorf("%s: EmitAnswerDocumentPatch.Execute refused the block without a title: %s", label, out.Summary)
		}
		encoded := string(sourceTitleMarshal(t, []any{lead, titled}))
		out := b1659bExecuteAnswer(t, b.Bus, map[string]any{"blocks": encoded}, false)
		if out.Success || out.Repair == nil || out.Repair.Code != "answer_doc_recovered_blocks_schema" {
			t.Errorf("%s: the recovered-blocks path did not refuse the title by the dispatch schema: %+v %s", label, out.Repair, out.Summary)
		}
	}
	admitted := func(label string, table *types.RuntimeMeasurementTable, event bool) {
		if table == nil {
			return
		}
		if today, rung := schemaVerdicts(selector(table, event, "A model title")); !today || !rung {
			t.Errorf("%s with a title: today's schema accepts=%t, the rung accepts=%t; both must admit it", label, today, rung)
		}
	}
	rejected("a source-owned table", ownedTable, false)
	rejected("a source-owned event selection", ownedEvent, true)
	admitted("an un-owned table", unownedTable, false)
	admitted("an un-owned event selection", unownedEvent, true)
}

// TestSourceTitleRuleStandsWhereTodaysFirstBranchStood pins the position on
// the block item a real finalizer state publishes. There the dispatch carries
// a causal-claim ceiling, so the projections that run before the measurement
// field have written the principal-summary caliber rule, and today's first
// title branch stood directly after it, at allOf[1]. The mixed contracts above
// carry no ceiling: their title rule opens the allOf, and a rule moved in front
// of an earlier entry would not show there. Here each of them is built with an
// active ceiling (the view's typed contract, the same two calibers a bounded
// window allows), and the rule must stand directly after the principal-summary
// rule and directly before the measurement field's own rules.
func TestSourceTitleRuleStandsWhereTodaysFirstBranchStood(t *testing.T) {
	for _, variant := range sourceTitleVariants {
		if variant.Form == "none" {
			continue
		}
		variant := variant
		t.Run(variant.Name, func(t *testing.T) {
			bus := sourceTitleRungBus(t, variant.Publications...)
			view := types.BuildAnswerSemanticViewForBusContext(bus)
			view.TraceCausalClaimContract = &types.TraceCausalClaimContract{
				Allowed: []types.TraceCausalClaimCaliber{types.TraceCausalClaimNoConclusion, types.TraceCausalClaimBoundedWindow},
				Ceiling: types.TraceCausalClaimBoundedWindow,
			}
			built := BuildAnswerDocumentParametersFor(view, runtimeDiagramRelationsForContext(bus))
			spans := sourceTitleRuleSpans(t, sourceTitleDecode(t, built))
			if len(spans) != 1 {
				t.Fatalf("the title rule stands in %d block items, want 1", len(spans))
			}
			span := spans[0]
			principal := -1
			for k, entry := range span.AllOf {
				if strings.Contains(string(sourceTitleMarshal(t, sourceTitleMap(entry)["else"])), `"trace_causal_claim_caliber":false`) {
					principal = k
				}
			}
			if principal < 0 {
				t.Fatal("the block item holds no principal-summary caliber rule although the dispatch carries a ceiling")
			}
			if span.Index != principal+1 {
				t.Errorf("the title rule stands at allOf[%d], want allOf[%d], directly after the principal-summary rule", span.Index, principal+1)
			}
			if next := span.Index + span.Count; next >= len(span.AllOf) || !sourceTitleReadsSelector(t, span.AllOf[next]) {
				t.Errorf("the title rule at allOf[%d] is not followed by the measurement field's own rules", span.Index)
			}
		})
	}
}

// TestSourceTitleSelectionOwnershipImpliesItsPlainPair: an event selection
// and the plain pair of the same inventory bind the same table, so a
// source-owned selection always comes with a source-owned plain pair and a
// contract never yields the condition that has only an event-selection part.
func TestSourceTitleSelectionOwnershipImpliesItsPlainPair(t *testing.T) {
	b := sourceTitleRungBus(t, sourceTitleRungPublications...)
	contract := types.BuildAnswerSemanticViewForBusContext(b).RuntimeMeasurementContract
	checked := 0
	for _, table := range contract.Choices() {
		ref := &types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View, EventSelection: &types.RuntimeEventSelection{}}
		if !types.BindRuntimeMeasurementReceipt(ref, contract) {
			continue
		}
		plain := &types.AnswerRuntimeMeasurementReceipt{ObservationID: table.ObservationID, View: table.View}
		if !types.BindRuntimeMeasurementReceipt(plain, contract) {
			t.Errorf("%s: the event selection binds but the plain pair does not", table.ObservationID)
		}
		_, _, owned := table.NativeSourcePresentation("")
		if table.View != types.RuntimeMeasurementMembers {
			t.Errorf("%s: an event inventory with view %s", table.ObservationID, table.View)
		}
		checked++
		t.Logf("%s owned=%t", table.ObservationID, owned)
	}
	if checked != 2 {
		t.Fatalf("checked %d event inventories, want the owned and the un-owned one", checked)
	}
}

// --- the universes where a written-once form would be larger --------------

// sourceTitleLegacyTables are valid hand-made tables with no source
// presentation, the product's legacy shape (runtimeMeasurementTestView).
func sourceTitleLegacyTables(n int) []types.RuntimeMeasurementTable {
	var out []types.RuntimeMeasurementTable
	views := []types.RuntimeMeasurementView{types.RuntimeMeasurementSummary, types.RuntimeMeasurementMembers, types.RuntimeMeasurementTimeline}
	for k := 0; k < n; k++ {
		out = append(out, types.RuntimeMeasurementTable{ObservationID: fmt.Sprintf("source-legacy:window-1:block:%02d", k), View: views[k%3],
			Label: "Legacy measurement", Columns: []string{"metric", "value"}, Rows: [][]string{{"a", "1"}}})
	}
	return out
}

// TestSourceTitleRungNeverLargerThanPerSelectorBranches pins R-378-7a 3 on
// the two universes where the prototype grew the schema (+129 B and +104 B):
// one owned and one un-owned event inventory alone, and the same with ten
// un-owned legacy tables. There the rung would state each owned inventory
// twice (plain pair and selection id) and is not smaller than today's one
// per-selector branch, so today's bytes are written.
func TestSourceTitleRungNeverLargerThanPerSelectorBranches(t *testing.T) {
	bus := sourceTitleRungBus(t, sourceTitleRungPublications...)
	view := types.BuildAnswerSemanticViewForBusContext(bus)
	var inventories []types.RuntimeMeasurementTable
	for _, table := range view.RuntimeMeasurementContract.Tables {
		if table.EventData != nil {
			inventories = append(inventories, table)
		}
	}
	for _, universe := range []struct {
		name   string
		tables []types.RuntimeMeasurementTable
	}{
		{"one_owned_one_unowned_inventory", inventories},
		{"ten_legacy_tables_and_the_two_inventories", append(sourceTitleLegacyTables(10), inventories...)},
		{"one_owned_inventory_alone", inventories[:1]},
	} {
		t.Run(universe.name, func(t *testing.T) {
			c := view.RuntimeMeasurementContract.Clone()
			c.Tables = append([]types.RuntimeMeasurementTable(nil), universe.tables...)
			v := *view
			v.RuntimeMeasurementContract = c
			choices := c.Choices()
			full := BuildAnswerDocumentParametersFor(&v)
			patch := BuildAnswerDocumentPatchParametersFor(&v)
			fullToday, spans := sourceTitleTodayForm(t, full, choices)
			patchToday, _ := sourceTitleTodayForm(t, patch, choices)
			if len(spans) != 1 {
				t.Fatalf("title rule in %d items", len(spans))
			}
			form := sourceTitleForm(t, spans[0])
			o := sourceTitleOwnershipOf(&v)
			t.Logf("ownership %+v; form %s; full %d → %d B, patch %d → %d B", o, form, len(fullToday), len(full), len(patchToday), len(patch))
			if len(full) > len(fullToday) || len(patch) > len(patchToday) {
				t.Errorf("the schema grew: full %d → %d B, patch %d → %d B", len(fullToday), len(full), len(patchToday), len(patch))
			}
			wire := llm.CompactToolSchemas([]llm.ToolSchema{{Name: "a", Parameters: fullToday}, {Name: "b", Parameters: full}})
			if len(wire[1].Parameters) > len(wire[0].Parameters) {
				t.Errorf("the wire form grew: %d → %d B", len(wire[0].Parameters), len(wire[1].Parameters))
			}
			if universe.name != "one_owned_inventory_alone" {
				// Stating the owned inventory twice costs more than
				// one per-selector branch: today's form is kept.
				if form != "per_selector" || !bytes.Equal(full, fullToday) || !bytes.Equal(patch, patchToday) {
					t.Errorf("form %s: today's per-selector bytes must be written where the rung is not smaller", form)
				}
			} else if form != "presence" || len(full) >= len(fullToday) {
				t.Errorf("one owned inventory alone takes form %s (%d vs %d B), want the smaller presence form", form, len(full), len(fullToday))
			}
			sourceTitleCompare(t, universe.name, newSourceTitleJudge(t, "emit_answer_document", fullToday, full), newSourceTitleJudge(t, "emit_answer_document_patch", patchToday, patch), 200, 4378)
		})
	}
}

// --- the form choice at its boundary ----------------------------------------

// sourceTitleTieNeighbour stands for the allOf entries around the title rule,
// so that each form is measured as it stands in the block item's allOf.
var sourceTitleTieNeighbour = map[string]any{"required": []string{"id"}}

// TestSourceTitleRungFormChoiceIsExactAtTheTie pins the boundary R-378-7a 3
// rules: the form is chosen by exact encoded length, selection part
// included, and where the written-once condition is not smaller today's
// per-selector form is written.
//
// The universes hold one owned and one un-owned event inventory beside k
// owned plain choices, so the condition takes the partly-owned selection
// form and states the owned inventory's id twice (in the else enum as its
// plain pair, in the then enum as its selection), against once in today's
// branches. Every byte added to that id therefore adds one byte to the
// difference, and for each k some id length makes the condition exactly as
// long as today's branches, one byte longer and one byte shorter. Ids are
// fixed-length digests in every publication, so no published contract
// reaches the boundary; the universe is handed to the function that makes the
// choice, with ownership as a predicate.
//
// Both forms are written here, independently of the product's builders and
// of its measure: today's branches by the verbatim copy of f558c681e, the
// condition as the ruled partly-owned form spells it, each measured as
// encoded inside an allOf between two neighbours.
//
//	(i)  exactly as long, or one byte longer: today's bytes are written;
//	(ii) exactly one byte shorter: the condition is written, byte for byte.
func TestSourceTitleRungFormChoiceIsExactAtTheTie(t *testing.T) {
	then := json.RawMessage(sourceTitleThenBody)
	placed := func(form any) int {
		var entries []any
		if err := json.Unmarshal(sourceTitleMarshal(t, form), &entries); err != nil {
			t.Fatal(err)
		}
		all := append(append([]any{sourceTitleTieNeighbour}, entries...), sourceTitleTieNeighbour)
		return len(sourceTitleMarshal(t, map[string]any{"allOf": all}))
	}
	unowned := "trace_query:publication-" + strings.Repeat("0", 64) + "#event_search_inventory"
	reached := map[int]map[int]int{}
	for k := 0; k <= 3; k++ {
		reached[k] = map[int]int{}
		for n := 1; n <= 640; n++ {
			owned := "trace_query:publication-" + strings.Repeat("a", n) + "#event_search_inventory"
			choices := []types.RuntimeMeasurementTable{
				{ObservationID: owned, View: types.RuntimeMeasurementMembers},
				{ObservationID: unowned, View: types.RuntimeMeasurementMembers},
			}
			for i := 0; i < k; i++ {
				choices = append(choices, types.RuntimeMeasurementTable{ObservationID: fmt.Sprintf("trace_query:publication-%064x#measurement_%d", i+1, i), View: types.RuntimeMeasurementSummary})
			}
			isOwned := func(table types.RuntimeMeasurementTable) bool { return table.ObservationID != unowned }
			universe := runtimeSelectorUniverseOf(choices, choices[:2])

			today := sourceTitleBranchesBeforeTheRungOwnedBy(choices, isOwned)
			var plain []any
			for _, table := range choices {
				if isOwned(table) {
					plain = append(plain, map[string]any{"observation_id": table.ObservationID, "view": string(table.View)})
				}
			}
			condition := []any{map[string]any{
				"if": map[string]any{
					"required": []string{"runtime_measurement"},
					"properties": map[string]any{"runtime_measurement": map[string]any{
						"if":   map[string]any{"required": []string{"event_selection"}},
						"then": map[string]any{"properties": map[string]any{"observation_id": map[string]any{"enum": []string{owned}}}},
						"else": map[string]any{"enum": plain},
					}},
				},
				"then": then,
			}}
			delta := placed(condition) - placed(today)
			if delta < -1 || delta > 1 {
				continue
			}
			reached[k][delta]++
			got := sourceTitleMarshal(t, runtimeMeasurementSourceTitleBranches(universe, isOwned))
			label := fmt.Sprintf("k=%d, owned inventory id of %d B: the condition is %d B and today's branches %d B as placed", k, len(owned), placed(condition), placed(today))
			switch delta {
			case 0, 1:
				if !bytes.Equal(got, sourceTitleMarshal(t, today)) {
					t.Errorf("%s: the condition is not smaller, yet today's branches were not written (%d B written)", label, len(got))
				}
			case -1:
				if !bytes.Equal(got, sourceTitleMarshal(t, condition)) {
					t.Errorf("%s: the condition is one byte shorter, yet it was not written (%d B written, today's branches are %d B)", label, len(got), len(sourceTitleMarshal(t, today)))
				}
			}
		}
	}
	// The difference moves by one byte per byte of the id, so each k with a
	// boundary inside the searched lengths has each of the three cases once.
	withBoundary := 0
	for k := 0; k <= 3; k++ {
		if r := reached[k]; r[-1] == 1 && r[0] == 1 && r[1] == 1 {
			withBoundary++
		} else if len(r) > 0 {
			t.Errorf("k=%d: boundary cases %v, want one each of -1, 0, +1", k, r)
		}
	}
	if withBoundary < 2 {
		t.Fatalf("the boundary was reached for %d values of k, want at least 2 (%v)", withBoundary, reached)
	}
	t.Logf("boundary reached for %d values of k: %v", withBoundary, reached)
}

// --- byte identity where nothing is source-owned --------------------------

// TestSourceTitleRungLeavesSchemasWithoutSourceOwnedChoicesByteIdentical
// pins the answer schemas of read-mode dispatches without a source-owned
// choice to the bytes f558c681e built (SHA-256 recorded at that commit): the
// canonical schema, a view without a measurement contract, and the legacy
// measurement view whose tables have no source presentation.
func TestSourceTitleRungLeavesSchemasWithoutSourceOwnedChoicesByteIdentical(t *testing.T) {
	noContract := runtimeMeasurementTestView()
	noContract.RuntimeMeasurementContract = nil
	for _, tc := range []struct {
		name              string
		view              *types.AnswerSemanticView
		fullSHA, patchSHA string
	}{
		{"canonical", nil, sourceTitlePinCanonicalFull, sourceTitlePinCanonicalPatch},
		{"no_measurement_contract", noContract, sourceTitlePinNoContractFull, sourceTitlePinNoContractPatch},
		{"legacy_measurements", runtimeMeasurementTestView(), sourceTitlePinLegacyFull, sourceTitlePinLegacyPatch},
	} {
		full := fmt.Sprintf("%x", sha256.Sum256(BuildAnswerDocumentParametersFor(tc.view)))
		patch := fmt.Sprintf("%x", sha256.Sum256(BuildAnswerDocumentPatchParametersFor(tc.view)))
		t.Logf("%s full=%s patch=%s", tc.name, full, patch)
		if full != tc.fullSHA || patch != tc.patchSHA {
			t.Errorf("%s: answer schemas moved (full %s, patch %s; pinned %s, %s)", tc.name, full, patch, tc.fullSHA, tc.patchSHA)
		}
	}
}

// SHA-256 of the answer schemas at f558c681e (the parent of the rung).
const (
	sourceTitlePinCanonicalFull   = "ccf70f5040a4a9db0b19c99826c559b44b2be95a9adab17bece5fb2525fd1c90"
	sourceTitlePinCanonicalPatch  = "6a49b4b2b49d4b9728a8074fb46c47cb08c2558d9b257b7a4690b9310e1cb43d"
	sourceTitlePinNoContractFull  = "6fb858b51e2d55d4d2d58cf9836c3dce8c05b1ec1b85197509d4a69bcdd0d619"
	sourceTitlePinNoContractPatch = "beeacd5342d7f7b0761b7c46b8ce36dfe2fa1060b96928e8d750111f404cc437"
	sourceTitlePinLegacyFull      = "118de486bb59d86371fdf7ae9915e3a41787290e0e9f984a64059644288f083f"
	sourceTitlePinLegacyPatch     = "7e037c11d1cb7b3dd6bffd11697005e2f03ff0f6b610ce05e447d0b3cf2f71eb"
)

// TestSourceTitleRuleStandsOnlyInTheAnswerTools: on a contract with
// source-owned choices, of every tool the pipeline registers only the two
// answer tools carry the title rule, so no other agent's request can carry a
// byte of it.
func TestSourceTitleRuleStandsOnlyInTheAnswerTools(t *testing.T) {
	bus := sourceTitleRungBus(t, sourceTitleRungPublications...)
	agentCtx := sourceTitleAgentContext(bus)
	registry := NewRegistry()
	RegisterDefaults(registry)
	for _, extra := range []Tool{&EmitEvidence{}, &EmitInvestigationComplete{}, &EmitAnswerSymbol{}, &EmitHypothesisVerdict{}, &EmitAnswerDocument{}, &EmitAnswerDocumentPatch{}, &EmitLogTriage{}} {
		registry.Register(extra)
	}
	carriers := map[string]bool{}
	names := registry.List()
	sort.Strings(names)
	for _, name := range names {
		tool, err := registry.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		params := tool.Parameters()
		if projected, ok := tool.(interface {
			ParametersFor(*types.AgentContext) json.RawMessage
		}); ok {
			params = projected.ParametersFor(agentCtx)
		}
		if strings.Contains(string(params), sourceTitleThenBody) {
			carriers[name] = true
		}
	}
	if fmt.Sprint(referenceSortedKeys(carriers)) != "[emit_answer_document emit_answer_document_patch]" {
		t.Fatalf("the title rule stands in %v; only the two answer tools may carry it", referenceSortedKeys(carriers))
	}
}
