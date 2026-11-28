package tool

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// HMC §378 RE-B1 rung (ingest), R-378-7 §3: an answer request names a trace
// file by its file name, stated once with its path. A citation whose file is
// exactly a stated name is read by every validator as that path, through the
// real answer tools; the model's spelling stays the displayed one, and no
// prose field is touched. These tests are D1–D6 of design_v2_compaction §5.

const traceFileCitationName = "cold-start.ftrace"

// traceFileCitationBus is an answer-tool bus whose request stated one trace
// file: an attached capture outside the work directory.
func traceFileCitationBus(t *testing.T) (*types.BusContext, string) {
	t.Helper()
	captures := t.TempDir()
	path := filepath.Join(captures, traceFileCitationName)
	body := "# capture header\nmain-11 (11) [000] .... 1.000000: sched_switch: prev_comm=main prev_pid=11\nmain-11 (11) [000] .... 1.000500: sched_wakeup: comm=worker pid=22\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	bus := newV2TestBusContext()
	bus.RepoRoot, bus.WorkDir = t.TempDir(), t.TempDir()
	bus.AttachedHitraceSource = path
	bus.Mutable.SetAnswerRequestTraceFiles(map[string]string{traceFileCitationName: path})
	return bus, path
}

// traceFileCitationDoc is a document citing one line of the capture with a
// quote that is not that line's text, under the given citation file.
func traceFileCitationDoc(file string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{
		"blocks":    []any{map[string]any{"id": "b1", "kind": "summary", "text": "The main thread switched out at 1.000000 s (" + traceFileCitationName + ")."}},
		"citations": []any{map[string]any{"file": file, "line": 2, "quote": "main thread slept for a long time"}},
	})
	return raw
}

// emitTraceFileCitation runs the full answer tool and returns its result
// summary and the persisted document.
func emitTraceFileCitation(t *testing.T, bus *types.BusContext, payload json.RawMessage) (string, *types.AnswerDocumentV2) {
	t.Helper()
	res, err := (&EmitAnswerDocument{}).Execute(bus, payload)
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	return res.Summary, bus.Mutable.AnswerDocumentV2()
}

func traceFileQuoteCaveats(doc *types.AnswerDocumentV2) []string {
	var out []string
	if doc == nil {
		return nil
	}
	for _, caveat := range doc.Caveats {
		if strings.HasPrefix(strings.TrimSpace(caveat), artifactQuoteMismatchCaveatPrefixZH) || strings.HasPrefix(strings.TrimSpace(caveat), artifactQuoteMismatchCaveatPrefixEN) {
			out = append(out, caveat)
		}
	}
	return out
}

// D1: the capture lies outside the work directory; a citation by the stated
// file name is quote-checked like one by the full path.
func TestTraceFileNameCitationIsQuoteCheckedAgainstTheStatedCapture(t *testing.T) {
	bus, _ := traceFileCitationBus(t)
	summary, doc := emitTraceFileCitation(t, bus, traceFileCitationDoc(traceFileCitationName))
	if doc == nil {
		t.Fatalf("the answer was not accepted: %s", summary)
	}
	if got := traceFileQuoteCaveats(doc); len(got) != 1 {
		t.Fatalf("a citation by the stated file name of a capture outside the work directory must be checked against that capture: caveats %q", doc.Caveats)
	}
	// The model's spelling stays the displayed one.
	if doc.Citations[0].File != traceFileCitationName {
		t.Fatalf("the persisted citation file was rewritten: %q", doc.Citations[0].File)
	}
}

