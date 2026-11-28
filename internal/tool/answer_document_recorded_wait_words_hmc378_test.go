package tool

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/render"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A classified marker says one of two things about the thread that records it:
// the thread performs the work, or it is parked until other work ends. Every
// reader cell that names such a row words it by that stance: a recorded wait is
// 「已记录的等待」 / "recorded wait", the phrase the occupancy table prints for
// it; a row the thread executes keeps the words of executed work. Public
// trace_query entry and real delivery on synthetic captures; a typed row where
// no small capture reaches the cell.

const (
	hmc378WaitMarker = "GC: Wait For Completion Alloc"
	hmc378WorkMarker = "SuspendAllForGC"
)

type hmc378Query struct {
	path  string
	views []string
	extra map[string]any
}

func hmc378RankedQuery(path string) hmc378Query {
	return hmc378Query{path: path, views: []string{"wakeup_chain", "root_cause_rank"}}
}

// hmc378Deliver answers every query for thread 100 over [10.0, 10.31) through
// the public entry and returns the delivered document in both languages.
func hmc378Deliver(t *testing.T, queries ...hmc378Query) (zh, en string) {
	t.Helper()
	bus := hmc378Results(t, queries...)
	deliver := func(language string) string {
		out := newBusForMutationTest()
		out.Language = language
		out.AnalysisIR = bus.AnalysisIR
		out.ToolResults = bus.ToolResults
		doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "s1", Kind: types.BlockSummary, Text: "probe."}}}
		res, err := ApplyAndPersistMutation(out, "test_emit", types.NewReplaceAllMutation(doc), nil, time.Now())
		if err != nil || !res.Success {
			t.Fatalf("apply (%s): %v %s", language, err, res.Summary)
		}
		return render.RenderAnswerDocument(out.Mutable.AnswerDocumentV2(), language)
	}
	return deliver("zh"), deliver("en")
}

func hmc378Results(t *testing.T, queries ...hmc378Query) *types.BusContext {
	t.Helper()
	hmc176DisableExternalProviders(t)
	ctx, _, _ := hmc17NamedPathContext(t)
	bus := newBusForMutationTest()
	bus.AnalysisIR = &types.AnalysisIR{RequestModel: types.RequestModel{Intent: types.IntentTrace, Scenario: types.ScenarioPerformanceBottleneck}}
	for _, q := range queries {
		for _, view := range q.views {
			params := map[string]any{"source": "path", "path": q.path, "view": view, "pid": 100, "target_scope": "thread", "time_start": 10.0, "time_end": 10.31}
			for k, v := range q.extra {
				params[k] = v
			}
			r := hmc17NamedQuery(t, ctx, params)
			if !r.Success {
				t.Fatalf("%s: %s", view, r.Summary)
			}
			bus.ToolResults = append(bus.ToolResults, r)
		}
	}
	return bus
}

// hmc378OwnMarkerCapture: main-100 records name over [10.010, 10.030) and is on
// a CPU for all of it; its only sleep, from 10.050 to 10.200 (ended by
// waker-150), lies outside the marker. The marker therefore meets no wait of
// the dependency chain and is seated on the thread's own basis.
func hmc378OwnMarkerCapture(t *testing.T, name string) string {
	t.Helper()
	var c hmc376Trace
	c.run(10.000000, "main", 100, 100, 1)
	c.run(10.000100, "waker", 150, 100, 2)
	c.span(10.010000, 10.030000, "main", 100, 100, 1, name)
	c.sleep(10.050000, "main", 100, 100, 1)
	c.add(10.200000, "waker", 150, 100, 2, "sched_wakeup: comm=main pid=100 prio=120 target_cpu=001")
	c.run(10.200100, "main", 100, 100, 1)
	c.sleep(10.300000, "main", 100, 100, 1)
	return c.write(t)
}

// hmc378BystanderCapture: main-100 sleeps from 10.010 to 10.200 and is woken by
// waker-150. Thread side-(300+i) of another process records names[i] over
// 279.000 ms of the window and has no relation to that wait.
func hmc378BystanderCapture(t *testing.T, names ...string) string {
	t.Helper()
	var c hmc376Trace
	c.run(10.000000, "main", 100, 100, 1)
	c.run(10.000100, "waker", 150, 100, 2)
	c.sleep(10.010000, "main", 100, 100, 1)
	for i, name := range names {
		shift := float64(i) * 1e-5
		c.run(10.000200+shift, "side", 300+i, 300, 3+i)
		c.span(10.001000+shift, 10.280000+shift, "side", 300+i, 300, 3+i, name)
		c.sleep(10.002000+shift, "side", 300+i, 300, 3+i)
	}
	c.add(10.200000, "waker", 150, 100, 2, "sched_wakeup: comm=main pid=100 prio=120 target_cpu=001")
	c.run(10.200100, "main", 100, 100, 1)
	c.sleep(10.300000, "main", 100, 100, 1)
	return c.write(t)
}

// hmc378Section returns the delivered section under an H2 heading, up to the
// next H2.
func hmc378Section(doc, heading string) string {
	_, rest, ok := strings.Cut("\n"+doc, "\n## "+heading+"\n")
	if !ok {
		return ""
	}
	body, _, _ := strings.Cut(rest, "\n## ")
	return body
}

type hmc378Words struct {
	label   string
	present []string
	absent  []string
}

func hmc378AssertWords(t *testing.T, face, text string, words hmc378Words) {
	t.Helper()
	for _, want := range words.present {
		if !strings.Contains(text, want) {
			t.Errorf("%s %s: missing %q", face, words.label, want)
		}
	}
	for _, not := range words.absent {
		if strings.Contains(text, not) {
			t.Errorf("%s %s: must not carry %q", face, words.label, not)
		}
	}
}

// The words of executed work, on the Chinese and the English face. No reader
// cell may put one of them on a recorded wait.
var (
	hmc378WorkWordsZH = []string{"语义优化候选", "语义优化span", "确定性优化点", "· 优化点", "| 优化点 |", "优化点·未入", "确定性优化·候选", "目标自身·确定性优化", "· 语义优化 "}
	hmc378WorkWordsEN = []string{"semantic-optimization candidate", "semantic optimization span", "Deterministic Optimization Points", "| Optimization point |",
		"· optimize", "optimization point", "deterministic-optimization", "causal position: semantic", "causal position: deterministic optimization", "· semantic leads"}
)

