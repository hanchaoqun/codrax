package tool

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC463MethodPairsKeepDeclarationBudget(t *testing.T) {
	const file = "lib/part/unit/test_math.py"
	const output = "test_sum (unit.test_math.Checks) ... ok\n\nRan 1 test in 0.001s\n\nOK\n"
	root := t.TempDir()
	runner := runnerPlan{Runner: "python", Framework: "unittest", Root: filepath.Join(root, "lib", "part")}
	report, err := parseRunnerOutputForPlan(runner, output, "", "protocol fixture", nil)
	if err != nil || len(report.TestResults) != 1 {
		t.Fatal(err, report)
	}
	result := qualifyChangeReport(report, runner, root).TestResults[0]
	surface := types.TestSurface{Candidates: []types.TestSurfaceCandidate{
		{Runner: "python", Framework: "unittest", WorkingDir: ".", HasTestSignal: true},
		{Runner: "python", Framework: "unittest", WorkingDir: "lib/part", HasTestSignal: true},
	}}
	first := writeMethodLocation{Class: "Checks", Method: "test_sum", Lines: [2]int{3, 4}}
	second := writeMethodLocation{Class: "Checks", Method: "test_product", Lines: [2]int{5, 7}}
	qualified := first
	qualified.Candidate = &writeMethodPair{Suite: result.Suite, ID: result.AssertionID}
	encode := func(row writeMethodLocation) []byte {
		raw, err := json.Marshal(map[string][]writeMethodLocation{file: {row, second}})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	base, one := encode(first), encode(qualified)
	for _, want := range [][]byte{base, one} {
		got := enrichFirstPlanMethodPairs(map[string][]writeMethodLocation{file: {first, second}}, base, surface, len(want))
		if string(got) != string(want) {
			t.Fatalf("incomplete identity, lost method or wrong protocol: %s, want %s", got, want)
		}
	}
}