// D2: the same answer by name and by path gives the same persisted document
// (but for the displayed file spelling) and the same tool result.
func TestTraceFileNameCitationIsTheSameAnswerAsThePathCitation(t *testing.T) {
	byName, _ := traceFileCitationBus(t)
	byPath, path := traceFileCitationBus(t)
	// Both buses must name the same capture path for a byte comparison.
	byName.AttachedHitraceSource = path
	byName.Mutable.SetAnswerRequestTraceFiles(map[string]string{traceFileCitationName: path})
	nameSummary, nameDoc := emitTraceFileCitation(t, byName, traceFileCitationDoc(traceFileCitationName))
	pathSummary, pathDoc := emitTraceFileCitation(t, byPath, traceFileCitationDoc(path))
	if nameDoc == nil || pathDoc == nil {
		t.Fatalf("both answers must be accepted: name=%v path=%v", nameDoc != nil, pathDoc != nil)
	}
	if strings.ReplaceAll(nameSummary, traceFileCitationName, path) != strings.ReplaceAll(pathSummary, traceFileCitationName, path) {
		t.Fatalf("tool results differ:\n name: %s\n path: %s", nameSummary, pathSummary)
	}
	display := *nameDoc
	display.Citations = append([]types.Citation(nil), nameDoc.Citations...)
	display.Citations[0].File = path
	a, _ := json.Marshal(&display)
	b, _ := json.Marshal(pathDoc)
	if string(a) != string(b) {
		t.Fatalf("persisted documents differ beyond the displayed file:\n name: %s\n path: %s", a, b)
	}
}

// D3 and the namesake rule: a name no request stated, or one that also names
// a work-directory file, keeps today's meaning.
func TestTraceFileNameCitationResolvesOnlyAStatedNameNamingNothingElse(t *testing.T) {
	unstated, _ := traceFileCitationBus(t)
	unstated.Mutable.SetAnswerRequestTraceFiles(nil)
	_, doc := emitTraceFileCitation(t, unstated, traceFileCitationDoc(traceFileCitationName))
	if doc == nil || len(traceFileQuoteCaveats(doc)) != 0 {
		t.Fatalf("an unstated name must not be resolved: %+v", doc)
	}
	namesake, _ := traceFileCitationBus(t)
	if err := os.WriteFile(filepath.Join(namesake.WorkDir, traceFileCitationName), []byte("# capture header\nmain thread slept for a long time\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, doc = emitTraceFileCitation(t, namesake, traceFileCitationDoc(traceFileCitationName))
	if doc == nil || len(traceFileQuoteCaveats(doc)) != 0 {
		t.Fatalf("a name that also names a work-directory file keeps meaning that file: caveats %q", doc.Caveats)
	}
}

// D4: a stored-result citation by its path and by its base name meets the
// same code with and without stated trace files.
func TestTraceFileNameCitationLeavesStoredResultCitationsAlone(t *testing.T) {
	for _, file := range []string{".codrax/blob/trace-query-result-aaaa.json", "trace-query-result-aaaa.json"} {
		with, _ := traceFileCitationBus(t)
		without, _ := traceFileCitationBus(t)
		without.Mutable.SetAnswerRequestTraceFiles(nil)
		without.RepoRoot, without.WorkDir, without.AttachedHitraceSource = with.RepoRoot, with.WorkDir, with.AttachedHitraceSource
		a, docA := emitTraceFileCitation(t, with, traceFileCitationDoc(file))
		b, docB := emitTraceFileCitation(t, without, traceFileCitationDoc(file))
		ja, _ := json.Marshal(docA)
		jb, _ := json.Marshal(docB)
		if a != b || string(ja) != string(jb) {
			t.Fatalf("%s: stated trace files changed a stored-result citation:\n%s\n%s", file, a, b)
		}
	}
}

// D5: ingest reads the citation's file field only; a name in prose is never
// touched.
func TestTraceFileNameCitationLeavesProseAlone(t *testing.T) {
	bus, path := traceFileCitationBus(t)
	_, doc := emitTraceFileCitation(t, bus, traceFileCitationDoc(traceFileCitationName))
	if doc == nil || !strings.Contains(doc.Blocks[0].Text, "("+traceFileCitationName+")") || strings.Contains(doc.Blocks[0].Text, path) {
		t.Fatalf("block text was rewritten: %+v", doc)
	}
}

// D6: the patch tool reads an appended or replacing citation by name the same
// way.
func TestTraceFileNameCitationIsResolvedInThePatchTool(t *testing.T) {
	for _, op := range []string{"append_citations", "replace_citations"} {
		bus, path := traceFileCitationBus(t)
		if _, doc := emitTraceFileCitation(t, bus, json.RawMessage(`{"blocks":[{"id":"b1","kind":"summary","text":"The main thread switched out at 1.000000 s."}]}`)); doc == nil {
			t.Fatal("fixture: the base answer was not accepted")
		}
		patch, _ := json.Marshal(map[string]any{op: []any{map[string]any{"file": traceFileCitationName, "line": 2, "quote": "main thread slept for a long time"}}})
		res, err := (&EmitAnswerDocumentPatch{}).Execute(bus, patch)
		if err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		doc := bus.Mutable.AnswerDocumentV2()
		if doc == nil || len(traceFileQuoteCaveats(doc)) != 1 {
			t.Fatalf("%s: the patched citation by name must be checked against %s: %s %+v", op, path, res.Summary, doc)
		}
	}
}

// The one decode of an answer's citations is the context-aware one: no other
// function turns model citations into typed citations.
func TestAnswerCitationsAreDecodedInOnePlace(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(raw), "\n") {
			if strings.Contains(line, "convertEmitCitationsToTyped(") && !strings.Contains(line, "func convertEmitCitationsToTyped(") &&
				!(file == "emit_answer_document_v2.go" && strings.Contains(line, "out := convertEmitCitationsToTyped(in)")) {
				t.Errorf("%s decodes citations without the answer request's trace files: %s", file, strings.TrimSpace(line))
			}
		}
	}
}

