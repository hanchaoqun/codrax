package tool

import (
	"bufio"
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

// launchResultLegendProblems checks one tool result: the view heading is
// followed by the result teaching exactly once, then the listing; the legend
// is stated once in the whole result; every typed word is in the
// vocabulary and no internal identifier appears.
func launchResultLegendProblems(t *testing.T, name string, r types.ToolResult, p tracequery.LaunchInstancesResult) {
	t.Helper()
	head := "## 启动实例（launch_instances）\n" + tracequery.LaunchInstancesResultTeaching + "\n\n查询窗口="
	if strings.Count(r.Summary, head) != 1 || strings.Count(r.Summary, "## 启动实例（launch_instances）") != 1 {
		t.Fatalf("%s: the result does not head the view with the legend once:\n%s", name, r.Summary)
	}
	if strings.Count(r.Summary, tracequery.LaunchInstancesLegend) != 1 || strings.Count(r.Summary, "Record completion:") != 1 ||
		strings.Count(r.Summary, tracequery.AsyncSpanPairingRule) != 1 {
		t.Fatalf("%s: the legend is not stated exactly once in the result", name)
	}
	if !strings.Contains(r.Summary, TraceLaunchInstancesToolText(p)) {
		t.Fatalf("%s: the result does not carry the view's tool text", name)
	}
	if want := strings.Replace(TraceLaunchInstancesToolText(p), tracequery.LaunchInstancesResultTeaching+"\n\n", "", 1); want != TraceLaunchInstancesText(p) {
		t.Fatalf("%s: the tool text is not the legend plus the section's per-query text", name)
	}
	if problems := TraceLaunchInstancesTextProblems(r.Summary); len(problems) > 0 {
		t.Fatalf("%s: the tool result carries words outside the vocabulary or internal names %v", name, problems)
	}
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
	// One word outside its field, one internal name: both found.
	bad := strings.Replace(text, "；类型=container_activity；", "；类型=container_app；", 1) + "launch_tokens/v1"
	if problems := TraceLaunchInstancesTextProblems(bad); len(problems) < 2 {
		t.Fatalf("the checker missed a foreign kind or an internal name: %v", problems)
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
	queries := 0
	for _, rel := range captures {
		bus, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
		path := filepath.Join(root, rel)
		r, roster := launchToolCall(t, bus, map[string]any{"source": "path", "path": path, "view": "launch_instances"})
		launchResultLegendProblems(t, rel, r, roster)
		if problems := TraceLaunchInstancesTextProblems(TraceLaunchInstancesText(roster)); len(problems) > 0 {
			t.Fatalf("%s: section text %v", rel, problems)
		}
		queries++
		for _, h := range roster.Hosts {
			r, p := launchToolCall(t, bus, map[string]any{"source": "path", "path": path, "view": "launch_instances", "pid": h.HostPID})
			launchResultLegendProblems(t, rel, r, p)
			if problems := TraceLaunchInstancesTextProblems(TraceLaunchInstancesText(p)); len(problems) > 0 {
				t.Fatalf("%s pid=%d: section text %v", rel, h.HostPID, problems)
			}
			queries++
		}
	}
	t.Logf("captures=%d public queries=%d legend=%d B per result", len(captures), queries, len(tracequery.LaunchInstancesResultTeaching))
}
