package tool

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// U-391-2 ④: the field legend travels with the view's result. Every
// launch_instances tool result the explorer receives states the legend (with
// the async pairing rule) once, right under the view heading, whatever the
// number of listed instances; the listing after it is the renderer's text
// without the legend, which the answer-stage section reads per query.

// launchResultLegendProblems checks one tool result as the explorer receives
// it (inline, or a preview when the result is over the inline cap): the view
// heading is followed by the result teaching exactly once, then the listing;
// the legend is stated once; the full result carries the view's tool text,
// which is the legend plus the section's per-query text; a preview is the
// preview of the result without the legend plus the legend; every typed
// word is in the vocabulary and no internal identifier appears. It reports
// whether the explorer received a preview and whether the result is over the
// inline cap with the legend but not without it (kept inline because the
// legend is uncharged).
func launchResultLegendProblems(t *testing.T, name string, r types.ToolResult, p tracequery.LaunchInstancesResult) (preview, flipped bool) {
	t.Helper()
	head := "## 启动实例（launch_instances）\n" + tracequery.LaunchInstancesResultTeaching + "\n\n查询窗口="
	if strings.Count(r.Summary, head) != 1 || strings.Count(r.Summary, "## 启动实例（launch_instances）") != 1 {
		t.Fatalf("%s: the result does not head the view with the legend once:\n%s", name, r.Summary)
	}
	if strings.Count(r.Summary, tracequery.LaunchInstancesLegend) != 1 || strings.Count(r.Summary, "Record completion:") != 1 ||
		strings.Count(r.Summary, tracequery.AsyncSpanPairingRule) != 1 {
		t.Fatalf("%s: the legend is not stated exactly once in the result", name)
	}
	full := r.Summary
	if preview = strings.Contains(r.Summary, "…[truncated"); preview {
		b, err := os.ReadFile(r.RawRef)
		if err != nil {
			t.Fatalf("%s: the preview's full content: %v", name, err)
		}
		full = string(b)
		block := tracequery.LaunchInstancesResultTeaching + "\n\n"
		gotWith, _ := StoreBlob(nil, "trace_query", full)
		gotWithout, _ := StoreBlob(nil, "trace_query", strings.Replace(full, block, "", 1))
		if strings.Replace(gotWith, block, "", 1) != gotWithout {
			t.Fatalf("%s: the preview with the legend is not the preview without it plus the legend", name)
		}
	}
	flipped = len(full) > MaxInlineBytes && len(full)-len(tracequery.LaunchInstancesResultTeaching)-2 <= MaxInlineBytes
	if !strings.Contains(full, TraceLaunchInstancesToolText(p)) {
		t.Fatalf("%s: the result does not carry the view's tool text", name)
	}
	if want := strings.Replace(TraceLaunchInstancesToolText(p), tracequery.LaunchInstancesResultTeaching+"\n\n", "", 1); want != TraceLaunchInstancesText(p) {
		t.Fatalf("%s: the tool text is not the legend plus the section's per-query text", name)
	}
	if problems := TraceLaunchInstancesTextProblems(full); len(problems) > 0 {
		t.Fatalf("%s: the tool result carries words outside the vocabulary or internal names %v", name, problems)
	}
	return preview, flipped
}

func TestTraceQueryLaunchInstancesResultStatesTheLegendOnce(t *testing.T) {
	path, _ := launchToolFixture(t)
	bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	several := false
	for _, c := range []struct {
		name   string
		params map[string]any
	}{
		{"all", map[string]any{}},
		{"pid600", map[string]any{"pid": 600}},
		{"pid2121", map[string]any{"pid": 2121}},
		{"pid800", map[string]any{"pid": 800}},
		{"pid7000", map[string]any{"pid": 7000}},
		{"pid600_window", map[string]any{"pid": 600, "time_start": 10.017, "time_end": 10.026}},
	} {
		params := map[string]any{"source": "path", "path": path, "view": "launch_instances"}
		for k, v := range c.params {
			params[k] = v
		}
		r, p := launchToolCall(t, bus, params)
		several = several || len(p.Instances) > 1
		launchResultLegendProblems(t, c.name, r, p)
	}
	if !several {
		t.Fatal("fixture: no query lists several instances; the once-per-result pin needs one")
	}
}

// A result whose view is unavailable is a launch_instances result too: it
// carries the legend once under the heading, then the status and reason.
func TestTraceLaunchInstancesToolTextUnavailableStatesTheLegendOnce(t *testing.T) {
	p := tracequery.LaunchInstancesResult{Status: "unavailable", Reason: "launch_instances_source_unavailable=true; several artifacts", SourcePath: "<capture>", Instances: []tracequery.LaunchInstanceView{}}
	got := TraceLaunchInstancesToolText(p)
	want := "## 启动实例（launch_instances）\n" + tracequery.LaunchInstancesResultTeaching + "\n\n查询窗口=[0.000000,0.000000]秒；来源=\"<capture>\"；状态=unavailable；原因=launch_instances_source_unavailable=true; several artifacts\n"
	if got != want {
		t.Fatalf("unavailable tool text:\n%q\nwant\n%q", got, want)
	}
	if strings.Contains(TraceLaunchInstancesText(p), "Record completion:") {
		t.Fatal("the per-query text carries the legend")
	}
}

