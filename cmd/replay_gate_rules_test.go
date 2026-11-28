package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/mcp"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

// What the first-request gate concludes rests on accounts it keeps itself:
// which entries it replays and how often, what the floor is, whose bytes a
// request is made of, and how the two written-out forms of a request relate.
// Those hold without a capture, so they are pinned here in the default suite.

func TestReplayStateSaysWhetherItIsARecordingOrAScript(t *testing.T) {
	derived := func() *replayState {
		state := testReplayState(t, t.TempDir())
		state.Label = replayStateScripted
		state.Scripted = &replayScriptedDerivation{Donor: "recorded", DonorStateSHA256: strings.Repeat("a", 64), Rule: "transposed by thread and window"}
		return state
	}
	load := func(state *replayState) error {
		dir := t.TempDir()
		writeReplayState(t, dir, state)
		_, err := loadReplayState(dir)
		return err
	}

	if err := load(derived()); err != nil {
		t.Fatalf("a scripted state that names its donor, the donor's digest and its rule must load: %v", err)
	}

	// A derivation under another label would let a script be reported as a
	// recording.
	mislabelled := derived()
	mislabelled.Label = replayStateReal
	if err := load(mislabelled); err == nil || !strings.Contains(err.Error(), "derivation") {
		t.Fatalf("a state that carries a derivation and is not labelled scripted must not load, got %v", err)
	}

	for name, strip := range map[string]func(*replayState){
		"no derivation": func(s *replayState) { s.Scripted = nil },
		"no donor":      func(s *replayState) { s.Scripted.Donor = "" },
		"no digest":     func(s *replayState) { s.Scripted.DonorStateSHA256 = "" },
		"no rule":       func(s *replayState) { s.Scripted.Rule = "" },
	} {
		state := derived()
		strip(state)
		if err := load(state); err == nil || !strings.Contains(err.Error(), "derived from") {
			t.Errorf("%s: a scripted state that does not say what it was derived from must not load, got %v", name, err)
		}
	}
}

func TestReplayGateSharesCoverEveryEntryExactlyOnce(t *testing.T) {
	entries := make([]replayGateEntry, 0, 7)
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g"} {
		entries = append(entries, replayGateEntry{Name: name})
	}
	all, err := replayGateSelection(entries, "")
	if err != nil || len(all) != len(entries) {
		t.Fatalf("without a shard the gate replays every entry, got %d of %d (%v)", len(all), len(entries), err)
	}
	for _, n := range []int{1, 2, 3, 7} {
		seen := map[string]int{}
		for i := 1; i <= n; i++ {
			share, err := replayGateSelection(entries, strconv.Itoa(i)+"/"+strconv.Itoa(n))
			if err != nil {
				t.Fatalf("share %d/%d: %v", i, n, err)
			}
			for _, entry := range share {
				seen[entry.Name]++
			}
		}
		for _, entry := range entries {
			if seen[entry.Name] != 1 {
				t.Fatalf("with %d shares entry %s is replayed %d times, want once", n, entry.Name, seen[entry.Name])
			}
		}
	}
	// A shard that is not i/n is refused as such, and one that is but holds
	// no entry as that: the message is what tells a typing mistake from a
	// share that does not exist.
	for _, shard := range []string{"1/0", "x/2", "1/x", "1", "1/2/3"} {
		if _, err := replayGateSelection(entries, shard); err == nil || !strings.Contains(err.Error(), "want i/n") {
			t.Errorf("shard %q is not i/n and must be refused as malformed, got %v", shard, err)
		}
	}
	for _, shard := range []string{"0/2", "3/2", "8/8", "-1/2"} {
		if _, err := replayGateSelection(entries, shard); err == nil || !strings.Contains(err.Error(), "holds none") {
			t.Errorf("shard %q names no share of %d entries and must be refused as empty, got %v", shard, len(entries), err)
		}
	}
}

func TestReplayGateCountsEveryEntryItWasToMeasure(t *testing.T) {
	selected := []replayGateEntry{{Name: "recorded"}, {Name: "scripted"}}
	if err := replayGateRunCount(selected, map[string]int{"recorded": 3, "scripted": 3}, 3); err != nil {
		t.Fatalf("every entry measured in full is the count the gate wants: %v", err)
	}
	// An entry whose state directory is absent is never measured: the count
	// is what turns that into a failure instead of a shorter report.
	err := replayGateRunCount(selected, map[string]int{"recorded": 3}, 3)
	if err == nil || !strings.Contains(err.Error(), "scripted 0 of 3") || !strings.Contains(err.Error(), "1 of 2 entries") {
		t.Fatalf("an entry that was not measured must fail the count and be named, got %v", err)
	}
	err = replayGateRunCount(selected, map[string]int{"recorded": 2, "scripted": 3}, 3)
	if err == nil || !strings.Contains(err.Error(), "recorded 2 of 3") {
		t.Fatalf("an entry measured fewer times than wanted must fail the count, got %v", err)
	}
	if err := replayGateRunCount(selected, map[string]int{"recorded": 4, "scripted": 3}, 3); err == nil {
		t.Fatal("an entry measured more often than wanted is not the run the gate describes")
	}
}

func TestReplayGateEntriesAreTheRecordedAndTheScriptedStates(t *testing.T) {
	names := map[string]bool{}
	gating := map[string]int{}
	for _, entry := range replayGateEntries {
		if names[entry.Name] {
			t.Fatalf("entry %s is listed twice", entry.Name)
		}
		names[entry.Name] = true
		if entry.Label != replayStateReal && entry.Label != replayStateScripted {
			t.Fatalf("entry %s is listed with label %q", entry.Name, entry.Label)
		}
		// What gates is the request production plans, not one a recorded
		// dispatch cut short.
		if entry.Gates && entry.AsRecorded {
			t.Fatalf("entry %s gates on a request as recorded", entry.Name)
		}
		if entry.Gates {
			gating[entry.Label]++
		} else if entry.Why == "" {
			t.Fatalf("entry %s does not gate and does not say what it is replayed for", entry.Name)
		}
	}
	// Recorded runs alone cannot show an exploration nobody has made, and a
	// script alone is not a run: the gate holds both kinds.
	if gating[replayStateReal] == 0 || gating[replayStateScripted] == 0 {
		t.Fatalf("the gate must hold recorded and scripted states, gating entries by label: %v", gating)
	}
	for _, entry := range replayGateEntries {
		if entry.GapOver != "" && (!names[entry.GapOver] || entry.Label != replayStateScripted) {
			t.Fatalf("entry %s measures a gap over %q, which must be a listed recorded entry", entry.Name, entry.GapOver)
		}
	}
	if replayGateRunsPerState < 2 {
		t.Fatalf("one run per state cannot show that two runs differ, got %d", replayGateRunsPerState)
	}
}

func TestReplayGateFloorIsAShareOfTheAllocationAndMoreForAScript(t *testing.T) {
	rule := replayGateFloorRule{AllocationPermille: 30, ScriptedGapBytes: 5000}
	if got := rule.bytes(700000, false); got != 21000 {
		t.Fatalf("three percent of 700,000 is 21,000, got %d", got)
	}
	if got := rule.bytes(700000, true); got != 26000 {
		t.Fatalf("a scripted state keeps the measured gap free on top, got %d", got)
	}
	// A share that is no whole number of bytes is rounded up: the floor is
	// never less than the share.
	if got := rule.bytes(1001, false); got != 31 {
		t.Fatalf("three percent of 1,001 rounds up to 31, got %d", got)
	}
	if rule := replayGateFloor; rule.AllocationPermille != 30 || rule.AbsoluteBytes != 16384 || rule.ScriptedGapBytes != 0 {
		t.Fatalf("the gate's floor is three percent of the allocation and at least 16 KiB, for every state alike (R-378-7 §1), got %+v", rule)
	}
	// The absolute term takes over only below about 546 KB, and a scripted
	// state keeps no more free than a recorded one.
	for allocation, want := range map[int]int{700000: 21000, 667232: 20017, 546134: 16385, 546133: 16384, 500000: 16384, 0: 16384} {
		for _, scripted := range []bool{false, true} {
			if got := replayGateFloor.bytes(allocation, scripted); got != want {
				t.Fatalf("the gate's floor of an allocation of %d is %d (scripted=%v), got %d", allocation, want, scripted, got)
			}
		}
	}

	for _, scripted := range []bool{false, true} {
		for _, content := range []int{0, 1, 999, 664000, 700000, 786267} {
			needed := rule.neededAllocation(content, scripted)
			if needed-content < rule.bytes(needed, scripted) {
				t.Fatalf("an allocation of %d does not keep the floor free over %d bytes (scripted=%v)", needed, content, scripted)
			}
			if less := needed - 1; less-content >= rule.bytes(less, scripted) {
				t.Fatalf("%d is not the smallest allocation that keeps the floor free over %d bytes (scripted=%v)", needed, content, scripted)
			}
		}
	}
}

func TestReplayWindowAndOutputCapFiguresInvertTheAllocation(t *testing.T) {
	// 200,000 tokens are 800,000 bytes, an eighth of which no request spends.
	if got := replayAllocation(200000, 0); got != 700000 {
		t.Fatalf("allocation of a 200,000-token window without an output cap is 700,000 bytes, got %d", got)
	}
	if got := replayAllocation(200000, 8192); got != 700000-8192*types.BytesPerToken {
		t.Fatalf("a declared output cap is taken out of the allocation, got %d", got)
	}
	if got := replayAllocation(1000, 5000); got != 0 {
		t.Fatalf("an output cap larger than what is left leaves nothing, got %d", got)
	}
	for _, outputCap := range []int{0, 8192} {
		for _, needed := range []int{1, 699999, 700000, 700001, 786267} {
			window := replayMinWindowTokens(needed, outputCap)
			if replayAllocation(window, outputCap) < needed {
				t.Fatalf("a window of %d tokens does not allocate %d bytes (output cap %d)", window, needed, outputCap)
			}
			if replayAllocation(window-1, outputCap) >= needed {
				t.Fatalf("%d tokens is not the smallest window that allocates %d bytes (output cap %d)", window, needed, outputCap)
			}
		}
	}
	if got := replayMaxOutputCapTokens(200000, 667232); got != 8192 {
		t.Fatalf("a 200,000-token window leaves 667,232 bytes under an output cap of at most 8,192 tokens, got %d", got)
	}
	if got := replayAllocation(200000, replayMaxOutputCapTokens(200000, 650001)); got < 650001 {
		t.Fatalf("the largest output cap must still leave the needed allocation, left %d", got)
	}
	if got := replayMaxOutputCapTokens(200000, 700000); got != 0 {
		t.Fatalf("a request that needs the whole allocation fits under no declared cap, want 0, got %d", got)
	}
	if got := replayMaxOutputCapTokens(200000, 700001); got != -1 {
		t.Fatalf("a request larger than the allocation fits under no adapter of this window, want -1, got %d", got)
	}
}