// The main tree, the table section, the node details and the evidence index of
// a capture whose only classified marker is recorded by the analysed thread and
// by the thread that passes its wakeup on. Every value is the one the face
// prints today; only the words of the rows follow the stance.
func TestHMC378ReaderWordsARecordedWaitOnEveryCellOfItsRow(t *testing.T) {
	const tableValuesRelay, tableValuesMain = "| 189.300ms | 188.300ms | 60.7% | E6(+1) |", "| 240.000ms | 188.500ms | 60.8% | E8(+1) |"
	t.Run("a recorded wait", func(t *testing.T) {
		zh, en := hmc378Deliver(t, hmc378RankedQuery(hmc378RecordedWaitCapture(t, hmc378WaitMarker)))
		hmc378AssertWords(t, "zh", zh, hmc378Words{"tree, details and index",
			[]string{
				"  · 已记录的等待·置信中·修向 内存\n",
				"│ · 已记录的等待·置信中·修向 内存\n",
				"  · 已记录的等待·GC暂停 · span 位于 main-100 内\n",
				"- 因果位置: 已记录的等待(链上参与根因排序)\n",
				"- 影响形态: 已记录的等待·GC暂停\n",
				"因果位置：已记录的等待 · 根因排序 #1 ·",
				"因果位置：已记录的等待 · 根因排序 #2 ·",
			},
			append([]string{"已记录的等待候选", "已记录的等待·GC暂停 · 优化点", "已记录的等待·GC暂停 · 已记录的等待"}, hmc378WorkWordsZH...)})
		hmc378AssertWords(t, "en", en, hmc378Words{"tree, details and index",
			[]string{
				"  · recorded wait · confidence mid · fix-direction memory\n",
				"  · recorded wait·GC pause · span inside main-100\n",
				"- causal position: recorded wait (on-chain root-cause ranking participant)\n",
				"- impact shape: recorded wait·GC pause\n",
				"causal position: recorded wait · root-cause rank #1 ·",
			},
			append([]string{"recorded-wait candidate", "recorded wait candidate"}, hmc378WorkWordsEN...)})
		// The table: its own heading, introduction and first column head; the
		// two value columns and every value as before.
		if got, want := hmc378Section(zh, "已记录的等待"), "\ntrace 中已记录的等待(线程停在该标记内等待其他工作完成，这段时间不属于确定性工作):每行分别列出原始窗内墙钟与估算优化潜力；后者仅在存在精确链上归因时发布。时长与 E# 证据均可经证据索引定位到 trace 行号区间。\n\n"+
			"| 已记录的等待 | 类别 | 宿主线程 | 窗内 span 墙钟 | 估算优化潜力 | 潜力占窗% | 证据 |\n|---|---|---|---|---|---|---|\n"+
			"| "+hmc378WaitMarker+" | GC暂停 | relay-200 "+tableValuesRelay+"\n| "+hmc378WaitMarker+" | GC暂停 | main-100 "+tableValuesMain+"\n"; got != want {
			t.Errorf("zh table of recorded waits:\n got %q\nwant %q", got, want)
		}
		if got, want := hmc378Section(en, "Recorded Waits"), "\nRecorded waits found in the trace (the thread is parked inside the marker until other work finishes; this time is not deterministic work): each row separates raw in-window wall time from modeled potential; the latter is published only when precise on-chain attribution is available. Durations and E# tags resolve to trace line spans via the evidence index.\n\n"+
			"| Recorded wait | Class | Host thread | In-window span wall time | modeled potential | Potential % of window | Evidence |\n|---|---|---|---|---|---|---|\n"+
			"| "+hmc378WaitMarker+" | gc_pause | relay-200 "+tableValuesRelay+"\n| "+hmc378WaitMarker+" | gc_pause | main-100 "+tableValuesMain+"\n"; got != want {
			t.Errorf("en table of recorded waits:\n got %q\nwant %q", got, want)
		}
	})
	t.Run("executed work", func(t *testing.T) {
		zh, en := hmc378Deliver(t, hmc378RankedQuery(hmc378RecordedWaitCapture(t, hmc378WorkMarker)))
		hmc378AssertWords(t, "zh", zh, hmc378Words{"every cell keeps its words",
			[]string{
				"│ · 语义优化候选·置信中·修向 内存\n",
				"│ · 语义优化span·GC暂停 · 优化点\n",
				"\n## 确定性优化点\n\ntrace 中的确定性语义优化阶段(类校验/JIT编译/着色器编译/运行时编译/纹理上传/GC暂停等):每行分别列出原始窗内墙钟与估算优化潜力；后者仅在存在精确链上归因时发布。时长与 E# 证据均可经证据索引定位到 trace 行号区间。\n\n| 优化点 | 类别 | 宿主线程 | 窗内 span 墙钟 | 估算优化潜力 | 潜力占窗% | 证据 |\n",
				"- 因果位置: 确定性优化点(链上参与根因排序)\n",
				"- 影响形态: 语义优化span·GC暂停\n",
				"因果位置：确定性优化点 · 根因排序 #1 ·",
				"·目标自身·确定性优化 [",
			},
			[]string{"已记录的等待"}})
		hmc378AssertWords(t, "en", en, hmc378Words{"every cell keeps its words",
			[]string{
				"│ · semantic-optimization candidate · confidence mid · fix-direction memory\n",
				"│ · semantic optimization span·GC pause · optimize\n",
				"\n## Deterministic Optimization Points\n\nDeterministic semantic optimization stages found in the trace (class verification, JIT, shader or runtime compilation, texture upload, and explicit GC pauses): each row separates raw in-window wall time from modeled potential; the latter is published only when precise on-chain attribution is available. Durations and E# tags resolve to trace line spans via the evidence index.\n\n| Optimization point | Class | Host thread | In-window span wall time | modeled potential | Potential % of window | Evidence |\n",
				"- causal position: semantic (on-chain root-cause ranking participant)\n",
				"- impact shape: semantic optimization span·GC pause\n",
				"causal position: deterministic optimization · root-cause rank #1 ·",
			},
			[]string{"ecorded wait", "ecorded Wait", "ecorded-wait"}})
	})
}

