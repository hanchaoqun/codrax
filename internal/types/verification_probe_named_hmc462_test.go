package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"testing"
)

// Even a structurally valid receipt and definition need a unique changed
// owner on a declared path. A successful import alone is never sufficient.
func TestHMC462NamedReviewBinding(t *testing.T) {
	for _, scenario := range []string{"unique", "async", "two-names", "other-file", "cross-file-duplicate", "absent", "legacy", "miss", "class", "unrelated-line", "duplicate", "wrong-case", "path-missing", "path-case", "tamper"} {
		t.Run(scenario, func(t *testing.T) {
			p, probe, report := b1575TargetFixture(t)
			left, right := "pkg/client.py", "pkg/other.py"
			p.TargetPaths = []string{left, right}
			second := p.PatchEffect.Files[0]
			second.Path = right
			p.PatchEffect.Files = append(p.PatchEffect.Files, second)
			e := report.ExecutedCommands[0].ProbeExecution
			x := e.TargetExecution
			other := x.Targets[0]
			other.Path = right
			other.Owners = slices.Clone(other.Owners)
			for i := range other.Owners {
				other.Owners[i].ExecutedLines = nil
			}
			x.Targets = append(x.Targets, other)
			a, b := &x.Targets[0].Owners[0], &x.Targets[0].Owners[1]
			a.ModuleFunction, b.ModuleFunction = "adjust", "parallel"
			b.ExecutedLines = nil
			refs := []string{"adjust", "path:" + left}
			switch scenario {
			case "async":
				refs[0] = "parallel"
				a.ExecutedLines, b.ExecutedLines = nil, []int{8}
			case "two-names":
				refs = append(refs, "parallel")
				b.ExecutedLines = []int{8}
			case "other-file":
				a.ModuleFunction = "different"
				other.Owners[0].ModuleFunction = "adjust"
				other.Owners[0].ExecutedLines = []int{3}
			case "cross-file-duplicate":
				other.Owners[0].ModuleFunction = "adjust"
			case "absent":
				refs = append(refs, "extra")
			case "legacy":
				a.ModuleFunction = ""
			case "miss":
				refs[0] = "parallel"
			case "class":
				a.Kind = "class"
			case "unrelated-line":
				a.ExecutedLines = []int{2}
			case "duplicate":
				refs = append(refs, "adjust")
			case "wrong-case":
				refs[0] = "Adjust"
			case "path-missing":
				refs = refs[:1]
			case "path-case":
				refs[1] = "path:pkg/Client.py"
			case "tamper":
				a.ModuleFunction = "different"
			}
			probe.ChangedSymbolRefs = refs
			p.VerificationProbes[0] = probe
			raw, err := json.Marshal(probe)
			if err != nil {
				t.Fatal(err)
			}
			d := sha256.Sum256(raw)
			e.DefinitionSHA256 = hex.EncodeToString(d[:])
			x.InvocationBindingSHA256 = VerificationProbeTargetInvocationSHA256(e)
			x.ManifestSHA256 = VerificationProbeTargetManifestSHA256(x)
			if scenario == "tamper" {
				a.ModuleFunction = "adjust"
			}
			want := scenario == "unique" || scenario == "async" || scenario == "two-names"
			if got := VerificationProbeProcessMatchesTargets(p, probe, report, []string{left}); got != want {
				t.Fatalf("review eligibility=%v, want %v", got, want)
			}
		})
	}
}