// composedFinalizerRequest runs the finalizer of a composition whose adapters
// are a replay's, and returns the first request its guard measured.
func composedFinalizerRequest(t *testing.T, run *replayRun) agent.FinalizerRequest {
	t.Helper()
	var observed []agent.FinalizerRequest
	composed := composePipeline(pipelineCompositionInputs{
		Settings:                 resolvePipelineSettings(nil, func(string) bool { return false }, nil),
		DefaultLLM:               &replayAdapter{run: run, agent: "default"},
		Resolver:                 func(name types.AgentName) llm.Adapter { return &replayAdapter{run: run, agent: name} },
		MCPServers:               mcp.NewRegistry(),
		Skills:                   newPipelineSkillRegistry(),
		Emit:                     render.New(io.Discard, false).Emitter(),
		LogTriage:                resolveLogTriageSettings(nil),
		PerfTriage:               resolvePerfTriageSettings(nil),
		MaxSteps:                 6,
		Language:                 composeProbeLanguage,
		RuntimeAnchor:            t.TempDir(),
		FinalizerRequestObserver: func(request agent.FinalizerRequest) { observed = append(observed, request) },
	})
	finalizer, err := composed.Agents.Get(types.AgentFinalizer)
	if err != nil {
		t.Fatal(err)
	}
	answerSkill, err := newPipelineSkillRegistry().Get("answer-document-skill")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = finalizer.Execute(&types.AgentContext{AgentName: types.AgentFinalizer, Stage: types.StageFinalize}, answerSkill)
	if len(observed) == 0 {
		t.Fatal("the composed finalizer measured no request")
	}
	return observed[0]
}

func TestReplayAllocationIsTheArithmeticOfTheDispatch(t *testing.T) {
	// The gate's window and output-cap figures come from replayAllocation;
	// they are right only while it is the dispatch's own arithmetic for the
	// adapter in use.
	for _, c := range []struct{ window, recordedCap, finalizerCap int }{
		{200000, 0, 0},
		{200000, 0, 8192},
		{128000, 4096, 0},
		{200000, 4096, 8192},
		{1000000, 0, 0},
	} {
		state := testReplayState(t, t.TempDir())
		state.Run.ContextWindowTokens, state.Run.MaxOutputTokens = c.window, c.recordedCap
		run := newReplayRun(state, types.AgentFinalizer)
		run.finalizerOutputCap = c.finalizerCap
		request := composedFinalizerRequest(t, run)
		outputCap := c.recordedCap
		if c.finalizerCap > 0 {
			outputCap = c.finalizerCap
		}
		if want := replayAllocation(c.window, outputCap); request.AllocationBytes != want {
			t.Errorf("window %d tokens, output cap %d: the dispatch planned %d bytes and the gate's arithmetic gives %d", c.window, outputCap, request.AllocationBytes, want)
		}
		var receipt replayGateReceipt
		if err := json.Unmarshal(request.Receipt, &receipt); err != nil {
			t.Fatal(err)
		}
		if receipt.OutputKnown != (outputCap > 0) || receipt.WindowBytes != c.window*types.BytesPerToken {
			t.Errorf("window %d tokens, output cap %d: receipt states window %d bytes, output known %v", c.window, outputCap, receipt.WindowBytes, receipt.OutputKnown)
		}
	}
}

func TestReplayOutputCapOverrideReachesTheFinalizerAlone(t *testing.T) {
	// The exploration that leads to the finalizer must stay the recorded one,
	// so only the finalizer's adapter declares the cap under test.
	state := testReplayState(t, t.TempDir())
	state.Run.MaxOutputTokens = 4096
	run := newReplayRun(state, types.AgentFinalizer)
	run.finalizerOutputCap = 8192
	for _, name := range []types.AgentName{types.AgentAnalyzer, types.AgentExplorer, "default"} {
		if got := (&replayAdapter{run: run, agent: name}).MaxOutputTokens(); got != 4096 {
			t.Errorf("%s declares an output cap of %d, want the recorded 4096", name, got)
		}
	}
	if got := (&replayAdapter{run: run, agent: types.AgentFinalizer}).MaxOutputTokens(); got != 8192 {
		t.Errorf("the finalizer declares an output cap of %d, want the 8192 under test", got)
	}
	run.finalizerOutputCap = 0
	if got := (&replayAdapter{run: run, agent: types.AgentFinalizer}).MaxOutputTokens(); got != 4096 {
		t.Errorf("without a cap under test the finalizer declares %d, want the recorded 4096", got)
	}
}

// tableRequest is a request whose dynamic context is put together the way a
// dispatch does it: text no unit owns, units in order, one of them carried
// in the shorter of two forms, one empty and one the dispatch did not build.
func tableRequest() agent.FinalizerRequest {
	units := []agent.DynamicContextUnit{
		{Unit: "first", Text: "## First\nrow a\nrow b\n"},
		{Unit: "silent"},
		{Unit: "handoff", Text: "## Handoff\nshort\n", Expanded: "## Handoff\nlong row 1\nlong row 2\nshort\n"},
		{Unit: "late", Deferred: true, NotBuilt: true},
		{Unit: "last", Deferred: true, Text: "## Last\nrow z\n"},
	}
	dynamic := "opening note\n" + units[0].Text + "## Support\nplan\n" + units[2].Text + units[4].Text + "closing\n"
	request := agent.FinalizerRequest{
		Messages: []llm.Message{
			{Role: "system", Content: "teaching"},
			{Role: "user", Content: "question"},
			{Role: "user", Content: dynamic},
			{Role: "user", Content: "tail"},
		},
		Tools: []llm.ToolSchema{
			{Name: "emit_answer", Description: "answers", Parameters: json.RawMessage(`{"type": "object"}`)},
			{Name: "patch_answer", Description: "patches", Parameters: json.RawMessage(`{}`)},
		},
		DynamicContext: dynamic,
		DynamicUnits:   units,
	}
	request.ContentBytes = llm.EstimateRequestBytes(request.Messages, request.Tools)
	return request
}

func TestReplayRequestTableOwnsEveryByteTheGuardMeasured(t *testing.T) {
	request := tableRequest()
	rows, err := replayRequestTable(request)
	if err != nil {
		t.Fatal(err)
	}
	type key struct{ part, owner, form string }
	got := map[key]int{}
	var order []string
	total := 0
	for _, row := range rows {
		got[key{row.Part, row.Owner, row.Form}] = row.Bytes
		order = append(order, row.Owner)
		total += row.Bytes
	}
	if total != request.ContentBytes {
		t.Fatalf("rows add up to %d bytes, the guard measured %d", total, request.ContentBytes)
	}
	want := map[key]int{
		{replayPartMessage, "message 0 (system)", ""}:                   len("system") + len("teaching"),
		{replayPartMessage, "message 1 (user)", ""}:                     len("user") + len("question"),
		{replayPartMessage, "message 2 (user) outside its content", ""}: len("user"),
		{replayPartOutsideUnit, "(no heading)", ""}:                     len("closing\n"),
		{replayPartUnit, "first", ""}:                                   len(request.DynamicUnits[0].Text),
		{replayPartUnit, "silent", replayUnitEmpty}:                     0,
		{replayPartOutsideUnit, "## Support", ""}:                       len("## Support\nplan\n"),
		{replayPartUnit, "handoff", replayUnitShorter}:                  len(request.DynamicUnits[2].Text),
		{replayPartUnit, "late", replayUnitNotBuilt}:                    0,
		{replayPartUnit, "last", ""}:                                    len(request.DynamicUnits[4].Text),
		{replayPartMessage, "message 3 (user)", ""}:                     len("user") + len("tail"),
		{replayPartTool, "emit_answer", ""}:                             len("emit_answer") + len("answers") + len(`{"type": "object"}`),
		{replayPartTool, "patch_answer", ""}:                            len("patch_answer") + len("patches") + len(`{}`),
	}
	for k, bytes := range want {
		if have, ok := got[k]; !ok || have != bytes {
			t.Errorf("row %+v: %d bytes (present=%v), want %d", k, have, ok, bytes)
		}
	}
	// Both texts no unit owns and no heading names are one key above; the
	// table keeps them apart and in place.
	wantOrder := []string{"message 0 (system)", "message 1 (user)", "message 2 (user) outside its content", "(no heading)", "first", "silent",
		"## Support", "handoff", "late", "last", "(no heading)", "message 3 (user)", "emit_answer", "patch_answer"}
	if !reflect.DeepEqual(order, wantOrder) {
		t.Fatalf("rows stand in the order of the request:\n got %q\nwant %q", order, wantOrder)
	}

	t.Run("a unit that is not in the request", func(t *testing.T) {
		broken := tableRequest()
		broken.DynamicUnits[2].Text = "## Handoff\nrewritten after the producer returned it\n"
		if _, err := replayRequestTable(broken); err == nil || !strings.Contains(err.Error(), "handoff") {
			t.Fatalf("a unit whose text does not stand in the request must be an error that names it, got %v", err)
		}
	})
	t.Run("units out of order", func(t *testing.T) {
		broken := tableRequest()
		broken.DynamicUnits[0], broken.DynamicUnits[4] = broken.DynamicUnits[4], broken.DynamicUnits[0]
		if _, err := replayRequestTable(broken); err == nil {
			t.Fatal("units that do not stand in the listed order must be an error")
		}
	})
	t.Run("a measure the rows do not reach", func(t *testing.T) {
		broken := tableRequest()
		broken.ContentBytes++
		if _, err := replayRequestTable(broken); err == nil || !strings.Contains(err.Error(), "adds up") {
			t.Fatalf("a table that does not add up to the guard's measure must be an error, got %v", err)
		}
	})
	t.Run("a dynamic context no message carries", func(t *testing.T) {
		broken := tableRequest()
		broken.Messages[2].Content += "appended after the dispatch built it"
		if _, err := replayRequestTable(broken); err == nil || !strings.Contains(err.Error(), "no message") {
			t.Fatalf("a dynamic context that is no message of the request must be an error, got %v", err)
		}
	})
	t.Run("a dynamic context two messages carry", func(t *testing.T) {
		broken := tableRequest()
		broken.Messages[3].Content = broken.DynamicContext
		broken.ContentBytes = llm.EstimateRequestBytes(broken.Messages, broken.Tools)
		if _, err := replayRequestTable(broken); err == nil || !strings.Contains(err.Error(), "both carry") {
			t.Fatalf("a dynamic context that two messages carry has no one place in the request, got %v", err)
		}
	})
	t.Run("a request without a dynamic context", func(t *testing.T) {
		plain := agent.FinalizerRequest{Messages: []llm.Message{{Role: "user", Content: "question"}}}
		plain.ContentBytes = llm.EstimateRequestBytes(plain.Messages, nil)
		rows, err := replayRequestTable(plain)
		if err != nil || len(rows) != 1 || rows[0].Bytes != plain.ContentBytes {
			t.Fatalf("a request of plain messages is one row per message, got %+v (%v)", rows, err)
		}
	})
}