// Threads with no relation to the analysed wait: two record a wait, two execute
// a collection step. The overview counts the two kinds on separate rows, the
// adjacent stanza words each row by its stance, and the rows are listed in two
// sibling tables: executed work under the optimization heading, recorded waits
// under their own.
func TestHMC378ReaderKeepsRecordedWaitsApartFromExecutedWork(t *testing.T) {
	zh, en := hmc378Deliver(t, hmc378RankedQuery(hmc378BystanderCapture(t, hmc378WaitMarker, hmc378WaitMarker, hmc378WorkMarker, hmc378WorkMarker)))
	for _, face := range []struct {
		language, text                                 string
		workCensus, waitCensus                         *regexp.Regexp
		workTable, waitTable, workHead, waitHead       string
		waitStanza, workStanza, waitDetail, workDetail string
	}{
		{"zh", zh,
			regexp.MustCompile(`(?m)^· 语义优化 +◇ 2 行\(GC暂停2,最大 279\.000ms \[E\d+\(\+2\)\]\)见邻近段$`),
			regexp.MustCompile(`(?m)^· 已记录的等待 +◇ 2 行\(GC暂停2,最大 279\.000ms \[E\d+\(\+2\)\]\)见邻近段$`),
			"确定性优化点", "已记录的等待", "| 优化点 | 类别 |", "| 已记录的等待 | 类别 |",
			"      · 已记录的等待·GC暂停\n", "      · 语义优化span·GC暂停 · 优化点\n",
			"- 因果位置: 已记录的等待(非根因)\n", "- 因果位置: 确定性优化点(优化项,非根因)\n"},
		{"en", en,
			regexp.MustCompile(`(?m)^· semantic leads +◇ 2 row\(s\) \(GC pause 2; largest 279\.000ms \[E\d+\(\+2\)\]\) — see the adjacent stanza$`),
			regexp.MustCompile(`(?m)^· recorded waits +◇ 2 row\(s\) \(GC pause 2; largest 279\.000ms \[E\d+\(\+2\)\]\) — see the adjacent stanza$`),
			"Deterministic Optimization Points", "Recorded Waits", "| Optimization point | Class |", "| Recorded wait | Class |",
			"      · recorded wait·GC pause\n", "      · semantic optimization span·GC pause · optimize\n",
			"- causal position: recorded wait (not a root cause)\n", "- causal position: semantic (optimization item, not a root cause)\n"},
	} {
		if !face.workCensus.MatchString(face.text) || !face.waitCensus.MatchString(face.text) {
			t.Errorf("%s overview: the two executing rows and the two recorded waits are counted on separate rows; got\n%s",
				face.language, strings.Join(regexp.MustCompile(`(?m)^· .*◇.*$`).FindAllString(face.text, -1), "\n"))
		}
		work, wait := hmc378Section(face.text, face.workTable), hmc378Section(face.text, face.waitTable)
		if strings.Count(work, "| "+hmc378WorkMarker+" |") != 2 || strings.Contains(work, hmc378WaitMarker) || !strings.Contains(work, face.workHead) {
			t.Errorf("%s: the table %q lists the two executing rows and no recorded wait:\n%s", face.language, face.workTable, work)
		}
		if strings.Count(wait, "| "+hmc378WaitMarker+" |") != 2 || strings.Contains(wait, hmc378WorkMarker) || !strings.Contains(wait, face.waitHead) {
			t.Errorf("%s: the table %q lists the two recorded waits and no executed work:\n%s", face.language, face.waitTable, wait)
		}
		if at, next := strings.Index(face.text, "\n## "+face.workTable+"\n"), strings.Index(face.text, "\n## "+face.waitTable+"\n"); at < 0 || next < at {
			t.Errorf("%s: the table of recorded waits follows the table of executed work (at %d, %d)", face.language, at, next)
		}
		for _, c := range []struct {
			line string
			want int
		}{{face.waitStanza, 2}, {face.workStanza, 2}, {face.waitDetail, 2}, {face.workDetail, 2}} {
			if got := strings.Count(face.text, c.line); got != c.want {
				t.Errorf("%s: %q appears %d times, want %d", face.language, c.line, got, c.want)
			}
		}
	}
}

// A row of the dependency chain that holds no seat on the ranking board is
// listed under the mention obligation. Its word and the reading note that
// explains the word name the row by its stance.
func TestHMC378MentionObligationWordFollowsTheStance(t *testing.T) {
	const noteTailZH = "保留链上语义线索及该行已发布的时长和计量范围；这一展示标记不授予目标自身运行时间口径或根因榜位。"
	const noteTailEN = " preserves on-chain semantic clues and the row's published duration and measurement scope; this display marker does not grant target-self running-time caliber or a ranking position."
	chainOnly := func(name string) hmc378Query {
		return hmc378Query{path: hmc378RecordedWaitCapture(t, name), views: []string{"wakeup_chain"}, extra: map[string]any{"include_window_stats": true}}
	}
	waitZH, waitEN := hmc378Deliver(t, chainOnly(hmc378WaitMarker))
	hmc378AssertWords(t, "zh", waitZH, hmc378Words{"a recorded wait",
		[]string{"· 已记录的等待·未入根因排序 · 已记录的等待·GC暂停\n", "- `已记录的等待·未入根因排序前N`" + noteTailZH, "· span 位于 main-100 内\n"},
		hmc378WorkWordsZH})
	hmc378AssertWords(t, "en", waitEN, hmc378Words{"a recorded wait",
		[]string{"· recorded wait · not on the root-cause board · recorded wait·GC pause\n", "- `recorded wait · below the top-N root-cause board`" + noteTailEN},
		hmc378WorkWordsEN})
	workZH, workEN := hmc378Deliver(t, chainOnly(hmc378WorkMarker))
	hmc378AssertWords(t, "zh", workZH, hmc378Words{"executed work",
		[]string{"  优化点·未入根因排序 · [E", "- `优化点·未入根因排序前N`" + noteTailZH}, []string{"已记录的等待"}})
	hmc378AssertWords(t, "en", workEN, hmc378Words{"executed work",
		[]string{"· optimization point · not on the root-cause board · semantic optimization span·GC pause\n", "- `optimization point · below the top-N root-cause board`" + noteTailEN},
		[]string{"ecorded wait"}})
}

