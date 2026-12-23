package render

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestHMC412AttemptStatus(t *testing.T) {
	for _, lang := range []string{"zh", "en"} {
		for _, node := range []bool{false, true} {
			start := Event{Kind: EventStageStart, Stage: "write_controller", Agent: "write_controller", Timestamp: time.Now()}
			end := Event{Kind: EventStageEnd, Stage: start.Stage, Agent: start.Agent, Timestamp: start.Timestamp.Add(time.Second)}
			if node {
				start = Event{Kind: EventTaskNodeStart, NodeKind: "verify", NodeID: "n", Timestamp: start.Timestamp}
				end = Event{Kind: EventTaskNodeEnd, NodeKind: "verify", NodeID: "n", Timestamp: end.Timestamp}
			}
			end.Error, end.AttemptOnly = "request interrupted\ncode 713", true
			r := newTestRenderer(lang)
			var plain bytes.Buffer
			r.SetOutput(&plain)
			emit := r.Emitter()
			if node {
				emit(Event{Kind: EventAnalysisReady, Timestamp: start.Timestamp,
					TaskNodes: []TaskNodeInfo{{ID: start.NodeID, Type: start.NodeKind}}})
				plain.Reset()
			}
			emit(start)
			emit(end)
			if len(r.tasks) != 1 || r.activity.kind != activityAttemptEnded || activityGlyphFor(r.activity.kind) != activityGlyphWarning {
				t.Fatalf("lost attempt or incorrect live status: %+v %+v", r.tasks, r.activity)
			}
			attempt := "Attempt did not complete"
			if lang == "zh" {
				attempt = "本次尝试未完成"
			}
			row := r.tasks[0]
			for _, got := range []string{plain.String(), stripAnsiEscapes(r.formatStageDoneLine(row, 0)), renderRows(t, lang, row)} {
				if !strings.Contains(got, attempt) || !strings.Contains(got, "request interrupted code 713") ||
					strings.ContainsAny(got, "↻✗✓") || strings.Contains(got, "retrying") || strings.Contains(got, "重试") {
					t.Errorf("incorrect attempt status for node=%t: %q", node, got)
				}
			}
			plain.Reset()
			emit(Event{Kind: EventAdapterRetry, Timestamp: time.Now(), RetryAttempt: 1, RetryDelay: time.Second})
			if r.activity.kind != activityRetrying || !strings.Contains(plain.String(), "↻") {
				t.Fatalf("actual retry hidden: %+v %q", r.activity, plain.String())
			}
		}
	}
	for msg, want := range map[string]activityKind{"interrupted by user": activityCancelled, "invalid configuration": activityErrorFatal} {
		if got := endActivity(Event{Error: msg, AttemptOnly: true}); got.kind != want {
			t.Fatalf("lost explicit severity: %v", got)
		}
	}
}