func TestReplayVariantKeyFollowsTheShapeOfARequestNotItsBytes(t *testing.T) {
	keyOf := func(change func(*agent.FinalizerRequest)) string {
		request := tableRequest()
		if change != nil {
			change(&request)
			request.ContentBytes = llm.EstimateRequestBytes(request.Messages, request.Tools)
		}
		rows, err := replayRequestTable(request)
		if err != nil {
			t.Fatal(err)
		}
		return replayVariantKey(rows)
	}
	base := keyOf(nil)
	// Other bytes in the same parts are the same shape.
	sameShape := keyOf(func(r *agent.FinalizerRequest) {
		r.DynamicUnits[0].Text = "## First\nrow a\nrow c, longer\n"
		r.DynamicContext = strings.Replace(r.DynamicContext, "## First\nrow a\nrow b\n", r.DynamicUnits[0].Text, 1)
		r.Messages[2].Content = r.DynamicContext
	})
	if sameShape != base {
		t.Fatalf("a request with other bytes in the same parts has the same shape: %s and %s", base, sameShape)
	}
	for name, change := range map[string]func(*agent.FinalizerRequest){
		"a unit that came out empty": func(r *agent.FinalizerRequest) {
			r.DynamicContext = strings.Replace(r.DynamicContext, r.DynamicUnits[4].Text, "", 1)
			r.DynamicUnits[4].Text = ""
			r.Messages[2].Content = r.DynamicContext
		},
		"a unit carried in its longer form": func(r *agent.FinalizerRequest) {
			r.DynamicContext = strings.Replace(r.DynamicContext, r.DynamicUnits[2].Text, r.DynamicUnits[2].Expanded, 1)
			r.DynamicUnits[2].Text, r.DynamicUnits[2].Expanded = r.DynamicUnits[2].Expanded, ""
			r.Messages[2].Content = r.DynamicContext
		},
		"a unit that was built after all": func(r *agent.FinalizerRequest) {
			r.DynamicUnits[3].NotBuilt = false
		},
		"a text no unit owns under another heading": func(r *agent.FinalizerRequest) {
			r.DynamicContext = strings.Replace(r.DynamicContext, "## Support\n", "## Budget\n", 1)
			r.Messages[2].Content = r.DynamicContext
		},
		"one tool fewer": func(r *agent.FinalizerRequest) { r.Tools = r.Tools[:1] },
	} {
		if got := keyOf(change); got == base {
			t.Errorf("%s is another shape and must have another key", name)
		}
	}
}

func TestReplayExpandedRequestDiffersFromThePlannedOneOnlyInUnitsCarriedShorter(t *testing.T) {
	request := tableRequest()
	planned := replayPlannedRequest(request)
	if planned.contentBytes() != request.ContentBytes {
		t.Fatalf("the planned request written out measures %d bytes, the guard measured %d", planned.contentBytes(), request.ContentBytes)
	}
	if got := planned.Tools[0].Parameters; got != `{"type": "object"}` {
		t.Fatalf("a schema is written out byte for byte, got %q", got)
	}
	expanded, err := replayExpandedRequest(request)
	if err != nil {
		t.Fatal(err)
	}
	unit := request.DynamicUnits[2]
	if got, want := expanded.contentBytes()-planned.contentBytes(), len(unit.Expanded)-len(unit.Text); got != want {
		t.Fatalf("the expanded request is %d bytes longer, want the %d bytes the shorter form saved", got, want)
	}
	if want := strings.Replace(request.DynamicContext, unit.Text, unit.Expanded, 1); expanded.Messages[2].Content != want {
		t.Fatalf("the expanded request carries the longer form in the unit's place and changes nothing else:\n got %q\nwant %q", expanded.Messages[2].Content, want)
	}
	if planned.Messages[2].Content != request.DynamicContext || request.Messages[2].Content != request.DynamicContext {
		t.Fatal("writing out the expanded request must leave the planned request and the request itself alone")
	}
	for i := range planned.Messages {
		if i != 2 && !reflect.DeepEqual(planned.Messages[i], expanded.Messages[i]) {
			t.Fatalf("message %d differs between the planned and the expanded request", i)
		}
	}

	// With no unit in a shorter form the two are one request.
	plain := tableRequest()
	plain.DynamicContext = strings.Replace(plain.DynamicContext, unit.Text, unit.Expanded, 1)
	plain.Messages[2].Content = plain.DynamicContext
	plain.DynamicUnits[2].Text, plain.DynamicUnits[2].Expanded = unit.Expanded, ""
	samePlanned := replayPlannedRequest(plain)
	sameExpanded, err := replayExpandedRequest(plain)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(samePlanned, sameExpanded) {
		t.Fatal("a request with every unit in its only form is its own expanded request")
	}
	if !reflect.DeepEqual(sameExpanded, expanded) {
		t.Fatal("expanding the shorter form gives the request that carries the longer one")
	}
}

// The minimal request is the request in its smallest registered form: a unit
// carried in the longer of two equivalent forms stands in its shorter one,
// and nothing else changes.
func TestReplayMinimalRequestDiffersFromThePlannedOneOnlyInUnitsWithAShorterForm(t *testing.T) {
	shorterCarried := tableRequest()
	unit := shorterCarried.DynamicUnits[2]
	longer := tableRequest()
	longer.DynamicContext = strings.Replace(longer.DynamicContext, unit.Text, unit.Expanded, 1)
	longer.Messages[2].Content = longer.DynamicContext
	longer.DynamicUnits[2].Text, longer.DynamicUnits[2].Expanded, longer.DynamicUnits[2].Shorter = unit.Expanded, "", unit.Text
	minimal, err := replayMinimalRequest(longer)
	if err != nil {
		t.Fatal(err)
	}
	if want := replayPlannedRequest(shorterCarried); !reflect.DeepEqual(minimal, want) {
		t.Fatalf("the smallest form of a request carrying the longer form is the request carrying the shorter one:\n got %q\nwant %q", minimal.Messages[2].Content, want.Messages[2].Content)
	}
	if planned := replayPlannedRequest(longer); planned.contentBytes()-minimal.contentBytes() != len(unit.Expanded)-len(unit.Text) || planned.Messages[2].Content != longer.DynamicContext {
		t.Fatal("the minimal request is shorter by what the shorter form saves, and leaves the planned request alone")
	}
	// A request already in its shorter forms, or with one form only, is its
	// own smallest form.
	for _, request := range []agent.FinalizerRequest{shorterCarried, tableRequest()} {
		if got, err := replayMinimalRequest(request); err != nil || !reflect.DeepEqual(got, replayPlannedRequest(request)) {
			t.Fatalf("a request with no unused shorter form is its own smallest form (%v)", err)
		}
	}
}

func TestReplayProducerRowsAreTheUnitByteForByte(t *testing.T) {
	request := tableRequest()
	listing := replayProducerRowListing(request)
	var producers []string
	for _, unit := range listing {
		producers = append(producers, unit.Producer)
	}
	// A unit with nothing in the request has no rows to list.
	if want := []string{"first", "handoff", "last"}; !reflect.DeepEqual(producers, want) {
		t.Fatalf("producers listed %q, want %q", producers, want)
	}
	byName := map[string]agent.DynamicContextUnit{}
	for _, unit := range request.DynamicUnits {
		byName[unit.Unit] = unit
	}
	for _, unit := range listing {
		if got := strings.Join(unit.Rows, "\n"); got != byName[unit.Producer].Text {
			t.Errorf("the rows of %s do not join back into the unit", unit.Producer)
		}
		if got := strings.Join(unit.ExpandedRows, "\n"); got != byName[unit.Producer].Expanded {
			t.Errorf("the expanded rows of %s do not join back into its longer form", unit.Producer)
		}
	}
	if listing[1].Form != replayUnitShorter || len(listing[1].ExpandedRows) == 0 || len(listing[0].ExpandedRows) != 0 {
		t.Fatalf("only the unit carried in a shorter form lists the rows of its longer one: %+v", listing)
	}

	// Rows are counted as a multiset: a row stands for one counterpart.
	if got := replayRowsMissing([]string{"a", "a", "b", "c"}, []string{"a", "c", "d"}); got != 2 {
		t.Fatalf("of a, a, b, c the rows a and b have no counterpart in a, c, d; counted %d", got)
	}
	if got := replayRowsMissing(listing[1].ExpandedRows, listing[1].Rows); got != 2 {
		t.Fatalf("the longer form of the handoff has two rows the shorter one lacks, counted %d", got)
	}
	if got := replayRowsMissing(nil, []string{"a"}); got != 0 {
		t.Fatalf("no rows wanted, none missing; counted %d", got)
	}
}

