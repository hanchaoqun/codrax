package tool

import (
	"context"
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestNativeFirstDispatchSurvivesExactPreflightPublication(t *testing.T) {
	_, toolResult, _ := runtimeWakeFixture(t)
	var base types.ObservationRecord
	for _, r := range toolResult.Observations {
		if d, _, ok := types.DecodeTraceWakeupFirstDispatch(r); ok && d.CPU == 0 {
			base = r
			break
		}
	}
	if base.ID == "" {
		t.Fatal("expected live native CPU0 switch-in witness")
	}
	repo := t.TempDir()
	carrier := func(path string) types.RuntimeArtifactPreflightProfile {
		return types.RuntimeArtifactPreflightProfile{Active: true, Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: path, Carrier: "attachment"}}}
	}
	compile := func(x types.ObservationRecord, path string) types.ObservationRecord {
		tr := toolResult
		tr.Observations = []types.ObservationRecord{x}
		l := types.CompileObservationLedger(types.ObservationLedgerInput{RepoRoot: repo, RuntimeArtifactPreflight: carrier(path), ToolResults: []types.ToolResult{tr}})
		for _, r := range l.Records {
			if r.ID == base.ID {
				return r
			}
		}
		t.Fatal("lost wake observation")
		return types.ObservationRecord{}
	}
	copyWire := func(r types.ObservationRecord) types.ObservationRecord {
		var c types.ObservationRecord
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(b, &c); err != nil {
			t.Fatal(err)
		}
		return c
	}
	original := append([]string(nil), base.RichNotes...)
	path := base.SourceRef.Path
	qualified := compile(base, path)
	want, event, _ := types.DecodeTraceWakeupFirstDispatch(base)
	d, e, ok := types.DecodeTraceWakeupFirstDispatch(qualified)
	if !ok || d.Line != want.Line || d.Timestamp != want.Timestamp || d.CPU != want.CPU || e.Wakee != event.Wakee || d.Binding == want.Binding ||
		!strings.HasPrefix(qualified.SourceRef.ArtifactID, "runtime_artifact:") || !reflect.DeepEqual(qualified.SupportRefs, base.SupportRefs) {
		t.Fatalf("preflight rebound the wrong operands: before=%+v after=%+v valid=%t", want, d, ok)
	}
	if !reflect.DeepEqual(original, base.RichNotes) {
		t.Fatal("ledger rewrote original tool evidence")
	}
	for _, r := range []types.ObservationRecord{compile(base, path), compile(qualified, path), copyWire(qualified), compile(copyWire(qualified), path)} {
		rebound, _, ok := types.DecodeTraceWakeupFirstDispatch(r)
		if !ok || rebound != d || !reflect.DeepEqual(qualified.RichNotes, r.RichNotes) {
			t.Fatal("qualified receipt not idempotent through rebuild/serialization")
		}
	}
	for _, tc := range []struct {
		name    string
		prepare func(types.ObservationRecord) types.ObservationRecord
	}{
		{"raw replay lacking live issuance", copyWire},
		{"changed physical capture", func(r types.ObservationRecord) types.ObservationRecord {
			r.SourceRef.CaptureIdentityPath = filepath.Join(repo, "different.ftrace")
			return r
		}},
		{"changed payload generation", func(r types.ObservationRecord) types.ObservationRecord { r.SourceRef.PayloadRef += "another"; return r }},
		{"changed original locator", func(r types.ObservationRecord) types.ObservationRecord { r.SourceRef.RawRef += "another"; return r }},
		{"changed query", func(r types.ObservationRecord) types.ObservationRecord {
			r.SourceRef.QueryScopeID += "another"
			return r
		}},
		{"changed clock", func(r types.ObservationRecord) types.ObservationRecord { r.SourceRef.TimeDomain += "another"; return r }},
		{"changed source lines", func(r types.ObservationRecord) types.ObservationRecord {
			r.SupportRefs = []string{"another:5"}
			return r
		}},
		{"model claimed source", func(r types.ObservationRecord) types.ObservationRecord { r.Producer = "model"; return r }},
		{"model inference", func(r types.ObservationRecord) types.ObservationRecord {
			r.ClaimAuthority = types.ObservationClaimAuthorityModelInference
			return r
		}},
		{"modified note despite preserved digest", func(r types.ObservationRecord) types.ObservationRecord {
			r.RichNotes = append([]string(nil), r.RichNotes...)
			for i, n := range r.RichNotes {
				if strings.HasPrefix(n, types.TraceNoteKeyWakeupMeasuredWait+"=") {
					r.RichNotes[i] = n + " "
				}
			}
			return r
		}},
		{"canonical replay with corrupted id", func(types.ObservationRecord) types.ObservationRecord {
			r := copyWire(qualified)
			r.SourceRef.ArtifactID = "wrong"
			return r
		}},
		{"preflight must not elevate a model claim", func(types.ObservationRecord) types.ObservationRecord {
			r := copyWire(qualified)
			r.Origin = types.AnswerEvidenceOriginSystemInference
			return r
		}},
		{"preflight before claim inference must not revive a damaged receipt", func(types.ObservationRecord) types.ObservationRecord {
			r := copyWire(qualified)
			r.Origin = types.AnswerEvidenceOriginSystemInference
			r.ClaimAuthority = "foreign"
			return r
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := compile(tc.prepare(base), path)
			if _, _, ok := types.DecodeTraceWakeupFirstDispatch(row); ok {
				t.Fatal("preflight elevated invalid witness")
			}
		})
	}
	// Dropping a disqualified extension must preserve unrelated publication
	// fields, including fields not understood by this version.
	replay := copyWire(qualified)
	replay.Origin, replay.ClaimAuthority = types.AnswerEvidenceOriginSystemInference, "foreign"
	const prefix = types.TraceNoteKeyWakeupMeasuredWait + "="
	fields := func(r types.ObservationRecord) map[string]json.RawMessage {
		for _, note := range r.RichNotes {
			if raw, ok := strings.CutPrefix(note, prefix); ok {
				var m map[string]json.RawMessage
				if err := json.Unmarshal([]byte(raw), &m); err != nil {
					t.Fatal(err)
				}
				return m
			}
		}
		t.Fatal("missing measured wait")
		return nil
	}
	wantFields := fields(replay)
	wantFields["extra_publication"] = json.RawMessage(`{"large":9007199254740993}`)
	for i, n := range replay.RichNotes {
		if strings.HasPrefix(n, prefix) {
			b, err := json.Marshal(wantFields)
			if err != nil {
				t.Fatal(err)
			}
			replay.RichNotes[i] = prefix + string(b)
		}
	}
	delete(wantFields, "first_dispatch")
	if !reflect.DeepEqual(wantFields, fields(compile(replay, path))) {
		t.Fatal("stripping invalid first dispatch affected other measured wait fields or restored dispatch")
	}
	// A distinct preflight source does not rewrite the original (still a
	// valid observation of path, not of the unrelated attachment).
	other := compile(base, filepath.Join(repo, "different.ftrace"))
	if got, _, ok := types.DecodeTraceWakeupFirstDispatch(other); !ok || got != want || other.SourceRef.ArtifactID != base.SourceRef.ArtifactID {
		t.Fatal("foreign source performed a rebind")
	}
}

