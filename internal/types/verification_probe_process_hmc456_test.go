package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
)

func TestHMC456ProcessReviewDoesNotGrantFileCoverage(t *testing.T) {
	const path = "pkg/client.py"
	for _, scenario := range []string{
		"function", "async", "unrelated-line", "module", "class", "nested-owner",
		"missing-map", "extra-path", "missing-path", "duplicate", "changed-plan", "no-plan",
		"wrong-symbol", "mixed-symbol", "unknown-path", "failed", "ambiguous",
	} {
		t.Run(scenario, func(t *testing.T) {
			p, probe, r := b1575TargetFixture(t)
			paths := []string{path}
			outer := r.ExecutedCommands[0].ProbeExecution
			x := outer.TargetExecution
			target := &x.Targets[0]
			a, b := &target.Owners[0], &target.Owners[1]
			b.ExecutedLines = nil
			switch scenario {
			case "async":
				a.ExecutedLines, b.ExecutedLines = nil, []int{8}
			case "unrelated-line":
				a.ExecutedLines = []int{4}
			case "module", "class":
				a.Kind = scenario
			case "nested-owner":
				a.LastLine, a.ExecutedLines = 9, []int{8}
			case "missing-map":
				target.MappingComplete = false
			case "extra-path":
				paths = append(paths, "other.py")
			case "missing-path":
				paths = nil
			case "duplicate":
				x.Targets = append(x.Targets, *target)
			case "changed-plan":
				p.PatchEffect.DiffFingerprint = "changed"
			case "wrong-symbol":
				probe.ChangedSymbolRefs = []string{"some_function"}
			case "mixed-symbol":
				probe.ChangedSymbolRefs = append(probe.ChangedSymbolRefs, "some_function")
			case "unknown-path":
				probe.ChangedSymbolRefs = append(probe.ChangedSymbolRefs, "path:other.py")
			case "failed":
				r.ExecutedCommands[0].ExitCode = 1
			case "ambiguous":
				r.ExecutedCommands = append(r.ExecutedCommands, r.ExecutedCommands[0])
			}
			p.VerificationProbes[0] = probe
			data, _ := json.Marshal(probe)
			sum := sha256.Sum256(data)
			outer.DefinitionSHA256 = hex.EncodeToString(sum[:])
			x.InvocationBindingSHA256 = VerificationProbeTargetInvocationSHA256(outer)
			x.ManifestSHA256 = VerificationProbeTargetManifestSHA256(x)
			if scenario == "no-plan" {
				p = nil
			}
			want := scenario == "function" || scenario == "async"
			if got := VerificationProbeProcessMatchesTargets(p, probe, r, paths); got != want {
				t.Fatalf("reviewable=%t, want %t", got, want)
			}
			if got := ResolveVerificationProbeTargetExecution(p, probe, r); !got.Applies || len(got.Paths) != 0 || got.ReasonCode != "python_target_execution_unobserved" {
				t.Fatalf("partial execution changed proof: %+v", got)
			}
		})
	}
}
