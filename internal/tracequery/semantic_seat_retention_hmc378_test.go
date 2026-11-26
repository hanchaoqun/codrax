package tracequery

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// The built-in 16-seat pool keeps one representative of every family before
// it seats further members. The pool existed before the platform vocabulary,
// and the vocabulary may only add seats: a name the vocabulary owns and an
// operator pattern also classifies joins this pool, and it must keep the
// family it had there before the vocabulary, the operator pattern's class.
// The census and every published class stay the vocabulary's.

// hmc378WithoutVocabulary runs fn with an empty platform vocabulary: the same
// code, as it classified and seated before the vocabulary existed.
func hmc378WithoutVocabulary(t *testing.T, fn func()) {
	t.Helper()
	saved := semanticPlatformVocabulary
	semanticPlatformVocabulary = nil
	defer func() { semanticPlatformVocabulary = saved }()
	fn()
}

// hmc378R5Patterns are operator patterns that give the two vocabulary waits
// two different classes of their own.
var hmc378R5Patterns = []SemanticSpanPattern{
	{SemanticClass: "runtime_compile", Contains: []string{"wait for completion alloc"}},
	{SemanticClass: "texture_upload", Contains: []string{"wait for completion background"}},
}

// hmc378R5Capture: main-500 records one 300 ms and one 100 ms collection wait
// and sixteen class verifications of 150..135 ms; worker-700 records 400
// unclassified steps, so the duration bound applies.
func hmc378R5Capture(t *testing.T) string {
	t.Helper()
	type record struct {
		at, seq int
		text    string
	}
	var records []record
	push := func(at int, text string) { records = append(records, record{at, len(records), text}) }
	stamp := func(us int) string { return fmt.Sprintf("%d.%06d", 20+us/1000000, us%1000000) }
	span := func(comm string, tid, startUs, durUs int, name string) {
		push(startUs, fmt.Sprintf("%16s-%d   (  %d) [002] ....  %s: tracing_mark_write: B|%d|%s", comm, tid, tid, stamp(startUs), tid, name))
		push(startUs+durUs, fmt.Sprintf("%16s-%d   (  %d) [002] ....  %s: tracing_mark_write: E|%d", comm, tid, tid, stamp(startUs+durUs), tid))
	}
	at := 1000
	add := func(name string, durUs int) { span("main", 500, at, durUs, name); at += durUs + 200 }
	add("GC: Wait For Completion Alloc", 300000)
	for i := 0; i < 16; i++ {
		add(fmt.Sprintf("VerifyClass com.example.Ver%02d", i), 150000-i*1000)
	}
	add("GC: Wait For Completion Background", 100000)
	for i, worker := 0, 1000; i < 400; i, worker = i+1, worker+9500 {
		span("worker", 700, worker, 9000, fmt.Sprintf("plain step %03d", i))
	}
	push(0, fmt.Sprintf("%16s-%d   (  %d) [000] ....  %s: sched_switch: prev_comm=swapper prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=main next_pid=500 next_prio=120", "<idle>", 0, 0, stamp(0)))
	push(4900000, fmt.Sprintf("%16s-%d   (  %d) [000] ....  %s: sched_switch: prev_comm=main prev_pid=500 prev_prio=120 prev_state=S ==> next_comm=swapper next_pid=0 next_prio=120", "main", 500, 500, stamp(4900000)))
	sort.SliceStable(records, func(a, b int) bool { return records[a].at < records[b].at })
	var b strings.Builder
	b.WriteString("# tracer: nop\n")
	for _, r := range records {
		b.WriteString(r.text + "\n")
	}
	path := filepath.Join(t.TempDir(), "r5.ftrace")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// hmc378R5View runs one view of the capture with fresh index state and
// returns the published result as JSON and the window_stats span names.
func hmc378R5View(t *testing.T, path, view string, pid int) (string, map[string]bool) {
	t.Helper()
	idx, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	res := Run(idx, Query{View: view, PID: pid, TimeStart: 20.0, TimeEnd: 25.0})
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	if res.WindowStats != nil {
		for _, span := range res.WindowStats.TraceSpans {
			names[span.Name] = true
		}
	}
	return string(raw), names
}

// Public entry: two collection waits an operator pattern puts in two families
// of their own keep the seats they had before the vocabulary, at the target
// and at whole-window scope; the class verification the vocabulary would have
// seated in their place stays out, as it did then.
func TestHMC378OperatorClassConflictKeepsPreVocabularySeats(t *testing.T) {
	defer SetSemanticSpanPatterns(nil)
	SetSemanticSpanPatterns(hmc378R5Patterns)
	path := hmc378R5Capture(t)
	for _, pid := range []int{0, 500} {
		t.Run(fmt.Sprintf("pid=%d", pid), func(t *testing.T) {
			var before map[string]bool
			var beforeBlocking string
			hmc378WithoutVocabulary(t, func() {
				_, before = hmc378R5View(t, path, "window_stats", pid)
				beforeBlocking, _ = hmc378R5View(t, path, "critical_blocking_calls", pid)
			})
			_, after := hmc378R5View(t, path, "window_stats", pid)
			afterBlocking, _ := hmc378R5View(t, path, "critical_blocking_calls", pid)
			afterRank, _ := hmc378R5View(t, path, "root_cause_rank", pid)
			for name := range before {
				if !after[name] {
					t.Errorf("window_stats lost %q, a span it published before the vocabulary", name)
				}
			}
			const background = "GC: Wait For Completion Background"
			if !before[background] || !after[background] {
				t.Errorf("the 100 ms wait keeps its window_stats row: before=%v after=%v", before[background], after[background])
			}
			for _, name := range []string{"VerifyClass com.example.Ver14", "VerifyClass com.example.Ver15"} {
				if after[name] != before[name] {
					t.Errorf("%q: published %v, before the vocabulary %v — the vocabulary moved a seat of the built-in pool", name, after[name], before[name])
				}
			}
			if strings.Count(beforeBlocking, background) == 0 || strings.Count(afterBlocking, background) == 0 {
				t.Errorf("critical_blocking_calls keeps the 100 ms wait: before=%d after=%d",
					strings.Count(beforeBlocking, background), strings.Count(afterBlocking, background))
			}
			if !strings.Contains(afterRank, background) {
				t.Error("root_cause_rank lost the 100 ms wait")
			}
		})
	}
}

// The census reads the published families: the two waits are one gc_pause
// family there, whatever key the selection kept them by, and the class
// verification family keeps members on the board, so no family is reported
// as omitted.
func TestHMC378RetentionKeyLeavesTheFamilyCensusOnThePublishedClass(t *testing.T) {
	defer SetSemanticSpanPatterns(nil)
	SetSemanticSpanPatterns(hmc378R5Patterns)
	thread := ThreadRef{Comm: "main", PID: 500}
	var spans []TraceSpanSummary
	add := func(name string, ms float64) {
		spans = append(spans, TraceSpanSummary{Name: name, Thread: thread, StartLine: len(spans) + 1, EndLine: len(spans) + 1, DurationMs: ms,
			SemanticClass: traceSpanSemanticClass(name), Subcategory: traceSpanSubcategory(name)})
	}
	add("GC: Wait For Completion Alloc", 300)
	for i := 0; i < 16; i++ {
		add(fmt.Sprintf("VerifyClass com.example.Ver%02d", i), 150-float64(i))
	}
	add("GC: Wait For Completion Background", 100)
	hmc376SortSpans(spans)
	out, info := boundTraceMarkSpansForTarget(spans, 8, semanticSeatQuery{})
	kept := map[string]bool{}
	for _, span := range out {
		kept[span.Name] = true
	}
	if !kept["GC: Wait For Completion Background"] || kept["VerifyClass com.example.Ver14"] || kept["VerifyClass com.example.Ver15"] {
		t.Fatalf("the selection keeps the waits in the operator pattern's two families: %v", kept)
	}
	if info.totalSpans != 18 || info.keptSpans != 16 || info.totalFamilies != 2 || info.omittedFamilies != 0 || len(info.omittedRoster) != 0 {
		t.Fatalf("the census counts the published families (gc_pause and class_verification of one thread): %+v", info)
	}
}

// A vocabulary-minted shader name that an operator pattern classifies with the
// same class keeps the cache-outcome families the published key refines it
// into: a cache miss and a cache hit are two families, as they were before the
// vocabulary.
func TestHMC378RetentionKeyKeepsTheCacheOutcomeOfASameClassPattern(t *testing.T) {
	defer SetSemanticSpanPatterns(nil)
	SetSemanticSpanPatterns([]SemanticSpanPattern{{SemanticClass: "shader_compile", Contains: []string{"vkcreategraphicspipelines"}}})
	thread := ThreadRef{Comm: "RenderThread", PID: 600}
	var spans []TraceSpanSummary
	add := func(name string, ms float64) {
		spans = append(spans, TraceSpanSummary{Name: name, Thread: thread, StartLine: len(spans) + 1, EndLine: len(spans) + 1, DurationMs: ms,
			SemanticClass: traceSpanSemanticClass(name), Subcategory: traceSpanSubcategory(name)})
	}
	add("vkCreateGraphicsPipelines cache_hit", 2000)
	for i := 0; i < 16; i++ {
		add(fmt.Sprintf("VerifyClass com.example.Ver%02d", i), 800-float64(i))
	}
	add("vkCreateGraphicsPipelines cache_miss", 100)
	hmc376SortSpans(spans)
	stampShaderCacheOutcomeSubcategories(spans, spans)
	if spans[0].Subcategory != "shader_cache_hit" || spans[len(spans)-1].Subcategory != "shader_cache_miss" {
		t.Fatalf("fixture: the two pipeline creations carry their proven cache outcomes: %q %q", spans[0].Subcategory, spans[len(spans)-1].Subcategory)
	}
	out, _ := boundTraceMarkSpansForTarget(spans, 8, semanticSeatQuery{})
	kept := map[string]bool{}
	for _, span := range out {
		kept[span.Name] = true
	}
	if !kept["vkCreateGraphicsPipelines cache_miss"] || kept["VerifyClass com.example.Ver14"] {
		t.Fatalf("the cache miss is a family of its own and keeps its representative seat: %v", kept)
	}
}

// hmc378SeatNames is the name alphabet of the seat fuzz: vocabulary waits and
// collections, built-in arms, cache-outcome shader names, generic spans.
var hmc378SeatNames = []string{
	"GC: Wait For Completion Alloc", "GC: Wait For Completion Background",
	"H:SuspendTime::WaitGCFinished", "PartialGC::RunPhases", "H:FullGC::RunPhases;cause",
	"ConcurrentMarker::Mark", "vkCreateGraphicsPipelines|I38", "DDGR CreateShaderModules",
	"vkCreateGraphicsPipelines cache_hit", "vkCreateGraphicsPipelines cache_miss",
	"SharedGC::RunPhases", "Background concurrent copying GC", "GC::Sweep",
	"VerifyClass com.example.A", "VerifyClass com.example.B", "JIT compiling void a.b()",
	"worker lock wait", "plain work", "Choreographer#doFrame", "RenderFrame", "ArkVerifyPhase one",
}

// hmc378SeatPatterns are the operator pattern sets of the fuzz: none, the
// vocabulary's own classes, classes that differ from the vocabulary's, a
// class of its own for a name the vocabulary does not mint, and a pattern on a
// name a built-in arm owns.
func hmc378SeatPatterns(mode int) []SemanticSpanPattern {
	switch mode {
	case 1:
		return []SemanticSpanPattern{{SemanticClass: "gc_pause", Contains: []string{"wait for completion", "partialgc", "fullgc::runphases", "concurrentmarker::mark", "suspendtime::waitgcfinished"}},
			{SemanticClass: "shader_compile", Contains: []string{"ddgr createshadermodules", "vkcreategraphicspipelines"}}}
	case 2:
		return hmc378R5Patterns
	case 3:
		return []SemanticSpanPattern{{SemanticClass: "jit_compile", Contains: []string{"partialgc"}}, {SemanticClass: "gc_pause", Contains: []string{"plain work"}}}
	case 4:
		return []SemanticSpanPattern{{SemanticClass: "gc_pause", Contains: []string{"background concurrent copying", "sharedgc::runphases"}},
			{SemanticClass: "class_verification", Contains: []string{"arkverifyphase"}}, {SemanticClass: "runtime_compile", Contains: []string{"plain work"}}}
	case 5:
		return []SemanticSpanPattern{{SemanticClass: "runtime_compile", Contains: []string{"verifyclass", "vkcreategraphicspipelines cache"}}, {SemanticClass: "texture_upload", Contains: []string{"jit compiling"}}}
	}
	return nil
}

// hmc378SeatPopulation stamps the spans the way the stats bound receives
// them: classified, duration-sorted, cache outcomes refined.
func hmc378SeatPopulation(seed int64) ([]TraceSpanSummary, int, semanticSeatQuery) {
	r := rand.New(rand.NewSource(seed*7 + 11))
	n := 2 + r.Intn(70)
	spans := make([]TraceSpanSummary, 0, n)
	for i := 0; i < n; i++ {
		tid := 200 + r.Intn(5)
		name := hmc378SeatNames[r.Intn(len(hmc378SeatNames))]
		spans = append(spans, TraceSpanSummary{Name: name, Thread: ThreadRef{Comm: fmt.Sprintf("t%d", tid), PID: tid}, StartLine: i + 1, EndLine: i + 1,
			DurationMs: float64(1 + r.Intn(300)), SemanticClass: traceSpanSemanticClass(name), Subcategory: traceSpanSubcategory(name)})
	}
	hmc376SortSpans(spans)
	stampShaderCacheOutcomeSubcategories(spans, spans)
	max := 1 + r.Intn(24)
	seats := semanticSeatQuery{}
	if r.Intn(2) == 0 {
		seats = hmc376SeatsFor(200 + r.Intn(5))
	}
	return spans, max, seats
}

// The selection before the vocabulary is the reference algorithm of the
// HMC376 pins (hmc376PreviousBound) over the spans as they were classified
// without the vocabulary. For every operator pattern set, 8,000 seeded windows
// each: without the vocabulary the stats bound is exactly that algorithm, and
// with it every span that algorithm kept is kept.
func TestHMC378VocabularyOnlyAddsSeatsUnderOperatorPatterns(t *testing.T) {
	defer SetSemanticSpanPatterns(nil)
	for mode := 0; mode <= 5; mode++ {
		SetSemanticSpanPatterns(hmc378SeatPatterns(mode))
		lostCases, builtInOverflow := 0, 0
		first := ""
		for seed := int64(0); seed < 8000; seed++ {
			var before []TraceSpanSummary
			var max int
			hmc378WithoutVocabulary(t, func() {
				spans, m, seats := hmc378SeatPopulation(seed)
				max = m
				var info traceMarkSemanticBoundInfo
				before, info = hmc376PreviousBound(append([]TraceSpanSummary(nil), spans...), m)
				gotOut, gotInfo := boundTraceMarkSpansForTarget(append([]TraceSpanSummary(nil), spans...), m, seats)
				if !reflect.DeepEqual(gotOut, before) || !reflect.DeepEqual(gotInfo, info) {
					t.Fatalf("patterns %d seed %d: without the vocabulary the bound differs from the selection that existed before it:\n got %+v\nwant %+v", mode, seed, gotInfo, info)
				}
				if len(spans) > m && len(partitionTraceMarkSpansBySemanticOwner(spans, m).builtIn) > traceMarkSemanticSpanCap {
					builtInOverflow++
				}
			})
			spans, _, seats := hmc378SeatPopulation(seed)
			after, _ := boundTraceMarkSpansForTarget(spans, max, seats)
			kept := map[int]bool{}
			for _, span := range after {
				kept[span.StartLine] = true
			}
			var lost []string
			for _, span := range before {
				if !kept[span.StartLine] {
					lost = append(lost, fmt.Sprintf("%s@%d line %d", span.Name, span.Thread.PID, span.StartLine))
				}
			}
			if len(lost) > 0 {
				lostCases++
				if first == "" {
					first = fmt.Sprintf("seed %d max %d: %s", seed, max, strings.Join(lost, "; "))
				}
			}
		}
		if lostCases > 0 {
			t.Errorf("patterns %d: %d of 8000 windows lost spans they kept before the vocabulary; first: %s", mode, lostCases, first)
		}
		t.Logf("patterns %d: the 16-seat pool overflowed in %d of 8000 windows", mode, builtInOverflow)
		if builtInOverflow < 100 {
			t.Errorf("patterns %d: the 16-seat pool overflowed in only %d of 8000 windows; the fuzz must exercise it", mode, builtInOverflow)
		}
	}
}