// The mention obligation has a second seat: a row the engine merged into a
// family takes the cause grammar, and its identity line carries the word. The
// word and its reading note follow the stance on that seat as well.
func TestHMC378MentionObligationOnAFamilyRowFollowsTheStance(t *testing.T) {
	render := func(span, lang string) string {
		projection := revisit76UXR1MentionFloorProjection()
		row := &projection.SemanticSpans[0]
		row.Object, row.SemanticClass, row.SpanName = "gc_pause", "gc_pause", span
		row.FamilyMemberCount, row.FamilyMemberMaxMS, row.FamilyMemberMinMS = 3, 1.2, 0.4
		row.FamilyFoldCaliber, row.FamilyMemberSumMS = "interval_union", 2.4
		row.FamilyMemberRoster = []string{span + " 1.200ms"}
		var b strings.Builder
		for _, block := range runtimeTraceCausalProjectionCluster(projection, lang, runtimeTraceProjUserFocus{}) {
			b.WriteString(block.Text + "\n")
		}
		return b.String()
	}
	hmc378AssertWords(t, "zh", render(hmc378WaitMarker, "zh"), hmc378Words{"a recorded wait",
		[]string{"  · 已记录的等待·已记录的等待·未入根因排序前1·置信中\n", "- `已记录的等待·未入根因排序前N`保留链上语义线索"},
		hmc378WorkWordsZH})
	hmc378AssertWords(t, "en", hmc377Joined(render(hmc378WaitMarker, "en")), hmc378Words{"a recorded wait",
		[]string{"·recordedwait·recordedwait·belowthetop-1root-causeboard·confidencemid", "-`recordedwait·belowthetop-Nroot-causeboard`preserveson-chainsemanticclues"},
		[]string{"optimizationpoint", "semantic-optimizationcandidate"}})
	hmc378AssertWords(t, "zh", render(hmc378WorkMarker, "zh"), hmc378Words{"executed work",
		[]string{"  · 语义优化候选·优化点·未入根因排序前1·置信中\n", "- `优化点·未入根因排序前N`保留链上语义线索"},
		[]string{"已记录的等待"}})
	hmc378AssertWords(t, "en", hmc377Joined(render(hmc378WorkMarker, "en")), hmc378Words{"executed work",
		[]string{"·semantic-optimizationcandidate·optimizationpoint·belowthetop-1root-causeboard·confidencemid", "-`optimizationpoint·belowthetop-Nroot-causeboard`preserveson-chainsemanticclues"},
		[]string{"ecordedwait"}})
}

// A marker of the analysed thread that meets no wait of its dependency chain is
// seated on the thread's own basis. The credential on the row, on its overview
// row and in the reading note names what the marker records.
func TestHMC378OwnMarkerCredentialFollowsTheStance(t *testing.T) {
	const noteTailZH = "凭证的项目按目标自身语义片段墙钟的窗内投影并集计量；这不是目标全部运行时间或仅 CPU 执行时间，不扩展到其他线程，也不新增唤醒关系。"
	const noteTailEN = " use the in-window projection union of the target's own semantic-span wall clock; this is neither total target running time nor CPU execution time alone, does not extend to other threads, and adds no wakeup relationship."
	waitZH, waitEN := hmc378Deliver(t, hmc378RankedQuery(hmc378OwnMarkerCapture(t, hmc378WaitMarker)))
	hmc378AssertWords(t, "zh", waitZH, hmc378Words{"a recorded wait",
		[]string{" main-100 · GC暂停 ·目标自身·已记录的等待 [E", "  · 已记录的等待·目标自身·已记录的等待·置信中·修向 内存\n", "- 仅带`目标自身·已记录的等待`" + noteTailZH},
		hmc378WorkWordsZH})
	hmc378AssertWords(t, "en", hmc377Joined(waitEN), hmc378Words{"a recorded wait",
		[]string{"main-100·GCpause·target-self·recorded-wait[E", "·recordedwait·target-self·recorded-wait·confidencemid·fix-directionmemory",
			strings.ReplaceAll("- Only rows marked `target-self·recorded-wait`"+noteTailEN, " ", "")},
		[]string{"deterministic-optimization", "semantic-optimizationcandidate", "semanticoptimizationspan"}})
	workZH, workEN := hmc378Deliver(t, hmc378RankedQuery(hmc378OwnMarkerCapture(t, hmc378WorkMarker)))
	hmc378AssertWords(t, "zh", workZH, hmc378Words{"executed work",
		[]string{" main-100 · GC暂停 ·目标自身·确定性优化 [E", "  · 语义优化候选·目标自身·确定性优化·置信中·修向 内存\n", "- 仅带`目标自身·确定性优化`" + noteTailZH},
		[]string{"已记录的等待"}})
	hmc378AssertWords(t, "en", hmc377Joined(workEN), hmc378Words{"executed work",
		[]string{"main-100·GCpause·target-self·deterministic-optimization[E", strings.ReplaceAll("- Only rows marked `target-self·deterministic-optimization`"+noteTailEN, " ", "")},
		[]string{"ecordedwait", "ecorded-wait"}})
}

// The overview's row of a classified marker beside the chain says what the
// marker is. A recorded wait is no optimization candidate there either.
func TestHMC378AdjacentOverviewWordFollowsTheStance(t *testing.T) {
	for _, c := range []struct {
		span, class, zh, en string
		waits               bool
	}{
		{hmc378WaitMarker, "gc_pause", "·已记录的等待", "·recorded-wait", true},
		{hmc378WorkMarker, "gc_pause", "·确定性优化·候选", "·deterministic-optimization·candidate", false},
	} {
		for _, zh := range []bool{true, false} {
			projection := elimBoardProjection()
			row := uxr1AdjacentNode("E-asem", c.class, c.class, 2, 2.388, 510)
			row.SemanticClass, row.SpanName = c.class, c.span
			projection.AdjacentCauses[1] = row
			_, fence := elimRenderOverview(t, projection, zh)
			line := ""
			for _, candidate := range elimOverviewMemberLines(fence) {
				if strings.Contains(candidate, "2.388ms") {
					line = candidate
				}
			}
			want, other := c.zh, "·确定性优化·候选"
			if !zh {
				want, other = c.en, "·deterministic-optimization·candidate"
			}
			if line == "" || !strings.Contains(line, " "+want+" ") {
				t.Errorf("%s (zh=%v): the overview row wears %q:\n%s", c.span, zh, want, fence)
			}
			if c.waits && (strings.Contains(line, other) || strings.Contains(line, "候选") || strings.Contains(line, "candidate")) {
				t.Errorf("%s (zh=%v): a recorded wait is no optimization candidate: %s", c.span, zh, line)
			}
		}
	}
}

