package orchestrator

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/agent"
	"github.com/hanchaoqun/codrax/internal/llm"
	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/skill"
	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC412ControllerAttempt(t *testing.T) {
	for _, failure := range []error{errors.New("net/http: TLS handshake timeout"), errors.New("remote failure 713"), nil} {
		name := "completed_without_emit"
		if failure != nil {
			name = failure.Error()
		}
		t.Run(name, func(t *testing.T) {
			ar, sr, sar := buildRegistries(nil)
			skill.RegisterDefaults(sr)
			reg := tool.NewRegistry()
			reg.Register(&tool.EmitWriteWorkflowDecision{})
			ar.Register(agent.NewWriteControllerAgent(&agent.Dependencies{
				Tools: reg, MaxIterations: 1, LLM: &stubAnswerAdapter{resp: llm.Response{Content: "no decision"}, err: failure},
			}))
			o := New(types.PipelineSettings{WriteWorkflowEngine: types.WriteWorkflowEngineController}, ar, sr, sar)
			o.cancelTokenPtr.Store(NewCancelToken())
			o.busCtx = &types.BusContext{Mode: types.ModeApply, RepoRoot: t.TempDir(), WorkDir: t.TempDir(),
				Mutable: types.NewMutableState("repair increment"), AnalysisIR: &types.AnalysisIR{}}
			var text bytes.Buffer
			r := render.New(&text, false)
			r.SetLang("zh")
			o.SetEmitter(r.Emitter())
			out, err := o.runControllerWriteStage(types.StageWriteController, new(int))
			if err == nil || out == nil || len(o.busCtx.Mutable.WriteWorkflowDecisionJSON()) != 0 {
				t.Fatalf("missing error or invented a decision: %+v %v", out, err)
			}
			want := "did not call emit_write_workflow_decision"
			if failure != nil {
				want = failure.Error()
				if !errors.Is(err, failure) {
					t.Errorf("lost adapter error identity: %v", err)
				}
			}
			for _, got := range []string{out.Error, o.busCtx.TaskState.LastError, text.String()} {
				if !strings.Contains(got, want) || strings.Contains(got, "正在重试") || strings.Contains(got, "↻") ||
					failure != nil && strings.Contains(got, "did not call") {
					t.Errorf("want only this attempt's cause %q; got %q", want, got)
				}
			}
		})
	}
}
