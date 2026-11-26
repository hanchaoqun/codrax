package render

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

// A stretch of local work that is still running is shown to the reader the
// way a slow model request is: the live dock follows every tick, and a
// durable line is written at power-of-two ticks only, so a long phase costs
// a handful of lines, not one per tick. Ticks arrive first after 5s, then
// every 10s.

func localWorkProgressTick(tick int) Event {
	return Event{
		Kind:        EventLocalWorkProgress,
		Timestamp:   time.Now(),
		Agent:       types.AgentFinalizer,
		Stage:       types.StageFinalize,
		WaitTick:    tick,
		WaitElapsed: 5*time.Second + time.Duration(tick-1)*10*time.Second,
	}
}

// localWorkProgressElapsed is the elapsed time each tick of
// localWorkProgressTick reports, as the reader reads it.
var localWorkProgressElapsed = map[int]string{1: "5s", 2: "15s", 3: "25s", 4: "35s", 5: "45s", 6: "55s", 7: "1m5s", 8: "1m15s"}

// The words a reader sees never name how the program is built.
var localWorkProgressInternalWords = []string{"finalizer", "Finalizer", "dynamic", "prompt", "phase", "watchdog", "unit", "ledger", "context", "上下文", "流水线"}

func TestRenderer_LocalWorkProgressNonTTYWritesDurableLinesAtPowerOfTwoTicksOnly(t *testing.T) {
	for _, lang := range []struct {
		name, line, stage string
	}{
		{"zh", "正在整理分析材料（已用 ", "成文"},
		{"en", "Preparing the analysis material (", "Compose"},
	} {
		t.Run(lang.name, func(t *testing.T) {
			var buf strings.Builder
			r := newTestRenderer(lang.name)
			r.SetOutput(&buf)
			emit := r.Emitter()
			emit(Event{Kind: EventLocalWorkStart, Timestamp: time.Now(), Agent: types.AgentFinalizer, Stage: types.StageFinalize})
			if buf.Len() != 0 {
				t.Fatalf("the start of local work writes no line before its first tick: %q", buf.String())
			}
			for tick := 1; tick <= 8; tick++ {
				emit(localWorkProgressTick(tick))
			}
			out := buf.String()
			lines := strings.FieldsFunc(out, func(r rune) bool { return r == '\n' })
			if len(lines) != 4 {
				t.Fatalf("ticks 1..8 must write exactly the 4 durable lines of ticks 1, 2, 4 and 8, got %d:\n%s", len(lines), out)
			}
			for i, tick := range []int{1, 2, 4, 8} {
				want := lang.line + localWorkProgressElapsed[tick]
				if !strings.Contains(lines[i], want) {
					t.Errorf("durable line %d must be tick %d (%q): %q", i, tick, want, lines[i])
				}
				if !strings.Contains(lines[i], "› "+lang.stage+" · ") {
					t.Errorf("durable line %d must say which part of the answer is being prepared: %q", i, lines[i])
				}
				if strings.Contains(lines[i], "\x1b[") {
					t.Errorf("a non-terminal line carries no terminal escapes: %q", lines[i])
				}
				for _, word := range localWorkProgressInternalWords {
					if strings.Contains(lines[i], word) {
						t.Errorf("durable line %d names %q: %q", i, word, lines[i])
					}
				}
			}
			for _, tick := range []int{3, 5, 6, 7} {
				if strings.Contains(out, lang.line+localWorkProgressElapsed[tick]) {
					t.Errorf("tick %d is not a power of two and must not leave a durable line:\n%s", tick, out)
				}
			}
			// The operator log mirrors each line as "<time> INFO [render] <line>".
			// The decoder of the program's own log reads a [render] line only when
			// it carries a stage counter with its lifecycle phrase; a progress line
			// carries none and is never read as a stage change.
			const mirror = "2026-11-26T03:39:07.776 INFO [render] "
			if control := DetectLogOperationalSemantics(mirror + "⟳ 4/4 模型响应出错,正在重新撰写答案"); len(control) != 1 {
				t.Fatalf("fixture: the decoder must read a mirrored stage line, got %+v", control)
			}
			for _, line := range lines {
				if got := DetectLogOperationalSemantics(mirror + line); len(got) != 0 {
					t.Errorf("a mirrored progress line was decoded as an operational event: %+v", got)
				}
			}
		})
	}
}

