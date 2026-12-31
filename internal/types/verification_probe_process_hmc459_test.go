package types

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"testing"
)

func TestHMC459SubsetReview(t *testing.T) {
	const left, right = "pkg/client.py", "pkg/service.py"
	for _, tc := range []string{
		"subset", "partial-owner", "unrequested-hit", "import-only", "missing-declared",
		"other-file-hit-only", "duplicate-path", "mixed-symbol", "unknown-ref", "wrong-case",
		"unknown-roster", "missing-mapping", "incomplete-owners", "reordered", "truncated",
		"unexpected-file", "bad-digest", "failed", "lost-binding",
	} {
		t.Run(tc, func(t *testing.T) {
			p, probe, report := b1575TargetFixture(t)
			p.TargetPaths = []string{right, "notes.md", left}
			second := p.PatchEffect.Files[0]
			second.Path = right
			p.PatchEffect.Files = append(p.PatchEffect.Files, second)
			e := report.ExecutedCommands[0].ProbeExecution
			x := e.TargetExecution
			unused := x.Targets[0]
			unused.Path = right
			unused.Owners = slices.Clone(unused.Owners)
			for i := range unused.Owners {
				unused.Owners[i].ExecutedLines = nil
			}
			x.Targets = append(x.Targets, unused)
			paths := []string{left}
			switch tc {
			case "partial-owner":
				x.Targets[0].Owners[1].ExecutedLines = nil
			case "unrequested-hit":
				x.Targets[1].Owners[0].ExecutedLines = []int{3}
			case "import-only":
				x.Targets[0].Owners[0].Kind = "module"
				x.Targets[0].Owners[1].Kind = "class"
			case "missing-declared":
				paths = append(paths, right)
				probe.ChangedSymbolRefs = append(probe.ChangedSymbolRefs, "path:"+right)
			case "other-file-hit-only":
				paths[0] = right
				probe.ChangedSymbolRefs = []string{"path:" + right}
			case "duplicate-path":
				paths = append(paths, left)
				probe.ChangedSymbolRefs = append(probe.ChangedSymbolRefs, "path:"+left)
			case "mixed-symbol":
				probe.ChangedSymbolRefs = append(probe.ChangedSymbolRefs, "named")
			case "unknown-ref":
				probe.ChangedSymbolRefs = append(probe.ChangedSymbolRefs, "path:unknown.py")
			case "wrong-case":
				probe.ChangedSymbolRefs = []string{"path:pkg/Client.py"}
			case "unknown-roster":
				p.TargetPaths = nil
			case "missing-mapping":
				x.Targets[1].MappingComplete = false
			case "incomplete-owners":
				x.Targets[1].Owners = x.Targets[1].Owners[:1]
			case "reordered":
				slices.Reverse(x.Targets)
			case "truncated":
				x.Targets = x.Targets[:1]
			case "unexpected-file":
				x.Targets[1].Path = "wrong.py"
			case "bad-digest":
				x.Targets[1].SourceSHA256 = ""
			case "failed":
				report.ExecutedCommands[0].ExitCode = 1
			}
			// Re-bind the definition and manifest so a structural negative
			// cannot pass merely because we forgot to recompute its digest.
			p.VerificationProbes[0] = probe
			data, err := json.Marshal(probe)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(data)
			e.DefinitionSHA256 = hex.EncodeToString(sum[:])
			x.InvocationBindingSHA256 = VerificationProbeTargetInvocationSHA256(e)
			x.ManifestSHA256 = VerificationProbeTargetManifestSHA256(x)
			if tc == "lost-binding" {
				e.ExecutionID += "-different"
			}
			want := tc == "subset" || tc == "partial-owner" || tc == "unrequested-hit"
			if got := VerificationProbeProcessMatchesTargets(p, probe, report, paths); got != want {
				t.Fatalf("review eligibility=%v, want %v", got, want)
			}
			if tc == "partial-owner" && len(ResolveVerificationProbeTargetExecution(p, probe, report).Paths) != 0 {
				t.Fatal("partial review authorized whole-file proof")
			}
		})
	}
}
