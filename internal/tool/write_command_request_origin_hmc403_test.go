package tool

import (
	"reflect"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC403CanonicalCommandMention(t *testing.T) {
	argv := []string{"inspect", "two words"}
	const literal = "inspect 'two words'"
	for _, tc := range []struct{ raw, want string }{
		{literal, literal},
		{"Read `" + literal + "` here", literal},
		{"Run " + literal + "。", literal},
		{"Read `" + literal + "` or " + literal, ""},
		{"Read ``" + literal + "`` here", ""},
		{"Run " + literal + " more", ""},
		{"Run old" + literal + "。", ""},
		{"Run " + literal + "suffix", ""},
	} {
		if got := canonicalCommandMention(tc.raw, argv); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestHMC403CommandOriginPublic(t *testing.T) {
	const arg = "from widget import increment; print(increment(7))"
	const literal = "python3 -c '" + arg + "'"
	const objective = "先运行已有测试。另外请在 packages/widget 目录单独运行 " + literal + "，把实际输出和退出状态告诉我。还请直接调用 increment，传入 -5。"
	spec := writeRequestedInvocation{Argv: []string{"python3", "-c", arg}, WorkingDir: "packages/widget", StdoutRef: "out", ExitCodeRef: "exit"}
	contracts := []types.WriteBehaviorContract{
		{ID: "out", Kind: types.WriteBehaviorStdout, Subject: "reported stdout"},
		{ID: "exit", Kind: types.WriteBehaviorCommandResult, Subject: "reported status"},
		{ID: "call", Kind: types.WriteBehaviorObservable, Subject: "increment(-5)"},
	}
	emit := func(t *testing.T, raw, note string, extra ...writeRequestedInvocation) (*types.WriteAnalysisIR, types.ToolResult) {
		t.Helper()
		hints := []types.WriteConstraint{{Kind: types.WriteConstraintRunExistingTest, Target: originTestFile}}
		if note != "" {
			hints = append(hints, types.WriteConstraint{Kind: writeConstraintCommandLiteral, Target: "out", Note: note})
		}
		return emitCommandOriginFixture(t, raw, objective, hints, contracts, append([]writeRequestedInvocation{spec}, extra...))
	}
	base, r := emit(t, objective, "")
	if !r.Success || len(base.Request.BehaviorContracts) != 3 {
		t.Fatal(r.Summary)
	}
	for i, channel := range []string{types.WriteCommandStdout, types.WriteCommandExitCode} {
		o := base.Request.BehaviorContracts[i].CommandObservation
		if o == nil || o.Channel != channel || o.LiteralSupport != types.WriteCommandArgvMention || o.WorkingDir != spec.WorkingDir ||
			!reflect.DeepEqual(o.Argv, spec.Argv) || base.Request.BehaviorContracts[2].CommandObservation != nil {
			t.Fatal("mixed up a caller check and an independent process, or inferred a directory")
		}
	}
	for _, tc := range []struct {
		name, raw, note string
		want            bool
	}{
		{"optional_literal", objective, literal, true},
		{"no_trailing_prose", "Run separately: " + literal, literal, true},
		{"wrong_objective", "use the existing tests", literal, false},
		{"prefix", "run old" + literal + "。", literal, false},
		{"more_args", "run " + literal + " extra", literal, false},
		{"joined", "run " + literal + "suffix", literal, false},
		{"repeated", objective + " " + literal, literal, false},
		{"manufactured_cd", objective, "cd packages/widget && " + literal, false},
		{"implicit_cd_scope", "run cd packages/widget && " + literal + "。", "cd packages/widget && " + literal, false},
		{"borrowed_match", objective + " oldpython3 -c \"" + arg + "\" extra", "python3 -c \"" + arg + "\"", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, result := emit(t, tc.raw, tc.note)
			if result.Success != tc.want || (got != nil) != tc.want || tc.want && !reflect.DeepEqual(base.Request.BehaviorContracts, got.Request.BehaviorContracts) {
				t.Fatalf("changed command binding: %s", result.Summary)
			}
		})
	}
	contracts = append(contracts, types.WriteBehaviorContract{ID: "other", Kind: types.WriteBehaviorStdout, Subject: "another process"})
	another := writeRequestedInvocation{Argv: []string{"python3", "-c", "from widget import increment; print(increment(-5))"}, WorkingDir: spec.WorkingDir, StdoutRef: "other"}
	if ir, result := emit(t, objective, literal, another); ir != nil || result.Success {
		t.Fatal("caller check acquired an invented command")
	}
}