func TestRenderer_LocalWorkProgressTTYUpdatesTheDockOnEveryTickAndCommitsAtPowerOfTwoTicksOnly(t *testing.T) {
	var buf bytes.Buffer
	r := newTestRenderer("zh")
	r.dock = newDock(&buf)
	emit := r.Emitter()
	emit(Event{Kind: EventLocalWorkStart, Timestamp: time.Now(), Agent: types.AgentFinalizer, Stage: types.StageFinalize})
	if row1 := stripAnsiEscapes(r.dock.lastRows[0]); !strings.Contains(row1, "整理上下文中") || strings.Contains(row1, "已用") {
		t.Fatalf("before its first tick the dock shows local work without a time: %q", row1)
	}
	const committed = "› 成文 · 正在整理分析材料（已用 "
	for tick := 1; tick <= 8; tick++ {
		emit(localWorkProgressTick(tick))
		want := "正在整理分析材料（已用 " + localWorkProgressElapsed[tick] + "）"
		if row1 := stripAnsiEscapes(r.dock.lastRows[0]); !strings.Contains(row1, want) {
			t.Errorf("tick %d: the dock must show %q, got %q", tick, want, row1)
		}
	}
	out := stripAnsiEscapes(buf.String())
	if got := strings.Count(out, committed); got != 4 {
		t.Fatalf("ticks 1..8 must commit exactly the 4 durable lines of ticks 1, 2, 4 and 8, got %d:\n%s", got, out)
	}
	for _, tick := range []int{1, 2, 4, 8} {
		if !strings.Contains(out, committed+localWorkProgressElapsed[tick]+"）") {
			t.Errorf("tick %d must commit its durable line:\n%s", tick, out)
		}
	}
	for _, tick := range []int{3, 5, 6, 7} {
		if strings.Contains(out, committed+localWorkProgressElapsed[tick]) {
			t.Errorf("tick %d is not a power of two and must not commit a line:\n%s", tick, out)
		}
	}

	// A tick shows nothing over what the dock says once local work is no
	// longer what it shows: the next request, or a cancelled run.
	emit(Event{Kind: EventAgentThinking, Timestamp: time.Now(), Agent: types.AgentFinalizer, Stage: types.StageFinalize})
	emit(localWorkProgressTick(9))
	if row1 := stripAnsiEscapes(r.dock.lastRows[0]); strings.Contains(row1, "正在整理分析材料") || !strings.Contains(row1, "请求模型中") {
		t.Errorf("a tick must not replace the model request on the dock: %q", row1)
	}
	emit(Event{Kind: EventLocalWorkStart, Timestamp: time.Now(), Agent: types.AgentFinalizer, Stage: types.StageFinalize})
	r.MarkRunCancelled()
	emit(localWorkProgressTick(10))
	if row1 := stripAnsiEscapes(r.dock.lastRows[0]); strings.Contains(row1, "正在整理分析材料") || !strings.Contains(row1, "已取消") {
		t.Errorf("a tick must not replace a cancelled run on the dock: %q", row1)
	}
}

// The dock and the durable line read one phrase per language.
func TestLocalWorkProgressPhraseIsTheDockWordAndTheLineBody(t *testing.T) {
	for _, lang := range []struct{ name, stage, phrase string }{
		{"zh", "成文", "正在整理分析材料（已用 35s）"},
		{"en", "Compose", "Preparing the analysis material (35s)"},
	} {
		phrase := localWorkProgressPhrase(35*time.Second, lang.name)
		if phrase != lang.phrase {
			t.Errorf("%s: phrase %q, want %q", lang.name, phrase, lang.phrase)
		}
		if dock := activityPhrase(activityState{kind: activityWaitingNode, localWorkElapsed: 35 * time.Second}, lang.name); dock != phrase {
			t.Errorf("%s: the dock word %q is not the phrase %q", lang.name, dock, phrase)
		}
		if line, want := stripAnsiEscapes(formatLocalWorkProgressLine(string(types.AgentFinalizer), types.StageFinalize, 35*time.Second, lang.name, "")), "  › "+lang.stage+" · "+phrase; line != want {
			t.Errorf("%s: the durable line %q, want %q", lang.name, line, want)
		}
	}
	probe := stripAnsiEscapes(formatLocalWorkProgressLine(string(types.AgentExplorer), types.StageExplore, 5*time.Second, "zh", "探查"))
	if want := "  › 探索 · 探查 · 正在整理分析材料（已用 5s）"; probe != want {
		t.Errorf("a line of one unit of a stage names that unit: %q, want %q", probe, want)
	}
}