// Two captures compared: each side's largest executed work and largest recorded
// wait have a column of their own, shown only when a side has such a row.
func TestHMC378ComparisonViewKeepsRecordedWaitsInTheirOwnColumn(t *testing.T) {
	cells := func(doc, firstColumn string) (head []string, rows [][]string) {
		for _, line := range strings.Split(doc, "\n") {
			if !strings.HasPrefix(line, "| ") {
				continue
			}
			parts := strings.Split(strings.Trim(line, "| "), " | ")
			switch {
			case head == nil && parts[0] == firstColumn:
				head = parts
			case head != nil && len(rows) < 2 && len(parts) == len(head) && strings.HasSuffix(parts[0], "synthetic.ftrace"):
				rows = append(rows, parts)
			}
		}
		return head, rows
	}
	waitSide := func() hmc378Query { return hmc378RankedQuery(hmc378BystanderCapture(t, hmc378WaitMarker)) }
	workSide := func() hmc378Query { return hmc378RankedQuery(hmc378BystanderCapture(t, hmc378WorkMarker)) }
	for _, c := range []struct {
		label          string
		first, second  hmc378Query
		work, wait     []string // the two cells per side; nil = the column is not shown
		workEN, waitEN []string
	}{
		{"a wait on one side, executed work on the other", waitSide(), workSide(),
			[]string{"—", hmc378WorkMarker + " 279.000ms(占窗90%)"}, []string{hmc378WaitMarker + " 279.000ms(占窗90%)", "—"},
			[]string{"—", hmc378WorkMarker + " 279.000ms (90% of window)"}, []string{hmc378WaitMarker + " 279.000ms (90% of window)", "—"}},
		{"waits on both sides", waitSide(), waitSide(),
			nil, []string{hmc378WaitMarker + " 279.000ms(占窗90%)", hmc378WaitMarker + " 279.000ms(占窗90%)"},
			nil, []string{hmc378WaitMarker + " 279.000ms (90% of window)", hmc378WaitMarker + " 279.000ms (90% of window)"}},
		{"executed work on both sides", workSide(), workSide(),
			[]string{hmc378WorkMarker + " 279.000ms(占窗90%)", hmc378WorkMarker + " 279.000ms(占窗90%)"}, nil,
			[]string{hmc378WorkMarker + " 279.000ms (90% of window)", hmc378WorkMarker + " 279.000ms (90% of window)"}, nil},
	} {
		zh, en := hmc378Deliver(t, c.first, c.second)
		for _, face := range []struct {
			language, text, first, workHead, waitHead string
			work, wait                                []string
		}{
			{"zh", zh, "trace 文件", "确定性优化点", "已记录的等待", c.work, c.wait},
			{"en", en, "Trace file", "Deterministic optimization", "Recorded wait", c.workEN, c.waitEN},
		} {
			head, rows := cells(face.text, face.first)
			if len(rows) != 2 {
				t.Fatalf("%s %s: no comparison table of two sides", c.label, face.language)
			}
			for _, column := range []struct {
				head string
				want []string
			}{{face.workHead, face.work}, {face.waitHead, face.wait}} {
				at := slices.Index(head, column.head)
				if (at >= 0) != (column.want != nil) {
					t.Errorf("%s %s: column %q shown = %v, want %v: %v", c.label, face.language, column.head, at >= 0, column.want != nil, head)
					continue
				}
				if at >= 0 && (rows[0][at] != column.want[0] || rows[1][at] != column.want[1]) {
					t.Errorf("%s %s: column %q reads %q / %q, want %q / %q", c.label, face.language, column.head, rows[0][at], rows[1][at], column.want[0], column.want[1])
				}
			}
		}
	}
}

// With no cause on the chain, the conclusion and the comparison's first cell
// name the window's largest classified marker. A recorded wait is named as one,
// and the note that points at a column points at the column that holds it.
func TestHMC378ConclusionWithoutAChainNamesTheMarkerByItsStance(t *testing.T) {
	for _, c := range []struct {
		span, class    string
		leadZH, leadEN string
		noteZH, noteEN string
	}{
		{hmc378WaitMarker, "gc_pause",
			"未定位到链上主根因；窗口内最大已记录的等待: " + hmc378WaitMarker + " 83.893ms(占其查询窗9%,已记录的等待·无唤醒链,见背景压力段)",
			"no on-chain primary root cause located; largest in-window recorded wait: " + hmc378WaitMarker + " 83.893ms (9% of its query window, recorded wait · no wakeup chain; see the background-pressure stanza)",
			"(存在已记录的等待: " + hmc378WaitMarker + " 83.893ms 占其查询窗9%,见已记录的等待列)",
			" (recorded wait present: " + hmc378WaitMarker + " 83.893ms, 9% of its query window; see the recorded-wait column)"},
		{"JIT compiling android.content.pm.Foo", "jit_compile",
			"未定位到链上主根因；窗口内最大语义优化span: JIT compiling android.content.pm.Foo 83.893ms(占其查询窗9%,语义优化span·无唤醒链,见背景压力段)",
			"no on-chain primary root cause located; largest in-window semantic optimization span: JIT compiling android.content.pm.Foo 83.893ms (9% of its query window, semantic optimization span · no wakeup chain; see the background-pressure stanza)",
			"(存在确定性优化点: JIT compiling android.content.pm.Foo 83.893ms 占其查询窗9%,见优化点列)",
			" (deterministic optimization point present: JIT compiling android.content.pm.Foo 83.893ms, 9% of its query window; see the optimization column)"},
	} {
		projection := dcsSemanticSourceWindowProjection()
		projection.SemanticSpans[0].SpanName, projection.SemanticSpans[0].SemanticClass, projection.SemanticSpans[0].Object = c.span, c.class, c.class
		for _, zh := range []bool{true, false} {
			model := buildRuntimeTraceProjTreeModel(projection, nil, zh)
			lead, note := c.leadEN, c.noteEN
			if zh {
				lead, note = c.leadZH, c.noteZH
			}
			if got := runtimeTraceProjSemanticLeadText(projection.SemanticSpans[0], model, zh); got != lead {
				t.Errorf("%s (zh=%v) conclusion:\n got %q\nwant %q", c.span, zh, got, lead)
			}
			if got := runtimeTraceProjCompareOptimizationPresenceNote(model, zh); got != note {
				t.Errorf("%s (zh=%v) note beside an unlocated cause:\n got %q\nwant %q", c.span, zh, got, note)
			}
		}
	}
}

