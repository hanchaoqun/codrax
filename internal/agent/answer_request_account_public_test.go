package agent

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// HMC §378 RE-B1 rung (acct), R-378-7 §3 and R-378-4 ruling 8: the answer
// request writes one account body per physical instance and byte-equal
// rendered body. A later query's account of the same instance with the same
// body is a reference line to the first one that keeps every field of its
// own query; any difference writes the full body again; the sixteen-account
// budget counts lines, so every count the unit prints is today's.

var accountReferenceLine = regexp.MustCompile(`^- 业务="(?:[^"\\]|\\.)*"；实例="((?:[^"\\]|\\.)*)"；账户正文与上文 observation_id="([^"]+)" 的同一实例账户逐字相同（区间、总耗时、自身耗时、状态交集与所选窗口均为该条所列），此处只列本查询自己的字段；(population_ref=.*)$`)

var accountBodyLine = regexp.MustCompile(`^- (业务=.*?)；(population_ref=[^；]*；observation_id="([^"]+)".*)$`)

type businessAccountLines struct {
	bodies     map[string]string // observation id -> body
	order      []string          // observation ids in the order written
	references map[string]string // observation id of a reference line -> the id it refers to
	lines      map[string]string // observation id -> its line
}

func readBusinessAccountLines(t *testing.T, dynamic string) businessAccountLines {
	t.Helper()
	out := businessAccountLines{bodies: map[string]string{}, references: map[string]string{}, lines: map[string]string{}}
	at := strings.Index(dynamic, "### 已观测同步业务层级 / Observed synchronous work nesting\n")
	if at < 0 {
		t.Fatal("fixture: the request carries no business accounts")
	}
	section := dynamic[at:]
	if end := strings.Index(section, "\n\n#"); end > 0 {
		section = section[:end]
	}
	for _, line := range strings.Split(section, "\n") {
		if m := accountReferenceLine.FindStringSubmatch(line); m != nil {
			fields := m[3]
			id := regexp.MustCompile(`observation_id="([^"]+)"`).FindStringSubmatch(fields)[1]
			if _, written := out.bodies[m[2]]; !written {
				t.Errorf("a reference line precedes or lacks its body: %s", line)
			}
			out.references[id], out.lines[id] = m[2], line
			out.order = append(out.order, id)
			continue
		}
		if m := accountBodyLine.FindStringSubmatch(line); m != nil {
			out.bodies[m[3]], out.lines[m[3]] = m[1], line
			out.order = append(out.order, m[3])
		}
	}
	return out
}

func TestFinalizerRequestWritesOneAccountBodyPerInstanceAndBody(t *testing.T) {
	ctx, path := hmc320BusinessFinalizer(t)
	for _, selectors := range []map[string]any{nil, {"pid": 700}, {"thread": "business-700"}} {
		hmc320BusinessQuery(t, ctx, path, selectors)
	}
	sk := traceTeachingSkill(t, "answer-document-skill")
	expanded, compacted := dispatchExpandedAndCompacted(t, ctx, sk, dynamicContextRoomyWindow)
	for _, run := range []dynamicContextDispatch{expanded, compacted} {
		if run.sent != 1 || !errors.Is(run.err, errDynamicContextRequestCaptured) {
			t.Fatalf("fixture: the request was not captured: %v", run.err)
		}
	}
	statement := assertIdentityRoundTripWithAccounts(t, "three queries of one window", expanded, compacted)
	_ = statement
	e, c := readBusinessAccountLines(t, expanded.dynamic), readBusinessAccountLines(t, compacted.dynamic)
	if len(e.order) != 9 || len(c.order) != 9 || len(e.references) != 0 {
		t.Fatalf("fixture: nine accounts in each request, none a reference without the table: %d / %d (%d references)", len(e.order), len(c.order), len(e.references))
	}
	if len(c.references) != 6 || len(c.bodies) != 3 {
		t.Fatalf("three instances published by three queries each: want 3 bodies and 6 references, got %d and %d", len(c.bodies), len(c.references))
	}
	// The budget counts lines: the account counts the unit prints are
	// today's, and the accounts stand in today's order.
	for _, count := range []string{"最终上下文独立展示 9 条查询发布记录、另省略 0 条已发布记录", "独立账户预算仍为16条"} {
		if !strings.Contains(compacted.dynamic, count) || !strings.Contains(expanded.dynamic, count) {
			t.Errorf("the account count line %q changed", count)
		}
	}
	for i := range e.order {
		if e.order[i] != c.order[i] {
			t.Fatalf("account %d is %s, today %s", i, c.order[i], e.order[i])
		}
	}
	for id, first := range c.references {
		// The body belongs to the first query in the order written, and the
		// instance named is that body's instance.
		if indexOf(c.order, first) >= indexOf(c.order, id) {
			t.Errorf("%s refers to %s, which does not stand before it", id, first)
		}
		instance := accountReferenceLine.FindStringSubmatch(c.lines[id])[1]
		if !strings.Contains(c.bodies[first], `实例="`+instance+`"`) {
			t.Errorf("%s names instance %s, which is not the instance of %s", id, instance, first)
		}
		// Replacing the reference by the body it names gives today's line.
		full := "- " + c.bodies[first] + "；" + accountReferenceLine.FindStringSubmatch(c.lines[id])[3]
		if normalizeIdentityLine(full, statement) != normalizeIdentityLine(e.lines[id], statement) {
			t.Errorf("%s does not expand to today's account:\n  expanded:  %.300s\n  today:     %.300s", id, full, e.lines[id])
		}
		// Every per-query field of today's line stays on the reference line.
		for _, key := range []string{"population_ref=", "observation_id=", "physical_source=", "query_index=", "support="} {
			if !strings.Contains(c.lines[id], key) {
				t.Errorf("%s lost its own %s", id, key)
			}
		}
	}
	receipt := compacted.eval.promptBudget.Identity
	if receipt == nil || receipt.AccountReferenceLines != 6 || receipt.AccountReferenceBytesCut <= 0 {
		t.Errorf("the receipt does not count the reference lines: %+v", receipt)
	}
}