func TestNativeFirstDispatchPreflightUsesPlatformIdentityKey(t *testing.T) {
	path, _ := filepath.Abs("../../eval/fixtures/hmosperf_sleep_summary/events.systrace")
	idx, err := tracequery.BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	q := tracequery.Query{View: "wakeup_chain", PID: 41, TimeStart: 10.001, TimeEnd: 10.012, MinDurationMs: .1}
	native := tracequery.Run(idx, q)
	const published = "C:/Traces/Original.ftrace"
	native.SourcePath, native.TraceArtifacts[0].SourcePath = published, published
	rows := traceQueryTypedObservations(native, "trace_query", "payload", "raw", "", time.Time{}, q)
	for _, tc := range []struct {
		name, path string
		matched    bool
	}{{"same Windows file", "c:/TRACES/original.ftrace", true}, {"other Windows file", "c:/TRACES/other.ftrace", false}} {
		t.Run(tc.name, func(t *testing.T) {
			in := types.ObservationLedgerInput{RuntimeArtifactPreflight: types.RuntimeArtifactPreflightProfile{Active: true, Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: tc.path, Carrier: "attachment"}}}, ToolResults: []types.ToolResult{{ToolName: "trace_query", Success: true, Observations: rows}}}
			count := 0
			for _, r := range types.CompileObservationLedger(in).Records {
				if _, _, ok := types.DecodeTraceWakeupFirstDispatch(r); !ok {
					continue
				}
				count++
				if strings.HasPrefix(r.SourceRef.ArtifactID, "runtime_artifact:") != tc.matched || r.SourceRef.Path != published ||
					len(r.SupportRefs) != 1 || !strings.HasPrefix(r.SupportRefs[0], published+":") {
					t.Fatal("relabeled physical source or matched a foreign file")
				}
			}
			if count != 2 {
				t.Fatalf("wanted both native dispatches; got %d", count)
			}
		})
	}
}

func TestNativeFirstDispatchRetainedHistoryPreflight(t *testing.T) {
	ctx, tr, _ := runtimeWakeFixture(t)
	var path string
	for _, r := range tr.Observations {
		if _, _, ok := types.DecodeTraceWakeupFirstDispatch(r); ok {
			path = r.SourceRef.Path
			break
		}
	}
	if path == "" || ctx.Mutable.NativeFactRetentionStatus().RetainedQueries == 0 {
		t.Fatal("no true native retention setup")
	}
	ctx.RuntimeArtifactPreflight = types.RuntimeArtifactPreflightProfile{Active: true, Artifacts: []types.RuntimeArtifactPreflightArtifact{{Kind: "trace", Source: path, Carrier: "attachment"}}}
	ctx.Mutable.PublishTurnAArtifacts(types.TurnAArtifacts{}, types.TurnAHandoffHistoryCompacted)
	ctx.Mutable.ResetDispatchToolResults()
	in := types.ObservationLedgerInputFromBusContext(ctx, 64)
	if len(in.ToolResults) != 1 {
		t.Fatalf("retained native query missing: %d", len(in.ToolResults))
	}
	n := 0
	for _, r := range types.CompileObservationLedger(in).Records {
		if _, _, ok := types.DecodeTraceWakeupFirstDispatch(r); ok {
			if !strings.HasPrefix(r.SourceRef.ArtifactID, "runtime_artifact:") {
				t.Fatal("retention missed preflight")
			}
			n++
		}
	}
	if n != 2 {
		t.Fatalf("retention lost %d/2 live dispatches", 2-n)
	}
}