// A row made of other rows carries no decision of its own: it is worded as a
// recorded wait only when every member records one. A row that inherited the
// name of a wait but holds executed work keeps the words of executed work.
func TestHMC378MergedRowIsARecordedWaitOnlyWhenEveryMemberWaits(t *testing.T) {
	span := func(name string, count int, everyMemberWaits bool) types.TraceCausalProjectionNode {
		return types.TraceCausalProjectionNode{Role: types.TraceCausalRoleSemanticSpan, Predicate: "trace_semantic_span", Subject: "side-300",
			SpanName: name, MergedCount: count, MergedRecordsWait: everyMemberWaits, ImpactMS: 7, EffectiveImpactMS: 7}
	}
	ranked := func(name string) types.TraceCausalProjectionNode {
		return types.TraceCausalProjectionNode{Role: types.TraceCausalRoleRootCauseContext, Predicate: "root_cause_secondary", Subject: "side-300",
			Object: "gc_pause", TypeToken: "gc_pause", SemanticClass: "gc_pause", SpanName: name, Rank: 2, Tier: "secondary",
			ChainRelevance: "on_chain", ImpactMS: 7, EffectiveImpactMS: 7}
	}
	type cellWords struct{ layer, position, action, shape, category string }
	wait := map[bool]cellWords{
		true:  {"已记录的等待", "已记录的等待(非根因)", "已记录的等待", "已记录的等待", "已记录的等待"},
		false: {"recorded wait", "recorded wait (not a root cause)", "recorded wait", "recorded wait", "recorded wait"},
	}
	work := map[bool]cellWords{
		true:  {"确定性优化点", "确定性优化点(优化项,非根因)", "确定性优化点", "语义优化span", "语义优化候选"},
		false: {"semantic", "semantic (optimization item, not a root cause)", "optimization point", "semantic optimization span", "semantic-optimization candidate"},
	}
	for _, c := range []struct {
		label string
		node  types.TraceCausalProjectionNode
		waits bool
	}{
		{"one record of a wait", span(hmc378WaitMarker, 0, false), true},
		{"one record of executed work", span(hmc378WorkMarker, 0, false), false},
		{"a fold without a name whose members all wait", span("", 4, true), true},
		{"a fold without a name with other members", span("", 4, false), false},
		{"a merged row named after a wait whose members are not all waits", span(hmc378WaitMarker, 3, false), false},
		{"a merged row whose members all wait", span(hmc378WaitMarker, 3, true), true},
	} {
		for _, zh := range []bool{true, false} {
			want := work[zh]
			if c.waits {
				want = wait[zh]
			}
			action, _ := runtimeTraceCausalProjectionActionCellWithFamily(c.node, zh)
			shape, _ := runtimeTraceCausalProjectionImpactShapeCellTyped(c.node, zh)
			category, _ := runtimeTraceProjCauseCategoryWord(c.node, runtimeTraceProjTreeRowSemantic, zh)
			got := cellWords{runtimeTraceCausalProjectionLayerCell(c.node, zh), runtimeTraceProjDetailPositionMerged(c.node, zh, false), action, shape, category}
			if got != want {
				t.Errorf("%s (zh=%v):\n got %+v\nwant %+v", c.label, zh, got, want)
			}
		}
	}
	// A row of the ranking board carries the marker's class and name without
	// being a span row: its position and its category follow the stance too,
	// also where a node detail has no more specific word than the category.
	for _, c := range []struct {
		name           string
		layer, family  [2]string
		position, chip [2]string
	}{
		{hmc378WaitMarker,
			[2]string{"已记录的等待", "recorded wait"}, [2]string{"已记录的等待", "recorded wait"},
			[2]string{"已记录的等待(链上参与根因排序)", "recorded wait (on-chain root-cause ranking participant)"}, [2]string{"已记录的等待", "recorded wait"}},
		{hmc378WorkMarker,
			[2]string{"确定性优化点", "deterministic optimization"}, [2]string{"语义优化候选", "semantic-optimization candidate"},
			[2]string{"确定性优化点(链上参与根因排序)", "deterministic optimization (on-chain root-cause ranking participant)"}, [2]string{"语义优化候选", "semantic-optimization candidate"}},
	} {
		for i, zh := range []bool{true, false} {
			node := ranked(c.name)
			chip, _ := runtimeTraceProjCauseCategoryWord(node, runtimeTraceProjTreeRowChain, zh)
			if got := [4]string{runtimeTraceCausalProjectionLayerCell(node, zh), runtimeTraceProjImpactFormFamilyWord(node, zh), runtimeTraceProjDetailPositionMerged(node, zh, false), chip}; got != [4]string{c.layer[i], c.family[i], c.position[i], c.chip[i]} {
				t.Errorf("ranked row of %s (zh=%v): layer, family word, position, chip = %q", c.name, zh, got)
			}
		}
	}
}

// A degraded delivery lists the deterministic sections the system rendered on
// the recovered draft. The table of recorded waits is a section of its own
// there, so the footer never calls it the optimization table.
func TestHMC378DegradedDeliveryNamesTheTableOfRecordedWaits(t *testing.T) {
	for _, c := range []struct {
		label      string
		names      []string
		work, wait bool
	}{
		{"only recorded waits", []string{hmc378WaitMarker}, false, true},
		{"only executed work", []string{hmc378WorkMarker}, true, false},
		{"both", []string{hmc378WaitMarker, hmc378WorkMarker}, true, true},
	} {
		bus := hmc378Results(t, hmc378RankedQuery(hmc378BystanderCapture(t, c.names...)))
		bus.Language = "zh"
		doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "sum", Kind: types.BlockSummary, Text: "recovered draft."}}}
		sections := MaterializeDeterministicAnswerSectionsForDegradedDoc(bus, doc)
		if got := slices.Contains(sections, "semantic_optimization"); got != c.work {
			t.Errorf("%s: the optimization table is reported = %v, want %v (%v)", c.label, got, c.work, sections)
		}
		if got := slices.Contains(sections, "recorded_waits"); got != c.wait {
			t.Errorf("%s: the table of recorded waits is reported = %v, want %v (%v)", c.label, got, c.wait, sections)
		}
		titles := map[string]bool{}
		for _, block := range doc.Blocks {
			titles[block.Title] = true
		}
		if titles["确定性优化点"] != c.work || titles["已记录的等待"] != c.wait {
			t.Errorf("%s: rendered tables %v", c.label, titles)
		}
		// A section is named by the pass that placed it: a second pass over
		// the same draft finds both tables and names neither again.
		blocks := len(doc.Blocks)
		again := MaterializeDeterministicAnswerSectionsForDegradedDoc(bus, doc)
		if slices.Contains(again, "semantic_optimization") || slices.Contains(again, "recorded_waits") || len(doc.Blocks) != blocks {
			t.Errorf("%s: a second pass placed or named a table again: %v", c.label, again)
		}
	}
}

