package render

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A local-work tick changes row 1 of the dock only while that row shows local
// work: a tool call, a streaming answer or a retry countdown stays as it is.
func TestLocalWorkTickLeavesEveryOtherActivityOnTheDock(t *testing.T) {
	for _, c := range []struct {
		name  string
		enter Event
	}{
		{"tool call", Event{Kind: EventToolCallStart, Agent: types.AgentExplorer, Stage: types.StageExplore, ToolName: "trace_query"}},
		{"retry countdown", Event{Kind: EventAdapterRetry, Agent: types.AgentFinalizer, Stage: types.StageFinalize, RetryAttempt: 1, RetryDelay: 4 * time.Second}},
		{"streaming answer", Event{Kind: EventAgentContent, Agent: types.AgentFinalizer, Stage: types.StageFinalize, Reasoning: "partial answer text"}},
	} {
		var buf bytes.Buffer
		r := newTestRenderer("zh")
		r.dock = newDock(&buf)
		emit := r.Emitter()
		t0 := time.Now()
		emit(Event{Kind: EventStageStart, Timestamp: t0, Stage: "analyze", Agent: "analyzer"})
		emit(Event{Kind: EventStageEnd, Timestamp: t0.Add(10 * time.Millisecond), Stage: "analyze", Agent: "analyzer"})
		emit(Event{Kind: EventAnalysisReady, Timestamp: t0.Add(20 * time.Millisecond), TaskNodes: []TaskNodeInfo{
			{ID: "n1_evidence_t0", Type: "evidence", Objective: "topic A"}, {ID: "final", Type: "finalize", Objective: "render"}}})
		emit(Event{Kind: EventTaskNodeStart, Timestamp: t0.Add(30 * time.Millisecond), NodeID: "n1_evidence_t0"})
		emit(Event{Kind: EventLocalWorkStart, Timestamp: t0.Add(40 * time.Millisecond), Agent: c.enter.Agent, Stage: c.enter.Stage})
		c.enter.Timestamp = t0.Add(50 * time.Millisecond)
		emit(c.enter)
		before := stripAnsiEscapes(r.dock.lastRows[0])
		if strings.Contains(before, "整理上下文中") {
			t.Errorf("%s: fixture: row 1 still shows local work: %q", c.name, before)
			continue
		}
		emit(localWorkProgressTick(3))
		if after := stripAnsiEscapes(r.dock.lastRows[0]); strings.Contains(after, "正在整理分析材料") {
			t.Errorf("%s: a local-work tick replaced row 1: before %q after %q", c.name, before, after)
		}
	}
}
