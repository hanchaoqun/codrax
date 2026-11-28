package agent

import (
	"errors"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// I5: every form of one unit carries the same identities and values. The
// request's smallest registered form, on which the batch gate holds the
// floor, carries the unit's shorter form, so a shorter form that loses an
// identity, a number or a line of text outside its compacted rows makes the
// floor a figure of a lossy request. The unit is read in both forms from the
// public entry, with room (longer form carried, shorter form registered).
func TestFinalizerShorterFormCarriesEveryIdentityAndLineOfItsLongerForm(t *testing.T) {
	ctx := hmc362RosterContext(t)
	registry := tool.NewRegistry()
	registry.Register(&tool.EmitAnswerDocument{})
	registry.Register(&tool.EmitAnswerDocumentPatch{})
	capture := &hmc326BudgetCapture{traceTeachingCaptureLLM: traceTeachingCaptureLLM{stop: errors.New("stop at the adapter")}, window: 2_000_000}
	var seen []FinalizerRequest
	agent := NewFinalizerAgent(&Dependencies{LLM: capture, Tools: registry, MaxIterations: 1,
		AgentSettings:            types.AgentSettings{FinalizerRequestBytePolicy: types.FinalizerRequestByteEnforce},
		FinalizerRequestObserver: func(request FinalizerRequest) { seen = append(seen, request) }})
	_, _ = agent.Execute(ctx, traceTeachingSkill(t, "answer-document-skill"))
	if len(seen) != 1 {
		t.Fatalf("observed %d requests", len(seen))
	}
	identity := regexp.MustCompile(`candidate-[0-9a-f]{32}|trace_query:publication-[0-9a-f]{64}#[A-Za-z_:0-9]+|\b\d+\.\d+\b`)
	// Distinct identities and values: the shorter form may state a value
	// that many rows share once, never drop one.
	set := func(text string) []string {
		seen := map[string]bool{}
		var out []string
		for _, v := range identity.FindAllString(text, -1) {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
		sort.Strings(out)
		return out
	}
	checked := 0
	for _, unit := range seen[0].DynamicUnits {
		if unit.Shorter == "" {
			continue
		}
		checked++
		if got, want := set(unit.Shorter), set(unit.Text); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: the shorter form carries identities and values %v, the longer form %v", unit.Unit, got, want)
		}
		// The text before the first compacted row is shared by both forms.
		longer, shorter := strings.SplitN(unit.Text, "\n", 2)[0], strings.SplitN(unit.Shorter, "\n", 2)[0]
		if longer != shorter {
			t.Errorf("%s: the two forms open differently:\nlonger  %q\nshorter %q", unit.Unit, longer, shorter)
		}
	}
	if checked == 0 {
		t.Fatal("fixture no longer registers a shorter form")
	}
}