// At the block cap the system never removes a block the model wrote. A table
// it cannot place is disclosed under its own name, and the disclosure goes
// away when the table is placed.
func TestHMC378RecordedWaitTableDisclosesItsOwnSkipAtTheBlockCap(t *testing.T) {
	bus := hmc378Results(t, hmc378RankedQuery(hmc378BystanderCapture(t, hmc378WaitMarker, hmc378WorkMarker)))
	bus.Language = "zh"
	full := func() *types.AnswerDocumentV2 {
		doc := &types.AnswerDocumentV2{DocumentModel: "v2"}
		for i := 0; i < maxBlocksPerDoc; i++ {
			doc.Blocks = append(doc.Blocks, types.AnswerBlock{ID: "m" + strconv.Itoa(i), Kind: types.BlockSummary, Text: "model text."})
		}
		return doc
	}
	doc := full()
	if materializeRuntimeTraceSemanticOptimizationBlock(doc, bus) || len(doc.Blocks) != maxBlocksPerDoc {
		t.Fatalf("no table may be placed in a document of %d model blocks", maxBlocksPerDoc)
	}
	var work, wait int
	for _, caveat := range doc.Caveats {
		if strings.Contains(caveat, "确定性优化点汇总表未插入") {
			work++
		}
		if strings.Contains(caveat, "已记录的等待汇总表未插入；这些等待行仍完整保留在 trace 因果投影区块中。") {
			wait++
		}
	}
	if work != 1 || wait != 1 {
		t.Fatalf("each table that was not placed is disclosed once under its own name: %q", doc.Caveats)
	}
	// A second pass in the other language keeps one disclosure per table.
	bus.Language = "en"
	materializeRuntimeTraceSemanticOptimizationBlock(doc, bus)
	if len(doc.Caveats) != 2 || !strings.Contains(strings.Join(doc.Caveats, "\n"), "the Recorded Waits summary table was not inserted; the recorded-wait rows remain fully available inside the trace causal projection sections.") {
		t.Fatalf("the disclosures follow the report language without doubling: %q", doc.Caveats)
	}
	// With room, both tables are placed and neither disclosure stays.
	doc.Blocks = doc.Blocks[:2]
	if !materializeRuntimeTraceSemanticOptimizationBlock(doc, bus) || len(doc.Caveats) != 0 {
		t.Fatalf("placed tables leave no skip disclosure: blocks=%d caveats=%q", len(doc.Blocks), doc.Caveats)
	}
}

// The projection cluster leaves room for the surfaces that follow it. Each of
// the two tables that has rows to list is one of those surfaces: a report that
// exactly fits the block cap carries both tables, and the lossless detail
// blocks are what yields.
func TestHMC378ExactFitReportKeepsRoomForBothTables(t *testing.T) {
	headroom := map[string]int{}
	var both *types.BusContext
	for label, names := range map[string][]string{
		"wait": {hmc378WaitMarker}, "work": {hmc378WorkMarker}, "both": {hmc378WaitMarker, hmc378WorkMarker},
	} {
		bus := hmc378Results(t, hmc378RankedQuery(hmc378BystanderCapture(t, names...)))
		bus.Language = "zh"
		headroom[label] = runtimeTraceCriticalFollowupHeadroom(&types.AnswerDocumentV2{DocumentModel: "v2"}, bus)
		if label == "both" {
			both = bus
		}
	}
	if headroom["wait"] < 1 || headroom["work"] != headroom["wait"] || headroom["both"] != headroom["wait"]+1 {
		t.Fatalf("each table with rows reserves one slot: %v", headroom)
	}
	doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "summary", Kind: types.BlockSummary, Text: "lead."}}}
	for i := 1; i < maxBlocksPerDoc-1-headroom["both"]; i++ {
		doc.Blocks = append(doc.Blocks, types.AnswerBlock{ID: "model_" + strconv.Itoa(i), Kind: types.BlockSection, Text: "model text " + strconv.Itoa(i) + "."})
	}
	authored := len(doc.Blocks)
	res, err := ApplyAndPersistMutation(both, "test_emit", types.NewReplaceAllMutation(doc), nil, time.Now())
	if err != nil || !res.Success {
		t.Fatalf("apply: %v %+v", err, res)
	}
	got := both.Mutable.AnswerDocumentV2()
	if len(got.Blocks) != maxBlocksPerDoc {
		t.Fatalf("an exact-fit report uses the %d-block cap and never exceeds it, got %d", maxBlocksPerDoc, len(got.Blocks))
	}
	for _, id := range []string{runtimeTraceCausalProjectionBlockIDBase, runtimeTraceSemanticOptimizationsBlockID, runtimeTraceRecordedWaitsBlockID} {
		if block := projectionClusterBlock(got.Blocks, id); block == nil || !block.SystemGeneratedKind.IsRuntimeTraceSupplement() {
			t.Fatalf("surface %q was crowded out of an exact-fit report", id)
		}
	}
	model := 0
	for _, block := range got.Blocks {
		if block.ID == "summary" || strings.HasPrefix(block.ID, "model_") {
			model++
		}
		if runtimeTraceCausalProjectionDetailBlockID(block.ID) {
			t.Fatalf("detail block %q must yield before the tables at exact fit", block.ID)
		}
	}
	if model != authored || maxBlocksPerDoc-model != 1+headroom["both"] {
		t.Fatalf("every model block stays and the system blocks are the lead plus the %d reserved surfaces: model=%d of %d", headroom["both"], model, len(got.Blocks))
	}
	if joined := strings.Join(got.Caveats, "\n"); strings.Contains(joined, "汇总表未插入") {
		t.Fatalf("no table is disclosed as skipped in a report that has room for it: %q", got.Caveats)
	}
}

// The table of recorded waits holds a reserved system ID like its sibling: a
// model block that claims the ID is renamed and keeps its content, the system
// table is the authenticated one, and a second pass finds it and places no
// second table.
func TestHMC378TableOfRecordedWaitsHoldsAReservedSystemID(t *testing.T) {
	bus := hmc378Results(t, hmc378RankedQuery(hmc378RecordedWaitCapture(t, hmc378WaitMarker)))
	bus.Language = "zh"
	doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{
		{ID: "summary", Kind: types.BlockSummary, Text: "lead."},
		{ID: runtimeTraceRecordedWaitsBlockID, Kind: types.BlockTable, Text: "model fabricated wait 999.000ms"},
	}}
	res, err := ApplyAndPersistMutation(bus, "test_emit", types.NewReplaceAllMutation(doc), nil, time.Now())
	if err != nil || !res.Success {
		t.Fatalf("apply: %v %+v", err, res)
	}
	got := bus.Mutable.AnswerDocumentV2()
	count := func() (n int) {
		for _, block := range got.Blocks {
			if block.ID == runtimeTraceRecordedWaitsBlockID {
				n++
			}
		}
		return n
	}
	system := projectionClusterBlock(got.Blocks, runtimeTraceRecordedWaitsBlockID)
	if count() != 1 || system == nil || !RuntimeTraceSystemBlock(*system) || strings.Contains(system.Text, "fabricated") {
		t.Fatalf("the reserved ID belongs to the one authenticated system table: %+v", got.Blocks)
	}
	model := projectionClusterBlock(got.Blocks, "model_"+runtimeTraceRecordedWaitsBlockID)
	if model == nil || !strings.Contains(model.Text, "fabricated") || RuntimeTraceSystemBlock(*model) || model.SystemGeneratedKind.IsRuntimeTraceSupplement() {
		t.Fatalf("the model block keeps its content under a renamed ID and gains no system provenance: %+v", got.Blocks)
	}
	if materializeRuntimeTraceSemanticOptimizationBlock(got, bus) || count() != 1 {
		t.Fatalf("a second pass must find the table it placed: %+v", got.Blocks)
	}
}