// A citation the draft carried before the request stated its name (a
// recovered or inherited citation) is read by name when the patch is
// validated, like a freshly decoded one.
func TestTraceFileNameCitationOfTheDraftIsResolvedWhenThePatchIsValidated(t *testing.T) {
	bus, _ := traceFileCitationBus(t)
	stated := bus.Mutable
	files := map[string]string{traceFileCitationName: bus.AttachedHitraceSource}
	stated.SetAnswerRequestTraceFiles(nil)
	if _, doc := emitTraceFileCitation(t, bus, traceFileCitationDoc(traceFileCitationName)); doc == nil || len(traceFileQuoteCaveats(doc)) != 0 {
		t.Fatalf("fixture: the draft is accepted without a resolution: %+v", doc)
	}
	stated.SetAnswerRequestTraceFiles(files)
	res, err := (&EmitAnswerDocumentPatch{}).Execute(bus, json.RawMessage(`{"replace_blocks":[{"id":"b1","kind":"summary","text":"The main thread switched out at 1.000000 s, as recorded."}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if doc := bus.Mutable.AnswerDocumentV2(); doc == nil || len(traceFileQuoteCaveats(doc)) != 1 {
		t.Fatalf("the inherited citation by name was not checked at the patch: %s", res.Summary)
	}
}

// The degraded export reads a recovered citation by name as the stated
// capture.
func TestTraceFileNameCitationIsResolvedInTheDegradedExport(t *testing.T) {
	bus, _ := traceFileCitationBus(t)
	doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "b1", Kind: types.BlockSummary, Text: "recovered"}},
		Citations: []types.Citation{{File: traceFileCitationName, Line: 2, Quote: "main thread slept for a long time"}}}
	MaterializeDeterministicAnswerSectionsForDegradedDoc(bus, doc)
	if len(traceFileQuoteCaveats(doc)) != 1 || doc.Citations[0].File != traceFileCitationName {
		t.Fatalf("the degraded export did not check the recovered citation by name: %q", doc.Caveats)
	}
}

// D2 for a capture the investigation queried by path, not attached: the
// answer by name and by path is the same answer, here through the
// current-source citation rules a name and a path meet differently.
func TestTraceFileNameCitationOfAQueriedCaptureIsTheSameAnswerAsThePathCitation(t *testing.T) {
	for _, ext := range []string{".ftrace", ".data"} {
		build := func() (*types.BusContext, string) {
			bus, attached := traceFileCitationBus(t)
			path := strings.TrimSuffix(attached, ".ftrace") + ext
			if err := os.Rename(attached, path); err != nil {
				t.Fatal(err)
			}
			name := filepath.Base(path)
			bus.AttachedHitraceSource = ""
			bus.Mutable.SetAnswerRequestTraceFiles(map[string]string{name: path})
			return bus, path
		}
		byName, path := build()
		byPath, _ := build()
		byPath.Mutable.SetAnswerRequestTraceFiles(map[string]string{filepath.Base(path): path})
		name := filepath.Base(path)
		nameSummary, nameDoc := emitTraceFileCitation(t, byName, traceFileCitationDoc(name))
		pathSummary, pathDoc := emitTraceFileCitation(t, byPath, traceFileCitationDoc(path))
		if (nameDoc == nil) != (pathDoc == nil) {
			t.Fatalf("%s: one spelling is accepted and the other is not:\n name: %s\n path: %s", ext, nameSummary, pathSummary)
		}
		if nameDoc == nil {
			continue
		}
		display := *nameDoc
		display.Citations = append([]types.Citation(nil), nameDoc.Citations...)
		for i := range display.Citations {
			if display.Citations[i].File == name {
				display.Citations[i].File = path
			}
		}
		a, _ := json.Marshal(&display)
		b, _ := json.Marshal(pathDoc)
		if string(a) != string(b) {
			t.Fatalf("%s: persisted documents differ beyond the displayed file:\n name: %s\n path: %s", ext, a, b)
		}
	}
}

// D6 with the D2 shape: a citation appended or replacing by name in the patch
// tool is the same patched answer as by path, for a queried capture whose
// file type is not a known trace extension.
func TestTraceFileNameCitationInThePatchToolIsTheSameAnswerAsThePathCitation(t *testing.T) {
	for _, op := range []string{"append_citations", "replace_citations"} {
		build := func() (*types.BusContext, string) {
			bus, attached := traceFileCitationBus(t)
			path := strings.TrimSuffix(attached, ".ftrace") + ".data"
			if err := os.Rename(attached, path); err != nil {
				t.Fatal(err)
			}
			bus.AttachedHitraceSource = ""
			bus.Mutable.SetAnswerRequestTraceFiles(map[string]string{filepath.Base(path): path})
			if _, doc := emitTraceFileCitation(t, bus, json.RawMessage(`{"blocks":[{"id":"b1","kind":"summary","text":"The main thread switched out at 1.000000 s."}]}`)); doc == nil {
				t.Fatal("fixture: the base answer was not accepted")
			}
			return bus, path
		}
		patch := func(bus *types.BusContext, file string) (string, *types.AnswerDocumentV2) {
			raw, _ := json.Marshal(map[string]any{op: []any{map[string]any{"file": file, "line": 2, "quote": "main thread slept for a long time"}}})
			res, err := (&EmitAnswerDocumentPatch{}).Execute(bus, raw)
			if err != nil {
				t.Fatalf("%s: %v", op, err)
			}
			return res.Summary, bus.Mutable.AnswerDocumentV2()
		}
		byName, path := build()
		byPath, _ := build()
		nameSummary, nameDoc := patch(byName, filepath.Base(path))
		pathSummary, pathDoc := patch(byPath, path)
		display := *nameDoc
		display.Citations = append([]types.Citation(nil), nameDoc.Citations...)
		for i := range display.Citations {
			if display.Citations[i].File == filepath.Base(path) {
				display.Citations[i].File = path
			}
		}
		a, _ := json.Marshal(&display)
		b, _ := json.Marshal(pathDoc)
		if string(a) != string(b) || len(nameDoc.Citations) != 1 {
			t.Fatalf("%s: the patch by name is not the patch by path:\n name: %s\n path: %s\n %s\n %s", op, a, b, nameSummary, pathSummary)
		}
	}
}
