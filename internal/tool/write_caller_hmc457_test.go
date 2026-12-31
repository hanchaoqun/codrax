package tool

import (
	"encoding/json"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC457CallerIntent(t *testing.T) {
	const quote = "请直接调用 adjust，传入 -12，告诉我返回值。"
	const target = "my_package/items.py::adjust(-12)"
	for _, tc := range []struct {
		name, objective, selector string
		ok                        bool
	}{
		{"native", quote, target, true},
		{"echo_only", "", target, false},
		{"wrong_quote", "change adjust", target, false},
		{"duplicate_quote", quote + quote, target, false},
		{"wrong_sign", quote, "my_package/items.py::adjust(12)", false},
		{"traversal", quote, "../items.py::adjust(-12)", false},
		{"code", quote, "items.py::adjust(-12);print(0)", false},
		{"different_function", quote, "items.py::just(-12)", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bus := &types.BusContext{Mutable: types.NewMutableState(tc.objective), Mode: types.ModePlan}
			params, _ := json.Marshal(map[string]any{
				"raw_request": quote,
				"task":        map[string]string{"kind": "bugfix", "scope": "micro", "summary": "adjust quantities"},
				"risk":        map[string]string{"overall": "low"},
				"constraints": []types.WriteConstraint{{Kind: "observe_call", Target: tc.selector, Note: quote}},
			})
			res, err := (&EmitWriteAnalysis{}).Execute(bus, params)
			ir := bus.Mutable.WriteAnalysisIR()
			if err != nil || res.Success != tc.ok || (ir != nil) != tc.ok {
				t.Fatalf("admission mismatch: %v, %v", res.Summary, err)
			}
			if ir != nil {
				selected, err := types.RequestedCallerObservations(ir.Request)
				if err != nil || len(selected) != 1 || selected[0].Target != target || len(ir.Request.BehaviorContracts) != 0 {
					t.Fatal("caller intent lost or upgraded")
				}
			}
		})
	}
}