func TestReplayWireBodyIsWhatTheChatAdapterWrites(t *testing.T) {
	request := tableRequest()
	decode := func(wire replayWireRequest) (map[string]json.RawMessage, int) {
		t.Helper()
		body, err := replayWireBody(wire, request.Messages, request.Tools)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(body, &fields); err != nil {
			t.Fatalf("wire body is not a JSON object: %v", err)
		}
		return fields, len(body)
	}
	fields, plainBytes := decode(replayWireRequest{Model: "recorded-model", ToolChoice: replayFinalizerFirstToolChoice})
	if string(fields["model"]) != `"recorded-model"` || string(fields["tool_choice"]) != `"required"` {
		t.Fatalf("the body names the recorded model and the tool choice: model=%s tool_choice=%s", fields["model"], fields["tool_choice"])
	}
	if _, ok := fields["max_tokens"]; ok {
		t.Fatal("an adapter that declares no output cap writes none")
	}
	if _, ok := fields["stream"]; ok {
		t.Fatal("a run that did not stream does not ask for a stream")
	}
	var messages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(fields["messages"], &messages); err != nil || len(messages) != len(request.Messages) {
		t.Fatalf("the body carries the request's messages: %d of %d (%v)", len(messages), len(request.Messages), err)
	}
	for i, m := range messages {
		if m.Role != request.Messages[i].Role || m.Content != request.Messages[i].Content {
			t.Fatalf("message %d of the body is not message %d of the request", i, i)
		}
	}
	var tools []json.RawMessage
	if err := json.Unmarshal(fields["tools"], &tools); err != nil || len(tools) != len(request.Tools) {
		t.Fatalf("the body carries the request's tools: %d of %d (%v)", len(tools), len(request.Tools), err)
	}
	// The body frames what the guard counts, so it is the larger of the two.
	if plainBytes <= request.ContentBytes {
		t.Fatalf("a body of %d bytes cannot carry %d bytes of content", plainBytes, request.ContentBytes)
	}

	capped, cappedBytes := decode(replayWireRequest{Model: "recorded-model", ToolChoice: replayFinalizerFirstToolChoice, OutputCapTokens: 8192, Stream: true})
	if string(capped["max_tokens"]) != "8192" || string(capped["stream"]) != "true" {
		t.Fatalf("a declared output cap and a streamed run are in the body: max_tokens=%s stream=%s", capped["max_tokens"], capped["stream"])
	}
	if want := plainBytes + len(`,"max_tokens":8192`) + len(`,"stream":true`); cappedBytes != want {
		t.Fatalf("the two fields are all that differs: %d bytes, want %d", cappedBytes, want)
	}
}

func gateRun(label string, gates bool, content, allocation int, rule replayGateFloorRule) replayGateRun {
	run := replayGateRun{Entry: "entry", State: "state", Label: label, Gates: gates, Run: 1, WindowTokens: 200000,
		AllocationBytes: allocation, ContentBytes: content, MarginBytes: allocation - content, Refused: content > allocation,
		VariantKey: "0123456789abcdef", MaskedSHA256: strings.Repeat("0", 64), MaskedSortedSHA256: strings.Repeat("1", 64)}
	run.FloorBytes = rule.bytes(allocation, label == replayStateScripted)
	run.MinimalContentBytes, run.MinimalMarginBytes = content, allocation-content
	run.MeetsFloor = run.MinimalMarginBytes >= run.FloorBytes
	return run
}

func TestReplayGateIsRedForEveryGatingRunBelowTheFloor(t *testing.T) {
	rule := replayGateFloorRule{AllocationPermille: 30, ScriptedGapBytes: 5000}
	runs := []replayGateRun{
		gateRun(replayStateReal, true, 679000, 700000, rule),     // margin 21,000: exactly the floor
		gateRun(replayStateReal, true, 679001, 700000, rule),     // one byte short
		gateRun(replayStateReal, true, 754418, 700000, rule),     // refused
		gateRun(replayStateReal, false, 754418, 700000, rule),    // reported only
		gateRun(replayStateScripted, true, 674000, 700000, rule), // margin 26,000: exactly the scripted floor
		gateRun(replayStateScripted, true, 679000, 700000, rule), // meets the recorded floor, not the scripted one
	}
	failures := replayGateFailures(runs, 3)
	if len(failures) != 3 {
		t.Fatalf("three gating runs are below their floor, the gate reports %d:\n%s", len(failures), strings.Join(failures, "\n"))
	}
	for i, want := range []string{"guard content=679001", "guard content=754418 (refused)", "[scripted]"} {
		if !strings.Contains(failures[i], want) || !strings.Contains(failures[i], "BELOW the floor") {
			t.Errorf("failure %d must report %q below the floor: %s", i, want, failures[i])
		}
	}
	// A scripted state says so in every line that reports it, whatever the
	// verdict; an entry that does not gate is reported without one.
	for _, run := range runs {
		line := run.line(3)
		if !strings.HasPrefix(line, "["+run.Label+"] ") {
			t.Errorf("a report line opens with the label of its state: %s", line)
		}
		if !run.Gates && (strings.Contains(line, "BELOW") || strings.Contains(line, "MEETS")) {
			t.Errorf("an entry that does not gate is reported without a verdict: %s", line)
		}
	}
	if line := runs[0].line(3); !strings.Contains(line, "MEETS the floor") || !strings.Contains(line, "margin=21000 floor=21000") {
		t.Errorf("a run at exactly the floor meets it: %s", line)
	}
}

func TestReplayMaskedDigestsTellAnotherOrderFromOtherRows(t *testing.T) {
	side := replayMaskSide{RecordedRoot: "/recorded/run", ReplayRoot: "/replayed/run"}
	dump := func(rows []string, enum string) replayRequestDump {
		return replayRequestDump{
			Messages: []llm.Message{{Role: "user", Content: strings.Join(rows, "\n")}},
			Tools:    []replayDumpTool{{Name: "emit", Description: "answers", Parameters: `{"enum":[` + enum + `]}`}},
		}
	}
	id := func(digit string) string { return "trace_query:publication-" + strings.Repeat(digit, 64) }
	base := []string{"row one " + id("a"), "row two at /replayed/run/work", "row three"}
	masked, sorted := replayMaskedDigests(dump(base, `"x","y"`), side)

	// Fields the masks name do not move either digest.
	otherRun := []string{"row one " + id("b"), "row two at /recorded/run/work", "row three"}
	if m, s := replayMaskedDigests(dump(otherRun, `"x","y"`), side); m != masked || s != sorted {
		t.Fatal("two requests that differ only in masked fields must share both digests")
	}
	// The same rows in another order keep the sorted digest alone.
	reordered := []string{base[2], base[0], base[1]}
	if m, s := replayMaskedDigests(dump(reordered, `"y","x"`), side); m == masked || s != sorted {
		t.Fatalf("the same rows in another order differ in the masked digest (same=%v) and agree in the sorted one (same=%v)", m == masked, s == sorted)
	}
	// Another row moves both.
	changed := []string{base[0], base[1], "row three, changed"}
	if m, s := replayMaskedDigests(dump(changed, `"x","y"`), side); m == masked || s == sorted {
		t.Fatal("a request with another row must differ in both digests")
	}
	if m, s := replayMaskedDigests(dump(base, `"x","z"`), side); m == masked || s == sorted {
		t.Fatal("a request with another schema element must differ in both digests")
	}
}

func TestReplayGateGapIsMeasuredAtBothEndsOfTheSpread(t *testing.T) {
	rule := replayGateFloorRule{AllocationPermille: 30}
	live := []replayGateRun{gateRun(replayStateReal, true, 754000, 700000, rule), gateRun(replayStateReal, true, 754418, 700000, rule), gateRun(replayStateReal, true, 754100, 700000, rule)}
	scripted := []replayGateRun{gateRun(replayStateScripted, false, 730100, 700000, rule), gateRun(replayStateScripted, false, 730000, 700000, rule), gateRun(replayStateScripted, false, 730050, 700000, rule)}
	widest, narrowest := replayGateGap(live, scripted)
	if widest != 24418 || narrowest != 23900 {
		t.Fatalf("the widest gap is the largest live request less the smallest scripted one (24,418) and the narrowest the smallest less the largest (23,900); got %d and %d", widest, narrowest)
	}
}

func TestReplayBuildsEveryGroupOnlyWhenAskedTo(t *testing.T) {
	state := testReplayState(t, t.TempDir())
	state.DynamicContextCut = &replayDynamicContextCut{Unit: "narrative", Deferred: true}
	if got := replayEffectiveCut(state, replayInputs{}); got != state.DynamicContextCut {
		t.Fatalf("a replay follows the recorded dispatch to where it ran out of its budget, got %+v", got)
	}
	if got := replayEffectiveCut(state, replayInputs{EveryGroupBuilt: true}); got != nil {
		t.Fatalf("a replay asked for every group passes its budget nowhere, got %+v", got)
	}
	state.DynamicContextCut = nil
	if got := replayEffectiveCut(state, replayInputs{}); got != nil {
		t.Fatalf("a recorded dispatch that stayed within its budget has no cut, got %+v", got)
	}
}

func TestReplayKeepsTheFirstRequestTheGuardMeasured(t *testing.T) {
	run := newReplayRun(testReplayState(t, t.TempDir()), types.AgentFinalizer)
	run.observeFinalizerRequest(agent.FinalizerRequest{ContentBytes: 755643, Refused: true})
	run.observeFinalizerRequest(agent.FinalizerRequest{ContentBytes: 358329})
	if got := run.finalizerRequest; got == nil || got.ContentBytes != 755643 || !got.Refused {
		t.Fatalf("a refused first request followed by another dispatch is still the first request, got %+v", got)
	}
}

func TestReplayGateRefusesAStateListedUnderAnotherLabel(t *testing.T) {
	state := testReplayState(t, t.TempDir())
	state.Label = replayStateScripted
	if err := replayGateEntryState(replayGateEntry{Name: "entry", State: "rules", Label: replayStateScripted}, state); err != nil {
		t.Fatalf("a state listed under its own label is the listed state: %v", err)
	}
	// A script replayed as a recording would be held to the smaller floor.
	err := replayGateEntryState(replayGateEntry{Name: "entry", State: "rules", Label: replayStateReal}, state)
	if err == nil || !strings.Contains(err.Error(), replayStateScripted) || !strings.Contains(err.Error(), "rules") {
		t.Fatalf("a scripted state listed as a recording must be refused by name, got %v", err)
	}
}