// The checker reads every vocabulary field: the full synthetic view and the
// ownerless comment row together put a typed word in each of the 18 fields'
// slots, and every slot belongs to a vocabulary field.
func TestTraceLaunchInstancesTextSlotsReadEveryField(t *testing.T) {
	ownerless := tracequery.LaunchInstancesResult{Status: "available", SourcePath: "<capture>", Instances: []tracequery.LaunchInstanceView{},
		SourceComments: []tracequery.LaunchSourceCommentRow{{Table: "app_startup", RowID: 4, OwnerIssue: "null_reference", StartNS: 1, EndNS: 2, WindowRelation: "inside", Visibility: "typed_comment_only"}},
		Counts:         tracequery.LaunchInstancesCounts{WindowSourceComments: 1, ListedSourceComments: 1}}
	text := TraceLaunchInstancesToolText(launchTextFullView()) + TraceLaunchInstancesText(ownerless)
	read := map[string]int{}
	for _, slot := range launchTextTypedSlots {
		read[slot.field] += len(slot.re.FindAllStringSubmatch(text, -1))
	}
	fields := tracequery.LaunchPublicWordFields()
	if len(fields) != 18 || len(read) != len(fields) {
		t.Fatalf("vocabulary fields=%d, slot fields=%d", len(fields), len(read))
	}
	for _, f := range fields {
		if read[f.Field] == 0 {
			t.Fatalf("no typed word of field %s is read in the full text", f.Field)
		}
	}
	if problems := TraceLaunchInstancesTextProblems(text); len(problems) > 0 {
		t.Fatalf("full text: %v", problems)
	}
	// A word outside its field and an internal name are each found on their
	// own: the foreign word as its field and value, the name by the
	// internal-name check.
	foreign := strings.Replace(text, "；类型=container_system_launch；", "；类型=cold_start_guess；", 1)
	inside := strings.Replace(text, "；completion=closed；", "；completion=open_at_capture_end；", 1)
	if foreign == text || inside == text {
		t.Fatal("fixture: the full text states no container_system_launch kind or no closed record")
	}
	if problems := TraceLaunchInstancesTextProblems(foreign); len(problems) != 1 || problems[0] != "kind=cold_start_guess" {
		t.Fatalf("the checker missed a foreign kind: %v", problems)
	}
	if problems := TraceLaunchInstancesTextProblems(inside); len(problems) == 0 || problems[0] != "completion=open_at_capture_end" {
		t.Fatalf("the checker missed an internal completion value: %v", problems)
	}
	internal := text + "launch_tokens/v1"
	problems := TraceLaunchInstancesTextProblems(internal)
	if len(problems) == 0 || len(problems) != len(tracequery.LaunchInstancesInternalNameProblems(internal)) {
		t.Fatalf("the checker missed an internal name or reported a word problem: %v", problems)
	}
}

// HMC-04.3 X3 on the explorer's surface: on the 75-capture corpus every
// public query the census makes (the whole-capture roster and one query per
// process) is made through the trace_query tool; each result states the legend
// once under the heading, its text and the per-query text the answer-stage
// section reads carry only vocabulary words and no internal identifier.
func TestHMC043X3LaunchInstancesToolTextCorpus(t *testing.T) {
	root, factsPath := os.Getenv("CODRAX_HMC043_X3_CORPUS_ROOT"), os.Getenv("CODRAX_HMC043_X3_CENSUS_FACTS")
	if root == "" || factsPath == "" {
		t.Skip("set CODRAX_HMC043_X3_CORPUS_ROOT and CODRAX_HMC043_X3_CENSUS_FACTS for the 75-capture lane")
	}
	f, err := os.Open(factsPath)
	if err != nil {
		t.Fatal(err)
	}
	var captures []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		if s := sc.Text(); strings.HasPrefix(s, "# ") {
			captures = append(captures, strings.TrimPrefix(s, "# "))
		}
	}
	f.Close()
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(captures) != 75 {
		t.Fatalf("census captures=%d want 75", len(captures))
	}
	queries, previews, flipped := 0, 0, 0
	count := func(preview, flip bool) {
		queries++
		if preview {
			previews++
		}
		if flip {
			flipped++
		}
	}
	for _, rel := range captures {
		bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
		path := filepath.Join(root, rel)
		r, roster := launchToolCall(t, bus, map[string]any{"source": "path", "path": path, "view": "launch_instances"})
		count(launchResultLegendProblems(t, rel, r, roster))
		if problems := TraceLaunchInstancesTextProblems(TraceLaunchInstancesText(roster)); len(problems) > 0 {
			t.Fatalf("%s: section text %v", rel, problems)
		}
		for _, h := range roster.Hosts {
			r, p := launchToolCall(t, bus, map[string]any{"source": "path", "path": path, "view": "launch_instances", "pid": h.HostPID})
			count(launchResultLegendProblems(t, fmt.Sprintf("%s pid=%d", rel, h.HostPID), r, p))
			if problems := TraceLaunchInstancesTextProblems(TraceLaunchInstancesText(p)); len(problems) > 0 {
				t.Fatalf("%s pid=%d: section text %v", rel, h.HostPID, problems)
			}
		}
	}
	t.Logf("captures=%d public queries=%d legend=%d B per result; previews=%d (text without the legend over the %d B inline cap); kept inline by the uncharged legend=%d",
		len(captures), queries, len(tracequery.LaunchInstancesResultTeaching)+2, previews, MaxInlineBytes, flipped)
}

