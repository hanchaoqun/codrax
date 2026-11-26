package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The wire compaction (llm.CompactToolSchemas) shares repeated subtrees only
// in a tool schema of at least 16 KiB; a smaller schema is sent as it is. Wire
// bytes are therefore not monotonic in canonical bytes: a change that shrinks
// the answer schema below the threshold can send more bytes than before.
// The source-title rung (R-378-7a) shrinks the answer schema of every state
// with source-owned choices, so its smallest gate state is pinned: there the
// parameters sent on the wire stay above the threshold, which only a
// compacted schema of at least 16 KiB can do (critic-model N2/N4).
//
// Opt-in, like TestReplayReproducesRecordedFirstRequests: CODRAX_REPLAY_STATES
// names the states directory, CODRAX_REPLAY_WORK_BASE the work base, and the
// state's capture variable its pinned capture.

// replaySmallestGateState is the gate state whose finalizer answer schema is
// the smallest: s376B (NetEase reboot cold start, TID 11077), 99,150 B of tool
// schemas before the rung and 72,263 B with it, of which 48,426 B are wire
// parameters (lane reb1s, the instrument's gate entries rung off and on).
const replaySmallestGateState = "s376B"

// replayWireCompactionThresholdBytes is the size from which
// llm.CompactToolSchemas compacts a tool's parameters
// (internal/llm/schema_compaction.go, compactToolParameters).
const replayWireCompactionThresholdBytes = 16 * 1024

func TestFinalizerAnswerSchemaOfTheSmallestGateStateStaysAboveTheWireCompactionThreshold(t *testing.T) {
	statesDir := os.Getenv(replayStatesEnv)
	if statesDir == "" {
		t.Skipf("%s is not set: it names the directory of replay state scripts, which live outside the repository with the captures they pin", replayStatesEnv)
	}
	workBase := os.Getenv(replayWorkBaseEnv)
	if workBase == "" {
		t.Fatalf("%s is not set: a replay needs a short directory to create its run directory in", replayWorkBaseEnv)
	}
	state, err := loadReplayState(filepath.Join(statesDir, replaySmallestGateState))
	if err != nil {
		t.Fatal(err)
	}
	capture := os.Getenv(state.Capture.Env)
	if capture == "" {
		t.Fatalf("%s is not set: it names the capture state %s pins", state.Capture.Env, state.Name)
	}
	sum, size, err := sha256File(capture)
	if err != nil {
		t.Fatal(err)
	}
	if sum != state.Capture.SHA256 || size != state.Capture.Bytes {
		t.Fatalf("capture %s=%s is not the pinned one", state.Capture.Env, capture)
	}
	layout, err := newReplayLayout(workBase, state, os.Getenv(replayRunDirEnv))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(layout.Root) })
	if err := seedReplayRepo(filepath.Join(replayRepoRoot(t), state.Run.RepoFixture), layout.Repo, state.Run.Branch); err != nil {
		t.Fatal(err)
	}
	out := runReplay(t, state, replayInputs{CapturePath: capture, Layout: layout, EndAt: types.AgentFinalizer})
	if out.Divergence != nil {
		t.Fatal(out.Divergence)
	}
	if !out.Ended || out.FinalizerRefusal != nil || out.FinalizerToolBytes == 0 {
		t.Fatalf("the finalizer's first request of %s was not handed to its model (ended=%t refusal=%v): %v", state.Name, out.Ended, out.FinalizerRefusal, out.RunErr)
	}
	// The guard counts a tool as name + description + wire parameters, and
	// the first request offers emit_answer_document alone. Its description
	// is longest when every block kind is listed (no semantic view), so the
	// difference is a lower bound of the parameters sent.
	longest := (&tool.EmitAnswerDocument{}).DescriptionFor(&types.AgentContext{})
	parameters := out.FinalizerToolBytes - len((&tool.EmitAnswerDocument{}).Name()) - len(longest)
	t.Logf("%s: tool schemas %d B, wire parameters at least %d B, threshold %d B", state.Name, out.FinalizerToolBytes, parameters, replayWireCompactionThresholdBytes)
	if parameters < replayWireCompactionThresholdBytes {
		t.Fatalf("%s: the answer schema's wire parameters may be %d B, below the %d-B compaction threshold: wire bytes would no longer follow canonical bytes; measure the state rung off and on before changing the schema further", state.Name, parameters, replayWireCompactionThresholdBytes)
	}
}