func TestReplayGateFailsWhenTheFloorHoldsLessThanTheMeasuredGap(t *testing.T) {
	entry := replayGateEntry{Name: "script", GapOver: "recording"}
	rule := replayGateFloorRule{AllocationPermille: 30, ScriptedGapBytes: 24000}
	live := []replayGateRun{gateRun(replayStateReal, true, 754418, 700000, rule), gateRun(replayStateReal, true, 754100, 700000, rule)}
	scripted := []replayGateRun{gateRun(replayStateScripted, false, 730000, 700000, rule), gateRun(replayStateScripted, false, 730100, 700000, rule)}
	// The widest gap, 24,418, is above what the floor holds and the
	// narrowest, 24,000, is not: the runs of one state differ by that much
	// among themselves, so this is no gap the floor fails to hold.
	line, failed := replayGateGapCheck(rule.ScriptedGapBytes, entry, live, scripted)
	if failed || !strings.Contains(line, "is 24418 bytes") || !strings.Contains(line, "the smallest less the largest 24000") || !strings.Contains(line, "measured at 24000") {
		t.Fatalf("a floor that holds the narrowest measured gap is enough, and the line reports both ends: failed=%v %s", failed, line)
	}
	rule.ScriptedGapBytes--
	if line, failed := replayGateGapCheck(rule.ScriptedGapBytes, entry, live, scripted); !failed || !strings.Contains(line, "recording") || !strings.Contains(line, "script") {
		t.Fatalf("a floor that holds one byte less than even the narrowest gap must fail and name both entries: failed=%v %s", failed, line)
	}
	// Entries replayed by different processes cannot be compared here, and
	// the line says so instead of reporting a gap nobody measured.
	if line, failed := replayGateGapCheck(rule.ScriptedGapBytes, entry, nil, scripted); failed || !strings.Contains(line, "not both measured") {
		t.Fatalf("a gap that was not measured is reported as such: failed=%v %s", failed, line)
	}
	if line, failed := replayGateGapCheck(rule.ScriptedGapBytes, entry, live, nil); failed || !strings.Contains(line, "not both measured") {
		t.Fatalf("a gap that was not measured is reported as such: failed=%v %s", failed, line)
	}
}

func TestReplayGateMeasuresTheRequestOfTheComposedFinalizer(t *testing.T) {
	state := testReplayState(t, t.TempDir())
	state.Label = replayStateScripted
	state.Run.Stream = true
	replay := newReplayRun(state, types.AgentFinalizer)
	request := composedFinalizerRequest(t, replay)
	sent := replayOutcome{FinalizerRequest: &request, FinalizerToolChoice: replay.finalizerToolChoice, Ended: true}
	entry := replayGateEntry{Name: "entry", State: "rules", Label: replayStateScripted, Gates: true}
	margin := 700000 - request.ContentBytes
	// A floor of exactly the free bytes: no share of the allocation, and a
	// gap as large as the margin of this request.
	atTheFloor := replayGateFloorRule{ScriptedGapBytes: margin}

	run, err := replayGateMeasure(entry, state, sent, replayMaskSide{}, atTheFloor)
	if err != nil {
		t.Fatal(err)
	}
	if run.AllocationBytes != 700000 || run.ContentBytes != request.ContentBytes || run.MarginBytes != margin || run.Refused {
		t.Fatalf("the run reports the dispatch's allocation and the guard's measure: %+v", run)
	}
	if run.FloorBytes != margin || !run.MeetsFloor {
		t.Fatalf("a margin of exactly the floor meets it: margin %d floor %d meets %v", run.MarginBytes, run.FloorBytes, run.MeetsFloor)
	}
	if short, err := replayGateMeasure(entry, state, sent, replayMaskSide{}, replayGateFloorRule{ScriptedGapBytes: margin + 1}); err != nil || short.MeetsFloor {
		t.Fatalf("a margin one byte under the floor does not meet it: meets=%v err=%v", short.MeetsFloor, err)
	}
	// The gap is part of the floor of a scripted state only.
	recorded := *state
	recorded.Label = replayStateReal
	if real, err := replayGateMeasure(replayGateEntry{Name: "entry", Label: replayStateReal, Gates: true}, &recorded, sent, replayMaskSide{}, replayGateFloorRule{AllocationPermille: 30, ScriptedGapBytes: margin}); err != nil || real.FloorBytes != 21000 {
		t.Fatalf("a recorded state keeps three percent of its allocation free and no gap: floor %d err %v", real.FloorBytes, err)
	}
	total := 0
	for _, row := range run.Table {
		total += row.Bytes
	}
	if total != run.ContentBytes || run.VariantKey != replayVariantKey(run.Table) {
		t.Fatalf("the run carries the byte table of its request: %d bytes of %d", total, run.ContentBytes)
	}
	body, err := replayWireBody(replayWireRequest{Model: state.Run.Model, Stream: true, ToolChoice: replayFinalizerFirstToolChoice}, request.Messages, request.Tools)
	if err != nil || run.WireBodyBytes != len(body) || run.WireToolChoice != replayFinalizerFirstToolChoice {
		t.Fatalf("the run reports the body the chat adapter writes for the recorded model and stream setting: %d, want %d (%v)", run.WireBodyBytes, len(body), err)
	}
	// Nothing of this request has two forms, so it is its own expanded form.
	if run.UnitsInShorterForm != 0 || run.PlannedSHA256 != run.ExpandedSHA256 || run.ExpandedContentBytes != run.ContentBytes {
		t.Fatalf("a request with no unit in a shorter form is its own expanded request: %+v", run)
	}
	if run.MinWindowTokensToBeSent != replayMinWindowTokens(run.ContentBytes, 0) || run.MaxOutputCapTokensToBeSent != replayMaxOutputCapTokens(200000, run.ContentBytes) ||
		run.MinWindowTokensForFloor != replayMinWindowTokens(atTheFloor.neededAllocation(run.ContentBytes, true), 0) {
		t.Fatalf("the run reports the window and output cap its request needs: %+v", run)
	}

	fails := func(name, want string, change func(*replayGateEntry, *replayState, *replayOutcome)) {
		t.Helper()
		e, s, o := entry, *state, sent
		copied := *o.FinalizerRequest
		copied.DynamicUnits = append([]agent.DynamicContextUnit(nil), copied.DynamicUnits...)
		o.FinalizerRequest = &copied
		change(&e, &s, &o)
		if _, err := replayGateMeasure(e, &s, o, replayMaskSide{}, atTheFloor); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want an error containing %q, got %v", name, want, err)
		}
	}
	fails("a replay that left the recording", "model turn", func(_ *replayGateEntry, s *replayState, o *replayOutcome) {
		o.Divergence = &replayDivergence{State: s.Name, Agent: types.AgentExplorer, Turn: 3}
	})
	fails("a replay that reached no finalizer", "no finalizer request", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		o.FinalizerRequest = nil
	})
	fails("an allocation that is not the adapter's", "the gate's arithmetic gives", func(_ *replayGateEntry, s *replayState, _ *replayOutcome) {
		s.Run.ContextWindowTokens = 100000
	})
	fails("an output cap the dispatch did not plan with", "the gate's arithmetic gives", func(e *replayGateEntry, _ *replayState, _ *replayOutcome) {
		e.FinalizerOutputCapTokens = 8192
	})
	fails("a receipt of another sizing", "does not state the sizing", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		o.FinalizerRequest.Receipt = json.RawMessage(strings.Replace(string(o.FinalizerRequest.Receipt), `"window_derived_bytes":800000`, `"window_derived_bytes":800001`, 1))
	})
	fails("a receipt of another allocation", "does not state the sizing", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		o.FinalizerRequest.Receipt = json.RawMessage(strings.Replace(string(o.FinalizerRequest.Receipt), `"request_allocation_bytes":700000`, `"request_allocation_bytes":700001`, 1))
	})
	fails("a receipt that knows an output cap the adapter did not declare", "does not state the sizing", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		o.FinalizerRequest.Receipt = json.RawMessage(strings.Replace(string(o.FinalizerRequest.Receipt), `"output_known":false`, `"output_known":true`, 1))
	})
	fails("a refusal of a request that fits", "refused=true", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		o.FinalizerRequest.Refused = true
	})
	fails("a first request sent under another tool choice", "tool choice", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		o.FinalizerToolChoice = "auto"
	})
	firstWithText := -1
	for i, unit := range request.DynamicUnits {
		if unit.Text != "" {
			firstWithText = i
			break
		}
	}
	if firstWithText < 0 {
		t.Fatal("the composed finalizer built no unit with text, so the shorter-form arms have nothing to change")
	}
	fails("a shorter form the receipt does not report", "the receipt reports 0 and 0", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		o.FinalizerRequest.DynamicUnits[firstWithText].Expanded = o.FinalizerRequest.DynamicUnits[firstWithText].Text + "more\n"
	})
	// The receipt is held to the count and to the bytes, each for itself, and
	// two forms that are one text are not two forms.
	receiptWith := func(o *replayOutcome, groups, saved int) {
		var fields map[string]any
		if err := json.Unmarshal(o.FinalizerRequest.Receipt, &fields); err != nil {
			t.Fatal(err)
		}
		fields["equivalent_groups_compacted"], fields["equivalent_bytes_saved"] = groups, saved
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		o.FinalizerRequest.Receipt = body
	}
	// The receipt names its sizing, is closed on the request its guard
	// measured, and states the wire body the adapter writes for it.
	receiptEdit := func(o *replayOutcome, edit func(map[string]any)) {
		var fields map[string]any
		if err := json.Unmarshal(o.FinalizerRequest.Receipt, &fields); err != nil {
			t.Fatal(err)
		}
		edit(fields)
		body, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		o.FinalizerRequest.Receipt = body
	}
	bump := func(key string) func(map[string]any) {
		return func(f map[string]any) { f[key] = f[key].(float64) + 1 }
	}
	for _, arm := range []struct {
		name, want string
		edit       func(map[string]any)
	}{
		{"a receipt that names no window", "does not name the sizing", func(f map[string]any) { delete(f, "window_tokens") }},
		{"a receipt that names another window", "does not name the sizing", bump("window_tokens")},
		{"a receipt that names another output cap", "does not name the sizing", bump("output_tokens")},
		{"a receipt that counts another token size", "does not name the sizing", bump("bytes_per_token")},
		{"a receipt not closed at the guard", "is not closed on the request", func(f map[string]any) { delete(f, "guard_request_bytes") }},
		{"a receipt closed on another request", "is not closed on the request", bump("guard_request_bytes")},
		{"a receipt whose post-plan bytes do not add up", "is not closed on the request", bump("post_plan_bytes")},
		{"a receipt with another guard schema", "is not closed on the request", bump("guard_schema_bytes")},
		{"a receipt without a plan", "is not closed on the request", func(f map[string]any) { delete(f, "planned_request_bytes") }},
		{"a receipt stating another wire body", "states a wire body", bump("wire_body_bytes")},
		{"a sent request whose receipt states no wire body", "states a wire body", func(f map[string]any) { delete(f, "wire_body_bytes") }},
		{"a receipt that states another smallest form", "does not state the smallest form", bump("minimal_request_bytes")},
		{"a receipt that states no smallest form", "does not state the smallest form", func(f map[string]any) { delete(f, "minimal_request_bytes") }},
		{"a receipt that states another headroom", "does not state the smallest form", bump("headroom_bytes")},
		{"a receipt whose smallest form and headroom agree but are not the minimal dump's", "does not state the smallest form", func(f map[string]any) {
			f["minimal_request_bytes"] = f["minimal_request_bytes"].(float64) + 1
			f["headroom_bytes"] = f["headroom_bytes"].(float64) - 1
		}},
		{"a receipt that states another floor", "the gate's floor is", bump("floor_bytes")},
		{"a receipt that states no schema of the chosen request", "does not state the schema of the request the plan chose", func(f map[string]any) { delete(f, "planned_schema_bytes") }},
	} {
		fails(arm.name, arm.want, func(_ *replayGateEntry, _ *replayState, o *replayOutcome) { receiptEdit(o, arm.edit) })
	}
	if !run.PlannedIsGuarded || !run.ChargedSchemaIsGuarded || run.PlannedRequestBytes != run.ContentBytes || run.PlannedSchemaBytes != run.GuardSchemaBytes {
		t.Fatalf("the composed finalizer's guard measures the planned request with the charged schema: %+v", run)
	}
	fails("a longer form of the same length the receipt does not count", "the receipt reports 0 and 0", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		text := o.FinalizerRequest.DynamicUnits[firstWithText].Text
		o.FinalizerRequest.DynamicUnits[firstWithText].Expanded = strings.Repeat("x", len(text))
	})
	fails("a shorter form that saves more than the receipt reports", "the receipt reports 1 and 4", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		o.FinalizerRequest.DynamicUnits[firstWithText].Expanded = o.FinalizerRequest.DynamicUnits[firstWithText].Text + "more\n"
		receiptWith(o, 1, 4)
	})
	fails("two forms of one unit that are the same text", "planned and expanded request equal=true with 1 unit(s) in a shorter form", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		o.FinalizerRequest.DynamicUnits[firstWithText].Expanded = o.FinalizerRequest.DynamicUnits[firstWithText].Text
		receiptWith(o, 1, 0)
	})
	// A unit in a shorter form that the receipt reports to the byte is the
	// request as planned, and its expanded form is longer by what was saved.
	reported, ro := entry, sent
	withForms := *ro.FinalizerRequest
	withForms.DynamicUnits = append([]agent.DynamicContextUnit(nil), withForms.DynamicUnits...)
	ro.FinalizerRequest = &withForms
	withForms.DynamicUnits[firstWithText].Expanded = withForms.DynamicUnits[firstWithText].Text + "more\n"
	receiptWith(&ro, 1, 5)
	if run, err := replayGateMeasure(reported, state, ro, replayMaskSide{}, atTheFloor); err != nil || run.UnitsInShorterForm != 1 || run.ExpandedContentBytes != run.ContentBytes+5 || run.PlannedSHA256 == run.ExpandedSHA256 {
		t.Fatalf("a shorter form the receipt reports is measured with its expanded request: %+v (%v)", run, err)
	}
	// The floor is held by the smallest registered form: a request whose
	// planned margin is under the floor meets it when the shorter form one
	// of its units registered leaves the floor free.
	smallest, so := entry, sent
	withShorter := *so.FinalizerRequest
	withShorter.DynamicUnits = append([]agent.DynamicContextUnit(nil), withShorter.DynamicUnits...)
	so.FinalizerRequest = &withShorter
	text := withShorter.DynamicUnits[firstWithText].Text
	withShorter.DynamicUnits[firstWithText].Shorter = text[:len(text)-5]
	receiptEdit(&so, func(f map[string]any) {
		f["minimal_request_bytes"] = f["minimal_request_bytes"].(float64) - 5
		f["headroom_bytes"] = f["headroom_bytes"].(float64) + 5
	})
	if run, err := replayGateMeasure(smallest, state, so, replayMaskSide{}, replayGateFloorRule{ScriptedGapBytes: margin + 3}); err != nil ||
		run.MinimalContentBytes != run.ContentBytes-5 || run.MinimalMarginBytes != margin+5 || !run.MeetsFloor || run.UnitsWithShorterUnused != 1 {
		t.Fatalf("the floor is held by the request in its smallest form: %+v (%v)", run, err)
	}
	if run, err := replayGateMeasure(smallest, state, so, replayMaskSide{}, replayGateFloorRule{ScriptedGapBytes: margin + 6}); err != nil || run.MeetsFloor {
		t.Fatalf("a smallest form one byte short of the floor does not meet it: %+v (%v)", run, err)
	}
	fails("a unit not built that the receipt does not report", "were not built and the receipt reports 0", func(_ *replayGateEntry, _ *replayState, o *replayOutcome) {
		for i, unit := range o.FinalizerRequest.DynamicUnits {
			if unit.Text == "" {
				o.FinalizerRequest.DynamicUnits[i].NotBuilt = true
				return
			}
		}
		t.Fatal("the composed finalizer left no unit empty")
	})
	// A unit the dispatch did not build is part of a request as recorded, and
	// of no other entry: those are the request production plans.
	lost := func(e *replayGateEntry, o *replayOutcome) {
		for i, unit := range o.FinalizerRequest.DynamicUnits {
			if unit.Text == "" {
				o.FinalizerRequest.DynamicUnits[i].NotBuilt = true
				break
			}
		}
		o.FinalizerRequest.Receipt = json.RawMessage(strings.Replace(string(o.FinalizerRequest.Receipt), `"dynamic_groups_not_executed":0`, `"dynamic_groups_not_executed":1`, 1))
	}
	fails("a unit not built in the request production plans", "every group built", func(e *replayGateEntry, _ *replayState, o *replayOutcome) {
		lost(e, o)
	})
	asRecorded, o := entry, sent
	copied := *o.FinalizerRequest
	copied.DynamicUnits = append([]agent.DynamicContextUnit(nil), copied.DynamicUnits...)
	o.FinalizerRequest = &copied
	asRecorded.AsRecorded = true
	lost(&asRecorded, &o)
	if run, err := replayGateMeasure(asRecorded, state, o, replayMaskSide{}, atTheFloor); err != nil || run.UnitsNotBuilt != 1 {
		t.Fatalf("the request as recorded may lack a unit its dispatch did not build: not built %d, err %v", run.UnitsNotBuilt, err)
	}
}