// The legend moved from the tool schema to the result, so the blob store
// charges it to neither budget: a result is inline exactly when its text
// without the legend is, and a preview shows the legend plus every listing
// line the preview without the legend shows. The span is the exact
// heading-plus-legend text at a line start and nothing else.
func TestTraceQueryLaunchInstancesLegendIsUnchargedByTheBlobStore(t *testing.T) {
	path, _ := launchToolFixture(t)
	bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	r, _ := launchToolCall(t, bus, map[string]any{"source": "path", "path": path, "view": "launch_instances"})
	if strings.Contains(r.Summary, "…[truncated") {
		t.Fatal("fixture result is not inline")
	}
	block := tracequery.LaunchInstancesResultTeaching + "\n\n"
	with := r.Summary
	without := strings.Replace(with, block, "", 1)
	if strings.Count(with, block) != 1 || len(with)-len(without) != len(block) {
		t.Fatalf("the result does not carry the legend block once")
	}
	spans := traceQuerySummaryUnchargedSpans(with)
	if len(spans) != 1 || with[spans[0].start:spans[0].end] != block || !strings.HasSuffix(with[:spans[0].start], "\n## 启动实例（launch_instances）\n") {
		t.Fatalf("the uncharged span is not the legend block under the heading: %+v", spans)
	}
	if len(traceQuerySummaryUnchargedSpans(without)) != 0 || len(traceQuerySummaryUnchargedSpans(strings.Replace(with, "\n## 启动实例", "\nx## 启动实例", 1))) != 0 {
		t.Fatal("a text without the legend under a heading at a line start has an uncharged span")
	}
	origMax, origHead, origTail := MaxInlineBytes, previewHeadBytes, previewTailBytes
	t.Cleanup(func() { MaxInlineBytes, previewHeadBytes, previewTailBytes = origMax, origHead, origTail })
	// Inline exactly when the text without the legend is.
	MaxInlineBytes = len(without)
	if got, ref := StoreBlob(nil, "trace_query", with); got != with || ref != "" {
		t.Fatalf("a result whose text without the legend fits inline was cut (%d of %d B)", len(got), len(with))
	}
	MaxInlineBytes = len(without) - 1
	if got, _ := StoreBlob(nil, "trace_query", with); got == with {
		t.Fatal("a result whose text without the legend does not fit stayed inline")
	}
	// A preview: the head cut falls inside the listing; the preview with the
	// legend is the preview without it plus the legend.
	at := strings.Index(with, block)
	MaxInlineBytes, previewHeadBytes, previewTailBytes = len(without)/2, at+(len(without)-at)/3, 256
	gotWith, _ := StoreBlob(nil, "trace_query", with)
	gotWithout, _ := StoreBlob(nil, "trace_query", without)
	if !strings.Contains(gotWith, block) || strings.Replace(gotWith, block, "", 1) != gotWithout || !strings.Contains(gotWithout, "…[truncated ") {
		t.Fatalf("the preview with the legend is not the preview without it plus the legend:\n%s\n----\n%s", gotWith, gotWithout)
	}
	// With a rank preview span before it, the spans stay ordered.
	rank := hmc377R16PreviewHeader(1) + hmc377R16PreviewRow(1, hmc377R16ShortFields)
	both := rank + with
	if s := traceQuerySummaryUnchargedSpans(both); len(s) != 2 || s[0].start >= s[1].start || both[s[1].start:s[1].end] != block {
		t.Fatalf("spans out of order: %+v", s)
	}
	both = with + rank
	if s := traceQuerySummaryUnchargedSpans(both); len(s) != 2 || s[0].start >= s[1].start || both[s[0].start:s[0].end] != block {
		t.Fatalf("spans out of order: %+v", s)
	}
}
