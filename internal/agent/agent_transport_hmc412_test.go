package agent

import (
	"errors"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC412SalvageKeepsArtifactsNotSecondaryCause(t *testing.T) {
	failure := errors.New("request interrupted")
	eval := &stubEvaluator{output: &StageOutput{
		Error: "incomplete response", StageReport: "partial report",
		EvidenceItems: []types.EvidenceItem{{Subject: "retained"}},
	}}
	b := NewBaseAgent(types.AgentExplorer, &Dependencies{LLM: &traceTeachingCaptureLLM{stop: failure}, MaxIterations: 1}, eval)
	out, err := b.Execute(&types.AgentContext{Stage: types.StageExplore, Mutable: types.NewMutableState("inspect")}, &skill.Config{})
	if !errors.Is(err, failure) || out == nil || eval.parseCalls != 1 || out.StageReport != "partial report" ||
		len(out.EvidenceItems) != 1 || out.EvidenceItems[0].Subject != "retained" {
		t.Fatalf("lost original error or salvaged evidence: %+v %v", out, err)
	}
	if !strings.Contains(out.Error, failure.Error()) || strings.Contains(out.Error, "incomplete response") {
		t.Fatalf("partial parser replaced the request failure: %q", out.Error)
	}
}