// A pass reports that it placed a table, whichever of the two it placed, and a
// second pass over the same document places nothing and says so.
func TestHMC378PassReportsTheTableItPlaced(t *testing.T) {
	for _, c := range []struct {
		label      string
		names      []string
		work, wait bool
	}{
		{"only recorded waits", []string{hmc378WaitMarker}, false, true},
		{"only executed work", []string{hmc378WorkMarker}, true, false},
		{"both", []string{hmc378WaitMarker, hmc378WorkMarker}, true, true},
	} {
		bus := hmc378Results(t, hmc378RankedQuery(hmc378BystanderCapture(t, c.names...)))
		bus.Language = "zh"
		doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "summary", Kind: types.BlockSummary, Text: "lead."}}}
		if !materializeRuntimeTraceSemanticOptimizationBlock(doc, bus) {
			t.Errorf("%s: the pass placed a table and must report it", c.label)
		}
		if work, wait := runtimeTraceSemanticSpanTablesPlaced(doc); work != c.work || wait != c.wait {
			t.Errorf("%s: placed work=%v wait=%v, want %v %v", c.label, work, wait, c.work, c.wait)
		}
		if materializeRuntimeTraceSemanticOptimizationBlock(doc, bus) {
			t.Errorf("%s: a second pass placed nothing and must report nothing", c.label)
		}
	}
}

// The table of recorded waits takes its sibling's place in the report: directly
// after the optimization table when both are placed, and before the next steps
// and the metric snapshot either way.
func TestHMC378TableOfRecordedWaitsKeepsItsSiblingsPlace(t *testing.T) {
	for label, names := range map[string][]string{"both": {hmc378WaitMarker, hmc378WorkMarker}, "wait": {hmc378WaitMarker}} {
		bus := hmc378Results(t, hmc378RankedQuery(hmc378BystanderCapture(t, names...)))
		bus.Language = "zh"
		doc := &types.AnswerDocumentV2{DocumentModel: "v2", Blocks: []types.AnswerBlock{{ID: "summary", Kind: types.BlockSummary, Text: "lead."}}}
		res, err := ApplyAndPersistMutation(bus, "test_emit", types.NewReplaceAllMutation(doc), nil, time.Now())
		if err != nil || !res.Success {
			t.Fatalf("%s apply: %v %+v", label, err, res)
		}
		waits, work, later := -1, -1, -1
		var ids []string
		for i, block := range bus.Mutable.AnswerDocumentV2().Blocks {
			ids = append(ids, block.ID)
			switch {
			case block.ID == runtimeTraceRecordedWaitsBlockID:
				waits = i
			case block.ID == runtimeTraceSemanticOptimizationsBlockID:
				work = i
			case later < 0 && (answerDocumentBlockIDIsNextSteps(block.ID) || block.ID == "runtime_trace_metric_snapshot"):
				later = i
			}
		}
		if waits < 0 || later < 0 || waits > later {
			t.Fatalf("%s: the table of recorded waits precedes the next steps and the metric snapshot: %v", label, ids)
		}
		if label == "both" && waits != work+1 {
			t.Fatalf("both: the two tables are adjacent, the optimization table first: %v", ids)
		}
	}
}

// One source per phrase and language: no reader file spells the phrase of a
// recorded wait in a string of its own. Every cell composes it from the
// display-word table, so the faces cannot drift apart.
func TestHMC378RecordedWaitPhraseHasOneSource(t *testing.T) {
	phrase := regexp.MustCompile(`(?i)已记录的等待|recorded[ -]waits?`)
	files, err := filepath.Glob("answer_document_*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, extra := range []string{filepath.Join("..", "render"), filepath.Join("..", "preview"), filepath.Join("..", "agent")} {
		more, err := filepath.Glob(filepath.Join(extra, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, more...)
	}
	// Sentences about a wait the kernel recorded, written before the phrase
	// had a display word; they name another thing.
	other := regexp.MustCompile(`(?i)kernel-recorded wait`)
	// The finalizer's instruction text is the model face, not a reader cell:
	// these declarations teach the model how to state a recorded wait (lane
	// 047a L3, R-378-3 ②). Their bytes are pinned by the L3 teaching tests
	// and by the request-fidelity declared-delta list; each must still exist.
	modelFace := map[string]bool{
		"../agent/answer_document_final_decision_boundary.go:traceFinalReaderMechanismScopeForNode": false,
		"../agent/answer_document_trace_decision_handoff.go:traceDecisionRecordedWaitsTeaching":     false,
	}
	scanned := 0
	fset := token.NewFileSet()
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		scanned++
		for _, decl := range file.Decls {
			ast.Inspect(decl, func(n ast.Node) bool {
				// A model-face declaration is skipped whole: a function, or one
				// name of a constant or variable block.
				switch d := n.(type) {
				case *ast.FuncDecl:
					if key := filepath.ToSlash(path) + ":" + d.Name.Name; hmc378ModelFaceListed(modelFace, key) {
						modelFace[key] = true
						return false
					}
				case *ast.ValueSpec:
					for _, name := range d.Names {
						if key := filepath.ToSlash(path) + ":" + name.Name; hmc378ModelFaceListed(modelFace, key) {
							modelFace[key] = true
							return false
						}
					}
				}
				lit, ok := n.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return true
				}
				if text := other.ReplaceAllString(lit.Value, ""); phrase.MatchString(text) {
					t.Errorf("%s: a string spells the phrase itself: %s", fset.Position(lit.Pos()), lit.Value)
				}
				return true
			})
		}
	}
	if scanned < 50 {
		t.Fatalf("scanned %d reader files; the scan lost its footing", scanned)
	}
	for key, seen := range modelFace {
		if !seen {
			t.Errorf("the model-face declaration %s is gone: drop it from the list or name its successor", key)
		}
	}
	if _, err := os.Stat(filepath.Join("..", "tracefence", "display_tables.go")); err != nil {
		t.Fatal(err)
	}
}

func hmc378ModelFaceListed(m map[string]bool, key string) bool {
	_, ok := m[key]
	return ok
}

// The priority word of a classified marker has no stance form because no
// delivered face prints it: the function is called by tests only.
func TestHMC378PriorityWordReachesNoReader(t *testing.T) {
	fset := token.NewFileSet()
	var callers []string
	err := filepath.WalkDir("..", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && id.Name == "runtimeTraceCausalProjectionPriorityCell" {
					callers = append(callers, path+":"+fn.Name.Name)
				}
				return true
			})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(callers) != 0 {
		t.Fatalf("the priority word is now printed by %v: give it a stance form before a reader sees it", callers)
	}
}