func TestReplayFidelityComparesRecordingsAndLeavesScriptsToTheGate(t *testing.T) {
	statesDir := t.TempDir()
	put := func(name string, scripted bool) {
		state := testReplayState(t, t.TempDir())
		state.Name = name
		if scripted {
			state.Label = replayStateScripted
			state.Scripted = &replayScriptedDerivation{Donor: "recorded", DonorStateSHA256: strings.Repeat("a", 64), Rule: "transposed by thread and window"}
		}
		dir := filepath.Join(statesDir, name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeReplayState(t, dir, state)
	}
	put("recorded", false)
	put("script", true)

	recorded, scripted, err := replayFidelityStates(statesDir, nil)
	if err != nil || !reflect.DeepEqual(recorded, []string{"recorded"}) || !reflect.DeepEqual(scripted, []string{"script"}) {
		t.Fatalf("a directory of both kinds is compared for its recordings, and its scripts are reported apart: %v %v (%v)", recorded, scripted, err)
	}
	if recorded, _, err := replayFidelityStates(statesDir, []string{"recorded"}); err != nil || len(recorded) != 1 {
		t.Fatalf("a recording asked for by name is compared: %v (%v)", recorded, err)
	}
	// Comparing a script with its donor's recording would report the
	// adaptation as a defect of the code.
	if _, _, err := replayFidelityStates(statesDir, []string{"script"}); err == nil || !strings.Contains(err.Error(), "scripted") {
		t.Fatalf("a scripted state asked for by name must be refused, got %v", err)
	}
	if _, _, err := replayFidelityStates(statesDir, []string{"absent"}); err == nil {
		t.Fatal("a state asked for by name that is not there must be an error")
	}
	if err := os.Remove(filepath.Join(statesDir, "script", "MANIFEST.sha256")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := replayFidelityStates(statesDir, nil); err == nil {
		t.Fatal("a directory entry that does not load must be an error, not a state left out")
	}
	if err := os.RemoveAll(filepath.Join(statesDir, "script")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(statesDir, "recorded")); err != nil {
		t.Fatal(err)
	}
	put("script", true)
	if _, _, err := replayFidelityStates(statesDir, nil); err == nil || !strings.Contains(err.Error(), "no recorded state") {
		t.Fatalf("a directory without a recording has nothing to compare, got %v", err)
	}
}

func TestReplayGateRunIsReadBackAsTheRunItWasWrittenFor(t *testing.T) {
	rule := replayGateFloorRule{AllocationPermille: 30}
	entry := replayGateEntry{Name: "entry", State: "state", Label: replayStateReal, Gates: true}
	run := gateRun(replayStateReal, true, 679001, 700000, rule)
	run.Run = 2
	run.Receipt = json.RawMessage(`{"request_allocation_bytes":700000}`)
	run.Table = []replayRequestRow{{Part: replayPartMessage, Owner: "system", Bytes: 679001, SHA256: strings.Repeat("a", 64)}}
	run.planned = replayRequestDump{Messages: []llm.Message{{Role: "system", Content: "planned"}}}
	run.expanded = replayRequestDump{Messages: []llm.Message{{Role: "system", Content: "expanded"}}}
	run.rows = []replayProducerRows{{Producer: "first", Rows: []string{"row a"}}}

	dir := t.TempDir()
	if err := replayGateWriteRun(dir, run, []byte("the replay's log")); err != nil {
		t.Fatal(err)
	}
	got, err := replayGateReadRun(dir, entry, 2)
	if err != nil {
		t.Fatalf("the run written for an entry must be read back as that run: %v", err)
	}
	want := run
	want.planned, want.expanded, want.rows = replayRequestDump{}, replayRequestDump{}, nil
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the measurements read back are not the ones written:\n got %+v\nwant %+v", got, want)
	}
	// The two requests and the rows are written beside the measurements, for
	// what is asserted on them later.
	for kind, want := range map[string]string{"planned": `"planned"`, "expanded": `"expanded"`, "producer_rows": `"row a"`} {
		body, err := os.ReadFile(replayGateRunFile(dir, 2, kind))
		if err != nil || !strings.Contains(string(body), want) {
			t.Errorf("the %s file must hold %s: %s (%v)", kind, want, body, err)
		}
	}
	if body, err := os.ReadFile(filepath.Join(dir, "run2.replay.log")); err != nil || string(body) != "the replay's log" {
		t.Errorf("the replay's log is written when given: %q (%v)", body, err)
	}

	// Measurements of another run or another entry are not this run's, and a
	// gate that took them would count a replay that was never made.
	if _, err := replayGateReadRun(dir, entry, 1); err == nil {
		t.Error("a run that was not written must not be read")
	}
	if err := os.Rename(replayGateRunFile(dir, 2, ""), replayGateRunFile(dir, 1, "")); err != nil {
		t.Fatal(err)
	}
	if _, err := replayGateReadRun(dir, entry, 1); err == nil || !strings.Contains(err.Error(), "holds run 2 of entry") {
		t.Errorf("measurements of run 2 under the name of run 1 must be refused, got %v", err)
	}
	other := entry
	other.Name = "another"
	if err := os.Rename(replayGateRunFile(dir, 1, ""), replayGateRunFile(dir, 2, "")); err != nil {
		t.Fatal(err)
	}
	if _, err := replayGateReadRun(dir, other, 2); err == nil || !strings.Contains(err.Error(), "want run 2 of another") {
		t.Errorf("measurements of another entry must be refused, got %v", err)
	}

	// Without a log none is written.
	bare := t.TempDir()
	if err := replayGateWriteRun(bare, run, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(bare, "run2.replay.log")); !os.IsNotExist(err) {
		t.Errorf("no log was given, so none is written: %v", err)
	}
}

func TestReplayGateProcessIsToldWhichReplayToMake(t *testing.T) {
	env := func(values map[string]string) func(string) string {
		return func(name string) string { return values[name] }
	}
	whole := func() map[string]string {
		return map[string]string{
			replayGateEntryEnv: "s377B", replayGateRunEnv: "2", replayGateStatesEnv: "/states",
			replayWorkBaseEnv: "/work", replayGateOutEnv: "/out", replayRunDirEnv: "r0000007",
		}
	}

	if _, started, err := replayGateChildFromEnv(env(map[string]string{replayGateStatesEnv: "/states"})); started || err != nil {
		t.Fatalf("a process the gate did not start makes no replay and is no error: started=%v err=%v", started, err)
	}
	child, started, err := replayGateChildFromEnv(env(whole()))
	if !started || err != nil {
		t.Fatalf("a process told everything makes its replay: started=%v err=%v", started, err)
	}
	if child.Entry.AsRecorded || !child.Entry.Gates || child.Entry.State != "s377B" || child.Run != 2 || child.StatesDir != "/states" || child.WorkBase != "/work" || child.OutDir != "/out" || child.RunDir != "r0000007" {
		t.Fatalf("the process must replay what it was told: %+v", child)
	}
	// What the gate adds to its environment for a replay is read back as
	// that replay.
	handed := map[string]string{replayGateStatesEnv: "/states", replayWorkBaseEnv: "/work"}
	for _, setting := range replayGateChildEnv(replayGateEntry{Name: "scrW01"}, 3, "gate0001", "/reports/scrW01") {
		name, value, _ := strings.Cut(setting, "=")
		handed[name] = value
	}
	child, started, err = replayGateChildFromEnv(env(handed))
	if !started || err != nil || child.Entry.Name != "scrW01" || child.Entry.Label != replayStateScripted || child.Run != 3 || child.RunDir != "gate0001" || child.OutDir != "/reports/scrW01" {
		t.Fatalf("the replay the gate asks for is the one its process makes: %+v started=%v err=%v", child, started, err)
	}
	// The run directory may be left to the replay to choose.
	free := whole()
	delete(free, replayRunDirEnv)
	if child, _, err := replayGateChildFromEnv(env(free)); err != nil || child.RunDir != "" {
		t.Fatalf("a replay may choose its own run directory: %+v (%v)", child, err)
	}

	for _, c := range []struct {
		want   string
		change func(map[string]string)
	}{
		{"is no entry of the gate", func(v map[string]string) { v[replayGateEntryEnv] = "s377B.unlisted" }},
		{`"two" is no run number`, func(v map[string]string) { v[replayGateRunEnv] = "two" }},
		{`"0" is no run number`, func(v map[string]string) { v[replayGateRunEnv] = "0" }},
		{`"" is no run number`, func(v map[string]string) { delete(v, replayGateRunEnv) }},
		{"must all be set", func(v map[string]string) { delete(v, replayGateStatesEnv) }},
		{"must all be set", func(v map[string]string) { delete(v, replayWorkBaseEnv) }},
		{"must all be set", func(v map[string]string) { delete(v, replayGateOutEnv) }},
	} {
		values := whole()
		c.change(values)
		_, started, err := replayGateChildFromEnv(env(values))
		if !started || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want an error holding %q from a process the gate started, got started=%v err=%v", c.want, started, err)
		}
	}
}

