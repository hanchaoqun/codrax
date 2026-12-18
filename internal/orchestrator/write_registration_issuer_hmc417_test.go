package orchestrator

import (
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC417NativeRegistrationRequiresOwnFollowup(t *testing.T) {
	f := newControllerRegistrationFixture(t)
	mu := f.o.busCtx.Mutable
	for _, tc := range []struct {
		name, source, target, stage string
		want                        bool
	}{
		{"issued", "source", "proof", string(types.StageWriteController), true},
		{"other_target", "source", "other", string(types.StageWriteController), false},
		{"wrong_owner", "wrong", "proof", string(types.StageWriteController), false},
		{"echo", "source", "proof", "controller", false},
		{"recovered", "source", "proof", string(types.StageWriteController), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := mu.WriteWorkflowRun()
			e := &run.ProgressLedger[0]
			e.Stage, e.Status, e.BatchID, e.FollowupBatchID = tc.stage, "progress", tc.source, tc.target
			mu.SetWriteWorkflowRun(run)
			f.o.prepareNativeTestRegistration(f.source)
			if (mu.NativeTestRegistrationAuthorization() != nil) != tc.want {
				t.Fatalf("registration grant mismatch: want %v", tc.want)
			}
		})
	}
}
