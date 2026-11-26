package cmd

import (
	"io"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/mcp"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The answer schema's source-title rule (R-378-7a) changes the bytes of the
// two answer tools only. Their schemas reach an agent's request only through
// the tools its stage's skill offers, so the requests of the analyzer, the
// explorer and the extractor stay byte-identical when the rule changes form
// exactly when no stage but the finalizer's is offered either answer tool.
// The skills are taken as start-up composes them, run-time additions
// included.
func TestOnlyTheFinalizerStageIsOfferedTheAnswerTools(t *testing.T) {
	skills := newPipelineSkillRegistry()
	composePipeline(pipelineCompositionInputs{
		Settings: resolvePipelineSettings(nil, func(string) bool { return false }, nil),
		Resolver: func(types.AgentName) llm.Adapter { return nil }, MCPServers: mcp.NewRegistry(), Skills: skills,
		Emit: render.New(io.Discard, false).Emitter(), RuntimeAnchor: t.TempDir(),
	})
	answerTools := map[string]bool{"emit_answer_document": true, "emit_answer_document_patch": true}
	offering := map[string]bool{}
	checked := map[types.AgentName]bool{}
	for _, binding := range types.AllStageBindings() {
		sk, err := skills.Get(binding.Skill)
		if err != nil {
			t.Fatalf("stage %s names skill %s: %v", binding.Stage, binding.Skill, err)
		}
		checked[binding.Agent] = true
		for _, name := range sk.ToolSuggestions {
			if answerTools[name] {
				offering[string(binding.Stage)+"/"+string(binding.Agent)] = true
			}
		}
	}
	for _, agent := range []types.AgentName{types.AgentAnalyzer, types.AgentExplorer, types.AgentExtractor, types.AgentFinalizer} {
		if !checked[agent] {
			t.Errorf("no stage binding for %s", agent)
		}
	}
	got := make([]string, 0, len(offering))
	for stage := range offering {
		got = append(got, stage)
	}
	sort.Strings(got)
	if want := string(types.StageFinalize) + "/" + string(types.AgentFinalizer); strings.Join(got, ",") != want {
		t.Fatalf("the answer tools are offered to %v; only %s may be offered them", got, want)
	}
}