func TestReplayGateTakesOnlyWhatItsOwnReplayProcessMeasured(t *testing.T) {
	entry := replayGateEntry{Name: "entry", State: "state", Label: replayStateReal, Gates: true}
	stale := gateRun(replayStateReal, true, 600000, 700000, replayGateFloorRule{AllocationPermille: 30})

	// A process that ends well and leaves nothing measured nothing. What an
	// earlier gate left under the same number is not its measurement.
	quiet, err := exec.LookPath("true")
	if err != nil {
		t.Skipf("no program that ends well without doing anything: %v", err)
	}
	dir := t.TempDir()
	if err := replayGateWriteRun(dir, stale, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := replayGateRunInOwnProcess(quiet, entry, 1, "", dir); err == nil || !strings.Contains(err.Error(), "left no measurements") {
		t.Fatalf("measurements left by an earlier gate must not be taken for this run's, got %v", err)
	}

	// A process that fails is a run not measured, whatever lies there, and
	// the gate says how it ended.
	failing, err := exec.LookPath("false")
	if err != nil {
		t.Skipf("no program that fails without doing anything: %v", err)
	}
	if _, err := replayGateRunInOwnProcess(failing, entry, 1, "", dir); err == nil || !strings.Contains(err.Error(), "the replay process failed") {
		t.Fatalf("a replay process that fails must fail the run, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "run1.process.log")); err != nil {
		t.Errorf("the output of the replay process is kept beside the measurements: %v", err)
	}
}

func TestReplayGateProcessMakesTheReplayItWasStartedFor(t *testing.T) {
	// The gate starts the test binary it runs in for each replay. Here that
	// process is started for an entry whose state is not there: it must fail
	// for that reason, which shows it took the entry, the run and the
	// directories it was handed.
	t.Setenv(replayGateStatesEnv, t.TempDir())
	t.Setenv(replayWorkBaseEnv, t.TempDir())
	entry := replayGateEntries[0]
	out := t.TempDir()
	_, err := replayGateRunInOwnProcess(os.Args[0], entry, 1, "", out)
	if err == nil || !strings.Contains(err.Error(), "the replay process failed") || !strings.Contains(err.Error(), filepath.Join(entry.State, "state.json")) {
		t.Fatalf("a replay process whose state is absent must fail naming the script it could not read, got %v", err)
	}
	body, readErr := os.ReadFile(filepath.Join(out, "run1.process.log"))
	if readErr != nil || !strings.Contains(string(body), "--- FAIL: TestFinalizerFirstRequestGateRun") {
		t.Fatalf("the process must have run the replay test and failed it: %s (%v)", body, readErr)
	}
}

func TestReplayGateFailsWhenItsStatesAreAbsent(t *testing.T) {
	// The whole gate, run as it is run, over a states directory that holds
	// nothing: every entry is counted as not measured and the gate fails. A
	// gate that skipped what it could not find would be green for no reason.
	cmd := exec.Command(os.Args[0], "-test.run=^TestFinalizerFirstRequestKeepsAFloorOfItsAllocationFree$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), replayGateStatesEnv+"="+t.TempDir(), replayWorkBaseEnv+"="+t.TempDir(),
		replayGateShardEnv+"=", replayGateReportDirEnv+"=", replayGateEntryEnv+"=")
	output, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("the gate must fail when no state is there:\n%s", output)
	}
	text := string(output)
	if want := "the gate measured 0 of " + strconv.Itoa(len(replayGateEntries)) + " entries in full"; !strings.Contains(text, want) {
		t.Fatalf("the gate must count every entry as not measured (%q):\n%s", want, text)
	}
	for _, entry := range replayGateEntries {
		if want := entry.Name + " 0 of " + strconv.Itoa(replayGateRunsPerState); !strings.Contains(text, want) {
			t.Errorf("the count must name %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "--- SKIP") {
		t.Errorf("nothing is skipped once the states directory is given:\n%s", text)
	}
}

func TestReplayTailIsTheEndOfTheOutputByWholeLines(t *testing.T) {
	if got := replayTail("  one\ntwo\n", 100); got != "one\ntwo" {
		t.Fatalf("output shorter than the limit is repeated whole, got %q", got)
	}
	if got := replayTail("first line\nsecond line\nthird line\n", 16); got != "third line" {
		t.Fatalf("longer output is cut to its last whole lines, got %q", got)
	}
	// One line longer than the limit has no line start to cut at; its end is
	// kept, without half a character at the cut.
	if got := replayTail(strings.Repeat("界", 10), 7); got != "界界" {
		t.Fatalf("a single long line keeps its end in whole characters, got %q", got)
	}
}

func TestReplayGateSpreadCountsTheVariantsOfAnEntry(t *testing.T) {
	rule := replayGateFloorRule{AllocationPermille: 30}
	runs := []replayGateRun{
		gateRun(replayStateScripted, true, 755443, 700000, rule),
		gateRun(replayStateScripted, true, 755366, 700000, rule),
		gateRun(replayStateScripted, true, 755442, 700000, rule),
	}
	// Three sizes and two shapes, and no two of the three requests the same
	// even once the fields that name the run are masked.
	runs[1].VariantKey = "fedcba9876543210"
	runs[1].MaskedSHA256 = strings.Repeat("2", 64)
	runs[2].MaskedSHA256 = strings.Repeat("3", 64)
	line := replayGateSpread(runs)
	for _, want := range []string{"[scripted] entry: 3 run(s)", "guard content 755366..755443 bytes (spread 77)", "2 structural variant(s) (0123456789abcdef, fedcba9876543210)", "3 distinct request(s) after masks"} {
		if !strings.Contains(line, want) {
			t.Errorf("the spread of an entry must report %q: %s", want, line)
		}
	}
	if line := replayGateSpread(runs[:1]); !strings.Contains(line, "(spread 0), 1 structural variant(s) (0123456789abcdef), 1 distinct request(s) after masks") {
		t.Errorf("one run is one request: %s", line)
	}
}

func TestReplayGatePassIsRedForWhatItCouldNotMeasureAndWhatFallsBelowTheFloor(t *testing.T) {
	statesDir := t.TempDir()
	for name, label := range map[string]string{"rec": replayStateReal, "script": replayStateScripted} {
		state := testReplayState(t, t.TempDir())
		state.Name, state.Label = name, label
		if label == replayStateScripted {
			state.Scripted = &replayScriptedDerivation{Donor: "rec", DonorStateSHA256: strings.Repeat("a", 64), Rule: "transposed by thread and window"}
		}
		dir := filepath.Join(statesDir, name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeReplayState(t, dir, state)
	}
	recorded := replayGateEntry{Name: "rec", State: "rec", Label: replayStateReal, Gates: true}
	script := replayGateEntry{Name: "script", State: "script", Label: replayStateScripted, Gates: true, GapOver: "rec"}
	rule := replayGateFloorRule{AllocationPermille: 30, ScriptedGapBytes: 100}

	type pass struct {
		failures  []string
		lines     []string
		calls     []string
		outDirs   map[string]string
		reportDir string
	}
	// sizes are the guard bytes of each run of each entry; a size of zero is
	// a replay that fails.
	gate := func(entries []replayGateEntry, sizes map[string][]int, change func(*replayGatePlan)) pass {
		t.Helper()
		p := pass{outDirs: map[string]string{}, reportDir: t.TempDir()}
		plan := replayGatePlan{Entries: entries, StatesDir: statesDir, ReportDir: p.reportDir, TempDir: t.TempDir, Runs: 3, Floor: rule,
			Replay: func(entry replayGateEntry, n int, runDir, outDir string) (replayGateRun, error) {
				p.calls = append(p.calls, fmt.Sprintf("%s %d %q", entry.Name, n, runDir))
				if outDir == "" || (p.outDirs[entry.Name] != "" && p.outDirs[entry.Name] != outDir) {
					t.Fatalf("every run of %s is written to one directory, got %q after %q", entry.Name, outDir, p.outDirs[entry.Name])
				}
				p.outDirs[entry.Name] = outDir
				size := sizes[entry.Name][n-1]
				if size == 0 {
					return replayGateRun{}, fmt.Errorf("%s run %d: the replay process failed", entry.Name, n)
				}
				run := gateRun(entry.Label, entry.Gates, size, 700000, rule)
				run.Entry, run.Run, run.RunDirectory = entry.Name, n, "/work/gate0007"
				run.PlannedSHA256 = fmt.Sprintf("%064d", size)
				return run, replayGateWriteRun(outDir, run, nil)
			},
			Logf: func(format string, args ...any) { p.lines = append(p.lines, fmt.Sprintf(format, args...)) },
		}
		if change != nil {
			change(&plan)
		}
		p.failures = replayGate(plan)
		return p
	}
	has := func(list []string, want string) bool {
		for _, item := range list {
			if strings.Contains(item, want) {
				return true
			}
		}
		return false
	}
	both := []replayGateEntry{recorded, script}

	// Green: every run measured and above its floor, the gap within what the
	// floor holds.
	green := gate(both, map[string][]int{"rec": {600000, 600000, 600010}, "script": {600000, 600000, 600000}}, nil)
	if len(green.failures) != 0 {
		t.Fatalf("a gate whose every run meets its floor is green, got:\n%s", strings.Join(green.failures, "\n"))
	}
	// The first replay of an entry chooses the run directory and the later
	// ones are made in a directory of the same name.
	if want := []string{`rec 1 ""`, `rec 2 "gate0007"`, `rec 3 "gate0007"`, `script 1 ""`, `script 2 "gate0007"`, `script 3 "gate0007"`}; !reflect.DeepEqual(green.calls, want) {
		t.Fatalf("replays asked for:\n%v\nwant\n%v", green.calls, want)
	}
	var written struct {
		Entry replayGateEntry `json:"entry"`
		Runs  []replayGateRun `json:"runs"`
	}
	body, err := os.ReadFile(filepath.Join(green.reportDir, "rec", "runs.json"))
	if err != nil {
		t.Fatalf("each entry is reported in its directory under the report directory: %v", err)
	}
	if err := json.Unmarshal(body, &written); err != nil || written.Entry.Name != "rec" || len(written.Runs) != 3 || written.Runs[2].ContentBytes != 600010 {
		t.Fatalf("the report of an entry holds its runs: %+v (%v)", written, err)
	}
	// A request is kept written out once per distinct content.
	for file, kept := range map[string]bool{"run1.planned.json": true, "run2.planned.json": false, "run2.expanded.json": false, "run2.producer_rows.json": false, "run3.planned.json": true, "run2.json": true} {
		_, err := os.Stat(filepath.Join(green.reportDir, "rec", file))
		if kept != (err == nil) {
			t.Errorf("%s kept=%v, want %v", file, err == nil, kept)
		}
	}
	for _, want := range []string{"[real] rec run 2/3", "[scripted] script run 3/3", "[real] rec: 3 run(s), guard content 600000..600010 bytes (spread 10)", "live-over-scripted gap: the largest request of rec less the smallest of script is 10 bytes"} {
		if !has(green.lines, want) {
			t.Errorf("the gate must report %q, got:\n%s", want, strings.Join(green.lines, "\n"))
		}
	}

	// Red: one gating run below its floor.
	below := gate(both, map[string][]int{"rec": {600000, 679001, 600000}, "script": {600000, 600000, 600000}}, nil)
	if len(below.failures) != 1 || !strings.Contains(below.failures[0], "[real] rec run 2/3") || !strings.Contains(below.failures[0], "BELOW the floor") {
		t.Fatalf("one run below the floor is one reason the gate is red, got:\n%s", strings.Join(below.failures, "\n"))
	}

	// Red: a replay that failed is a run not measured.
	failed := gate(both, map[string][]int{"rec": {600000, 0, 600000}, "script": {600000, 600000, 600000}}, nil)
	if len(failed.failures) != 2 || !has(failed.failures, "rec run 2: the replay process failed") || !has(failed.failures, "the gate measured 1 of 2 entries in full; short: rec 2 of 3") {
		t.Fatalf("a failed replay is reported and counted, got:\n%s", strings.Join(failed.failures, "\n"))
	}
	none := gate(both, map[string][]int{"rec": {0, 0, 0}, "script": {600000, 600000, 600000}}, nil)
	if len(none.failures) != 4 || !has(none.failures, "short: rec 0 of 3") {
		t.Fatalf("an entry no replay of which succeeded is counted as not measured, got:\n%s", strings.Join(none.failures, "\n"))
	}

	// Red: the script is smaller than the recording by more than the floor
	// holds for it, on every pair of runs.
	gap := gate(both, map[string][]int{"rec": {600500, 600500, 600500}, "script": {600000, 600000, 600000}}, nil)
	if len(gap.failures) != 1 || !strings.Contains(gap.failures[0], "the floor promises less than was measured") {
		t.Fatalf("a gap above what the floor holds is a reason the gate is red, got:\n%s", strings.Join(gap.failures, "\n"))
	}

	// Red: a state that is not there, and a state listed under another label.
	gone := replayGateEntry{Name: "gone", State: "gone", Label: replayStateReal, Gates: true}
	absent := gate([]replayGateEntry{recorded, gone}, map[string][]int{"rec": {600000, 600000, 600000}}, nil)
	if len(absent.failures) != 2 || !has(absent.failures, filepath.Join("gone", "state.json")) || !has(absent.failures, "short: gone 0 of 3") {
		t.Fatalf("an absent state is a failure and is counted, got:\n%s", strings.Join(absent.failures, "\n"))
	}
	mislabelled := script
	mislabelled.Label, mislabelled.GapOver = replayStateReal, ""
	if wrong := gate([]replayGateEntry{mislabelled}, map[string][]int{"script": {600000, 600000, 600000}}, nil); !has(wrong.failures, `is labelled "scripted"`) || len(wrong.calls) != 0 {
		t.Fatalf("a script listed as a recording is not replayed: calls %v, failures:\n%s", wrong.calls, strings.Join(wrong.failures, "\n"))
	}

	// A pinned run directory is the one every replay is asked for, and with
	// no report directory each entry is written to a directory of its own.
	pinned := gate([]replayGateEntry{recorded}, map[string][]int{"rec": {600000, 600000, 600000}}, func(plan *replayGatePlan) {
		plan.RunDir, plan.ReportDir = "pinned01", ""
	})
	if len(pinned.failures) != 0 || pinned.calls[0] != `rec 1 "pinned01"` {
		t.Fatalf("a pinned run directory is passed to the first replay: %v %v", pinned.calls, pinned.failures)
	}
	if _, err := os.Stat(filepath.Join(pinned.outDirs["rec"], "runs.json")); err != nil {
		t.Fatalf("without a report directory the entry is still written out: %v", err)
	}
}