// One instance queried under two windows has two bodies: the window is part
// of the account.
func TestFinalizerRequestWritesTheBodyAgainForTheSameInstanceUnderAnotherWindow(t *testing.T) {
	ctx, path := hmc320BusinessFinalizer(t)
	hmc320BusinessQuery(t, ctx, path, map[string]any{"pid": 700})
	hmc320BusinessQuery(t, ctx, path, map[string]any{"pid": 700, "time_start": 5.0, "time_end": 5.006})
	ledger := answerDocObservationLedger(ctx)
	instances := map[string]map[string]bool{}
	for _, r := range ledger.Records {
		if f, ok := tool.DecodeTraceBusinessTreeFact(r); ok {
			if instances[f.Node.ID] == nil {
				instances[f.Node.ID] = map[string]bool{}
			}
			instances[f.Node.ID][tool.TraceBusinessTreeWindowText(f)] = true
		}
	}
	shared := 0
	for _, windows := range instances {
		if len(windows) > 1 {
			shared++
		}
	}
	if shared == 0 {
		t.Fatal("fixture: an instance must be published under two windows")
	}
	sk := traceTeachingSkill(t, "answer-document-skill")
	expanded, compacted := dispatchExpandedAndCompacted(t, ctx, sk, dynamicContextRoomyWindow)
	assertIdentityRoundTripWithAccounts(t, "two windows", expanded, compacted)
	// Each distinct body of an instance in today's request is written once
	// with the table: the same instance under two windows keeps two bodies.
	e, c := readBusinessAccountLines(t, expanded.dynamic), readBusinessAccountLines(t, compacted.dynamic)
	instanceOf := regexp.MustCompile(`实例="([^"]+)"`)
	distinct := map[string]map[string]bool{}
	for _, body := range e.bodies {
		if m := instanceOf.FindStringSubmatch(body); m != nil {
			if distinct[m[1]] == nil {
				distinct[m[1]] = map[string]bool{}
			}
			distinct[m[1]][body] = true
		}
	}
	written := map[string]int{}
	for _, body := range c.bodies {
		if m := instanceOf.FindStringSubmatch(body); m != nil {
			written[m[1]]++
		}
	}
	twoWindows := 0
	for instance, bodies := range distinct {
		if written[instance] != len(bodies) {
			t.Errorf("instance %s has %d distinct bodies today and %d written with the table", instance, len(bodies), written[instance])
		}
		if len(bodies) > 1 {
			twoWindows++
		}
	}
	if twoWindows == 0 {
		t.Fatal("fixture: the request must show one instance under two windows")
	}
	for id, first := range c.references {
		if c.bodies[first] == "" {
			t.Errorf("%s refers to %s, which has no body", id, first)
		}
	}
}

func indexOf(list []string, value string) int {
	for i, v := range list {
		if v == value {
			return i
		}
	}
	return -1
}

// assertIdentityRoundTripWithAccounts is assertIdentityRoundTrip on the
// compacted request with each account reference line replaced by the body it
// names: what is left must be the expanded request's lines.
func assertIdentityRoundTripWithAccounts(t *testing.T, name string, expanded, compacted dynamicContextDispatch) identityStatement {
	t.Helper()
	accounts := readBusinessAccountLines(t, compacted.dynamic)
	restored := compacted
	lines := strings.Split(compacted.dynamic, "\n")
	for i, line := range lines {
		if m := accountReferenceLine.FindStringSubmatch(line); m != nil {
			lines[i] = "- " + accounts.bodies[m[2]] + "；" + m[3]
		}
	}
	restored.dynamic = strings.Join(lines, "\n")
	for i := range restored.messages {
		if compacted.messages[i].Content == compacted.dynamic {
			restored.messages = append([]llm.Message(nil), compacted.messages...)
			restored.messages[i].Content = restored.dynamic
		}
	}
	return assertIdentityRoundTrip(t, name, expanded, restored)
}

var _ = types.AnswerRequestIdentityStatementHeading
