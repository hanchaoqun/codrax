package tracequery

// Wave-2 PERF+PROV audit batch pins (§29.25 处置委托 2026-07-10).
//
// #21/#22 one-parse-per-line hot loop, #3/#23 bounded duration tracker with
// amortized resets, #24 per-index duration-order memo, #25 pairing hygiene,
// #36 dual-coordinate witnesses, #37 typed raw-unavailable caveats, #39 child
// caveat preservation, #40 one-systrace authority in the finalizer, #41
// composite-vs-direct interface-join consistency, #35 direct perftrace
// capability disclosure.

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// --- #21: shared-scan hot loop -------------------------------------------

// TestSafeParseLineScan_PanicDegradesToTypedCounter pins the recover seam of
// the memoized parse used by the main loop: a per-line panic must degrade to
// the typed counter, never kill the build.
func TestSafeParseLineScan_PanicDegradesToTypedCounter(t *testing.T) {
	idx := &Index{}
	orig := parseLineScanFn
	parseLineScanFn = func(*lineScan, *stringInterner) (Event, bool) { panic("malformed input") }
	defer func() { parseLineScanFn = orig }()
	var scan lineScan
	scan.reset(1, "any line")
	ev, ok := safeParseLineScan(&scan, nil, idx)
	if ok {
		t.Fatalf("panicked parse must report not-ok, got %+v", ev)
	}
	if idx.ParseLinePanics != 1 {
		t.Fatalf("panic must increment the typed counter, got %d", idx.ParseLinePanics)
	}
}

// TestLineScanTimestampMatchesParseLineTimestamp pins the byte-identical
// window-gate grammar contract: the shared memo must accept and reject the
// exact same timestamps as parseLineTimestamp, or windowed pruning would
// drift between the memoized main loop and every standalone consumer.
func TestLineScanTimestampMatchesParseLineTimestamp(t *testing.T) {
	lines := []string{
		"  app-42 (42) [001] d..3 100.123456: sched_switch: prev_comm=a prev_pid=1 prev_prio=1 prev_state=S ==> next_comm=b next_pid=2 next_prio=2",
		"  app-42 (42) [001] d..3 100: print: B|42|x",
		"free prose mentioning 123.456: which is not a header",
		"  app-42 (42) [001] d..3 99999999999999999999.0: print: B|42|overflow",
		"# tracer: nop",
		"",
		"  weird-comm-with-42.5-inside-7 (7) [000] d..3 55.5: print: C|7|v|1",
	}
	for _, line := range lines {
		wantTs, wantOK := parseLineTimestamp(line)
		var scan lineScan
		scan.reset(1, line)
		gotTs, gotOK := scan.timestamp()
		if gotTs != wantTs || gotOK != wantOK {
			t.Fatalf("lineScan.timestamp diverges from parseLineTimestamp on %q: got (%v,%v) want (%v,%v)", line, gotTs, gotOK, wantTs, wantOK)
		}
		// Memoized second read must be stable.
		gotTs2, gotOK2 := scan.timestamp()
		if gotTs2 != gotTs || gotOK2 != gotOK {
			t.Fatalf("memoized timestamp unstable on %q", line)
		}
	}
}

// TestWindowedAuditLedgersSurviveSharedScan is the #21 behavior pin: with the
// one-parse-per-line loop, every physical-row audit family must still mint
// its witness — including from gate-skipped PREFIX rows whose tracker state
// and carry-in poison the windowed correctness contract depends on.
func TestWindowedAuditLedgersSurviveSharedScan(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audits.systrace")
	body := strings.Join([]string{
		// Prefix (before the 10.0..11.0 window): trace-span rollback carry-in
		// poison — recorded despite being gate-skipped.
		"  app-10 (10) [000] d..3 9.000000: print: B|10|PrefixSpan",
		"  app-10 (10) [000] d..3 8.900000: print: E|10",
		// Prefix malformed trace-mark payload (non-numeric span pid) — the
		// carry-in poison must survive the skip lane.
		"  app-10 (10) [000] d..3 9.100000: print: B|abc|Bad",
		// In-window rows:
		"  app-10 (10) [000] d..3 10.100000: sched_switch: prev_comm=app prev_pid=10 prev_prio=100 prev_state=S ==> next_comm=w next_pid=11 next_prio=120",
		// Malformed scheduler row (missing next_pid).
		"  app-10 (10) [000] d..3 10.150000: sched_switch: prev_comm=app prev_pid=10 prev_prio=100 prev_state=S ==> next_comm=w next_prio=120",
		// Malformed interrupt endpoint (bad vec).
		"  <idle>-0 (-----) [001] d..3 10.200000: softirq_entry: vec=banana",
		// Malformed workqueue endpoint (invalid work pointer).
		"  kworker-33 (33) [002] d..3 10.250000: workqueue_execute_start: work struct=nope function=f",
		// Invalid cpu_id on a cpu_frequency row.
		"  <idle>-0 (-----) [001] d..3 10.300000: cpu_frequency: state=1000000 cpu_id=zap",
		// Incarnation reuse: tid 11 seen above, then created anew.
		"  app-10 (10) [000] d..3 10.400000: sched_wakeup_new: comm=w pid=11 prio=120 target_cpu=001",
		// Scheduler order rollback on cpu lane (in-window).
		"  app-10 (10) [000] d..3 10.500000: sched_switch: prev_comm=w prev_pid=11 prev_prio=120 prev_state=S ==> next_comm=app next_pid=10 next_prio=100",
		"  app-10 (10) [000] d..3 10.450000: sched_switch: prev_comm=app prev_pid=10 prev_prio=100 prev_state=S ==> next_comm=w next_pid=11 next_prio=120",
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := BuildOptions{AllowWindowedParse: true, TimeStart: 10.0, TimeStartSet: true, TimeEnd: 11.0, TimeEndSet: true}
	idx, err := BuildIndexWithOptions(context.Background(), path, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !idx.Windowed {
		t.Fatal("fixture must build a windowed index")
	}
	// (1) Prefix trace-span rollback carried in.
	spanRollback := false
	for _, failure := range idx.durationOrderFailures {
		if failure.Family == durationOrderTraceSpan && failure.Line == 2 && failure.CurrentTs == 8.9 {
			spanRollback = true
		}
	}
	if !spanRollback {
		t.Fatalf("gate-skipped prefix trace-span rollback must stay recorded: %+v", idx.durationOrderFailures)
	}
	// (2) Prefix malformed trace-mark row.
	if len(idx.traceMarkIntegrityFailures) == 0 {
		t.Fatal("prefix malformed trace-mark row must mint its witness")
	}
	// (3) Malformed scheduler row.
	foundSchedRow := false
	for _, failure := range idx.schedulerRowIntegrityFailures {
		if failure.EventName == "sched_switch" && failure.Line == 5 {
			foundSchedRow = true
		}
	}
	if !foundSchedRow {
		t.Fatalf("malformed sched_switch row must mint scheduler_row witness: %+v", idx.schedulerRowIntegrityFailures)
	}
	// (4) Malformed interrupt endpoint.
	foundIRQ := false
	// (5) Malformed workqueue endpoint.
	foundWq := false
	for _, failure := range idx.durationOrderFailures {
		if failure.Family == durationOrderSoftIRQ && failure.Issue == "endpoint_parse_incomplete" {
			foundIRQ = true
		}
		if failure.Family == durationOrderWorkqueue && failure.Issue == "endpoint_parse_incomplete" {
			foundWq = true
		}
	}
	if !foundIRQ || !foundWq {
		t.Fatalf("interrupt/workqueue endpoint witnesses missing: irq=%v wq=%v %+v", foundIRQ, foundWq, idx.durationOrderFailures)
	}
	// (6) cpu_input witness.
	foundCPU := false
	for _, failure := range idx.cpuInputIntegrityFailures {
		if failure.Field == "cpu_id" {
			foundCPU = true
		}
	}
	if !foundCPU {
		t.Fatalf("invalid cpu_id must mint cpu_input witness: %+v", idx.cpuInputIntegrityFailures)
	}
	// (7) Incarnation conflict.
	foundIncarnation := false
	for _, conflict := range idx.threadIncarnationFailures {
		if conflict.PID == 11 && conflict.Signal == "sched_wakeup_new" {
			foundIncarnation = true
		}
	}
	if !foundIncarnation {
		t.Fatalf("tid reuse must mint incarnation conflict: %+v", idx.threadIncarnationFailures)
	}
	// (8) Scheduler order rollback.
	if len(idx.schedulerOrderFailures) == 0 {
		t.Fatal("in-window scheduler lane rollback must mint order witness")
	}
}

// TestWindowedColdBuildHeaderMatchesAndEventParsesPerRowStayAtTheLineScanFloor
// is the #21 regression tripwire. It builds a cold windowed index of a
// 60,000-row fixture and counts, per fixture row, the two units of the
// line-scan floor, split at the build's phase seam
// (traceIndexPhaseBeforeSchedulerHead):
//   - calls of matchFtraceLineIndex, the header matcher that tells each call
//     to ftraceHeaderGrammarObserver;
//   - calls through parseLineScanFn and parseLineFn, the two Event-parse
//     seams.
//
// Two syntactic pins narrow the routes these counts cannot see:
// TestFtraceHeaderGrammarIsRunOnlyByTheCountedMatcher (ftraceLineRE is named
// only inside the matcher, once, outside loop statements and function
// literals, and its pattern text is written once) and
// TestOnlyTheHeaderGrammarAcceptsAWholeLineScanFloorRow (no regexp compiled
// from a string literal passed directly to regexp.(Must)Compile(POSIX)
// accepts a whole fixture row); TestEventParseIsRunOnlyThroughTheCountedSeams
// holds the direct references to the two parse functions to the seams. They
// are syntactic checks: they do not prove that no other spelling runs the
// grammar or a parse.
//
// It asserts:
//   - main pass: every fixture row is matched exactly once and parsed into an
//     Event at most once, and the pass counts no fewer Event parses than the
//     index retains events;
//   - scheduler carry-in pass (populateWindowSchedulerHead): it reads at least
//     one row and no more than the rows up to the window start plus the one
//     that stops it; each row is matched at most twice (the budget: its
//     timestamp, then the scheduler row's own memo) and parsed at most once;
//   - a counted call on a line that carries a fixture row's token but not the
//     row's header timestamp fails; counted calls on lines without the token
//     are not attributed to a row and are not bounded here.
//
// So the counted calls stay at ≤ 3 matcher calls and ≤ 2 seam parses per
// fixture row, and extra counted calls on a fixture row fail here, whatever
// their cost curve. The verdict reads counts only, never a clock.
//
// Declared residual (R-378-15 ②, R-378-16): work that does not enter the
// counted matcher or seams leaves both counts as they are and is not bounded
// here — extra grammar runs inside the matcher or under another spelling (an
// alias, a method value, a goto loop, a pattern held in a constant or built by
// concatenation), runs on line fragments without the row token, a second
// parse inside a seam's own body, a tracker or audit loop over the rows
// already seen, a repeated key=value parse of a row's body, the loose twin
// grammar (loosePhysicalFtraceLineIndex). The allocation ratchets
// (TestSparseSideTableAllocCost, TestNextInfoParseAllocRatchet) catch some of
// it only when its allocations exceed their headroom; they are not a bound on
// it. The residual is measured by the report-only row that runs
// BenchmarkBuildIndexWindowedColdPrefix at base and head at each freeze, and
// that row never gates.
func TestWindowedColdBuildHeaderMatchesAndEventParsesPerRowStayAtTheLineScanFloor(t *testing.T) {
	const rows = 60000
	path := writeLineScanFloorTrace(t, rows)
	late := 100.0 + float64(rows-2000)*0.0001
	opts := BuildOptions{AllowWindowedParse: true, TimeStart: late, TimeStartSet: true, TimeEnd: late + 0.1, TimeEndSet: true}
	// Rows at or before the window start, by the fixture's construction
	// (row i carries 100 + i·0.0001 s), so no float comparison decides it.
	const prefixRows = rows - 2000 + 1

	type passCounts struct {
		header map[string]int
		parse  map[string]int
	}
	newPass := func() *passCounts {
		return &passCounts{header: map[string]int{}, parse: map[string]int{}}
	}
	mainPass, carryIn := newPass(), newPass()
	var mu sync.Mutex
	current := mainPass
	unattributed := 0
	count := func(line string, parse bool) {
		if !strings.Contains(line, lineScanFloorToken) {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		key, ok := lineScanFloorRowKey(line)
		if !ok {
			unattributed++
			return
		}
		if parse {
			current.parse[key]++
		} else {
			current.header[key]++
		}
	}
	origScan, origLine := parseLineScanFn, parseLineFn
	ftraceHeaderGrammarObserver = func(line string) { count(line, false) }
	parseLineScanFn = func(s *lineScan, intern *stringInterner) (Event, bool) {
		count(s.line, true)
		return origScan(s, intern)
	}
	parseLineFn = func(lineNo int, line string, intern *stringInterner) (Event, bool) {
		count(line, true)
		return origLine(lineNo, line, intern)
	}
	defer func() {
		ftraceHeaderGrammarObserver = nil
		parseLineScanFn, parseLineFn = origScan, origLine
	}()

	resetAnchorCaches()
	idx, err := buildIndexWithObserver(context.Background(), path, opts, func(phase traceIndexBuildPhase, _ parseCacheKey) {
		if phase == traceIndexPhaseBeforeSchedulerHead {
			mu.Lock()
			current = carryIn
			mu.Unlock()
		}
	})
	if err != nil {
		t.Fatal(err)
	}

	if unattributed != 0 {
		t.Fatalf("%d header-grammar executions or Event parses ran on a fragment of a fixture row that does not carry its header timestamp — a new consumer; decide its per-row cost before re-basing this pin", unattributed)
	}
	total := func(m map[string]int) int {
		sum := 0
		for _, n := range m {
			sum += n
		}
		return sum
	}
	headerTotal := total(mainPass.header) + total(carryIn.header)
	parseTotal := total(mainPass.parse) + total(carryIn.parse)
	t.Logf("rows=%d events=%d header matches: main pass %d, carry-in %d on %d rows, %.3f per row (floor 1, budget 3); Event parses: main pass %d, carry-in %d, %.3f per row (budget 2)",
		rows, len(idx.Events), total(mainPass.header), total(carryIn.header), len(carryIn.header), float64(headerTotal)/rows,
		total(mainPass.parse), total(carryIn.parse), float64(parseTotal)/rows)

	// Not vacuous: a cold main pass reads every row and pays the floor on
	// each, and every retained event was parsed.
	if len(mainPass.header) != rows {
		t.Fatalf("cold main pass matched the header of %d of %d fixture rows — the build was not cold or the header-grammar seam is not wired", len(mainPass.header), rows)
	}
	if total(mainPass.parse) < len(idx.Events) || len(idx.Events) == 0 {
		t.Fatalf("main pass counted %d Event parses for %d retained events — the parse seam is not wired", total(mainPass.parse), len(idx.Events))
	}
	if over, worst, first := lineScanFloorOverBudget(mainPass.header, 1); over > 0 {
		t.Fatalf("main pass ran the header grammar more than once on %d rows (up to %d×, first ts=%s) — a consumer bypasses the per-line memo or rescans (the #21 regression class)", over, worst, first)
	}
	if over, worst, first := lineScanFloorOverBudget(mainPass.parse, 1); over > 0 {
		t.Fatalf("main pass parsed %d rows into an Event more than once (up to %d×, first ts=%s) — a consumer re-parses instead of reading the shared parse (the #21 regression class)", over, worst, first)
	}
	if len(carryIn.header) == 0 {
		t.Fatal("cold windowed build read no row in the scheduler carry-in pass — the build was not cold, or the pass moved; re-decide its budget below")
	}
	if len(carryIn.header) > prefixRows+1 {
		t.Fatalf("scheduler carry-in pass read %d rows, more than the %d rows up to the window start plus the one that stops it — it rescans past the window", len(carryIn.header), prefixRows)
	}
	if over, worst, first := lineScanFloorOverBudget(carryIn.header, 2); over > 0 {
		t.Fatalf("scheduler carry-in pass ran the header grammar more than twice on %d rows (up to %d×, first ts=%s; budget: the row's timestamp and the scheduler row's memo)", over, worst, first)
	}
	if over, worst, first := lineScanFloorOverBudget(carryIn.parse, 1); over > 0 {
		t.Fatalf("scheduler carry-in pass parsed %d rows into an Event more than once (up to %d×, first ts=%s)", over, worst, first)
	}
}

// lineScanFloorOverBudget reports how many rows exceed budget, the largest
// count, and the earliest such row (fixed-width timestamps sort in time order),
// so a failure names the same row on every run.
func lineScanFloorOverBudget(counts map[string]int, budget int) (over, worst int, first string) {
	for key, n := range counts {
		if n <= budget {
			continue
		}
		over++
		if n > worst {
			worst = n
		}
		if first == "" || key < first {
			first = key
		}
	}
	return over, worst, first
}

// lineScanFloorToken names every task of the line-scan floor fixture, so the
// tripwire counts only work done on its own file.
const lineScanFloorToken = "lsfloor"

// writeLineScanFloorTrace writes the three row shapes of writeSyntheticTrace
// (sched_switch, sched_wakeup, a print counter) under task names carrying
// lineScanFloorToken. Every row has its own header timestamp, the row key of
// lineScanFloorRowKey.
func writeLineScanFloorTrace(tb testing.TB, n int) string {
	tb.Helper()
	path := filepath.Join(tb.TempDir(), "line_scan_floor.systrace")
	var b strings.Builder
	b.WriteString("# tracer\n")
	for i := 0; i < n; i++ {
		ts := 100.0 + float64(i)*0.0001
		switch i % 3 {
		case 0:
			fmt.Fprintf(&b, "  lsfloorwk-%d (1000) [00%d] .... %.6f: sched_switch: prev_comm=lsfloorwk prev_pid=%d prev_prio=120 prev_state=S ==> next_comm=lsfloorapp next_pid=42 next_prio=53\n",
				1000+i%7, i%8, ts, 1000+i%7)
		case 1:
			fmt.Fprintf(&b, "  lsfloorapp-42 (42) [00%d] .... %.6f: sched_wakeup: comm=lsfloorwk pid=%d prio=120 target_cpu=00%d\n",
				i%8, ts, 1000+i%7, i%8)
		default:
			fmt.Fprintf(&b, "  lsfloorapp-42 (42) [00%d] .... %.6f: print: C|42|Heap size (KB)|%d\n", i%8, ts, 150000+i)
		}
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		tb.Fatal(err)
	}
	return path
}

// lineScanFloorRowKey returns the header timestamp text of a fixture row (or
// of any prefix of it that still holds the header).
func lineScanFloorRowKey(line string) (string, bool) {
	_, rest, ok := strings.Cut(line, "] .... ")
	if !ok {
		return "", false
	}
	ts, _, ok := strings.Cut(rest, ":")
	return ts, ok && ts != ""
}

// TestFtraceHeaderGrammarIsRunOnlyByTheCountedMatcher narrows the header-grammar
// runs the #21 tripwire's count cannot see. The tripwire sees an execution of the
// anchored ftrace header grammar only through matchFtraceLineIndex, where its
// observer seam sits and is told one line per call. The shipped #21
// regression ran ftraceLineRE.FindStringSubmatch directly in each per-line
// audit; a direct call (FindStringSubmatch, MatchString, ...) is invisible to
// that count, and a non-allocating one to the allocation ratchets too. A scan
// of the package's non-test sources therefore holds every reference to
// ftraceLineRE, besides its declaration, inside matchFtraceLineIndex, and the
// grammar's pattern text written once among the string literals (a verbatim
// second copy fails). Inside the matcher the grammar is named exactly once,
// outside any loop statement and any function literal, so a second named run
// beside the counted one (a "cheap precheck", a repeat) fails. This is a
// syntactic check: a run through an alias, a method value or a goto loop is
// not seen and stays in the tripwire's declared residual.
func TestFtraceHeaderGrammarIsRunOnlyByTheCountedMatcher(t *testing.T) {
	const grammar, matcher = "ftraceLineRE", "matchFtraceLineIndex"
	pattern := ftraceLineRE.String()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	inMatcher, patternLiterals := 0, 0
	var repeated []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		declared := map[*ast.Ident]bool{}
		ast.Inspect(file, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.ValueSpec:
				for _, id := range node.Names {
					declared[id] = true
				}
			case *ast.BasicLit:
				if node.Kind != token.STRING {
					break
				}
				if text, err := strconv.Unquote(node.Value); err == nil && text == pattern {
					patternLiterals++
					if patternLiterals > 1 {
						t.Errorf("%s: the header grammar's pattern is written again; a second compiled copy runs the grammar where the #21 tripwire's count does not see it", fset.Position(node.Pos()))
					}
				}
			}
			return true
		})
		for _, decl := range file.Decls {
			fn, isFunc := decl.(*ast.FuncDecl)
			inCountedMatcher := isFunc && fn.Recv == nil && fn.Name.Name == matcher
			// enclosing holds the nodes from decl down to the one visited.
			var enclosing []ast.Node
			ast.Inspect(decl, func(n ast.Node) bool {
				if n == nil {
					enclosing = enclosing[:len(enclosing)-1]
					return true
				}
				enclosing = append(enclosing, n)
				id, ok := n.(*ast.Ident)
				if !ok || id.Name != grammar || declared[id] {
					return true
				}
				if !inCountedMatcher {
					t.Errorf("%s: %s is read outside %s; the header-grammar count of the #21 tripwire would not see this execution", fset.Position(id.Pos()), grammar, matcher)
					return true
				}
				inMatcher++
				for _, outer := range enclosing {
					switch outer.(type) {
					case *ast.ForStmt, *ast.RangeStmt, *ast.FuncLit:
						repeated = append(repeated, fset.Position(id.Pos()).String())
					}
				}
				return true
			})
		}
	}
	if patternLiterals == 0 {
		t.Fatalf("the header grammar's pattern %q is not written in the package's sources: the scan no longer sees its declaration", pattern)
	}
	if inMatcher == 0 {
		t.Fatalf("%s no longer reads %s: re-wire ftraceHeaderGrammarObserver to the grammar's reader", matcher, grammar)
	}
	if inMatcher != 1 || len(repeated) != 0 {
		t.Fatalf("%s names %s %d times (inside a loop or function literal at %v); its observer is told one line per call, so the grammar must run once per call", matcher, grammar, inMatcher, repeated)
	}
}

// TestEventParseIsRunOnlyThroughTheCountedSeams narrows the Event parses the
// #21 tripwire's count cannot see. The tripwire sees an Event parse only through
// parseLineScanFn and parseLineFn. A scan of the package's non-test sources
// holds every read of the two parse functions to those seams' declarations,
// and to ParseLine's own body (which runs the memoized parse for the line it
// was given, under parseLineFn's count). The exported endpoint probe
// ProbeMalformedPairingEndpoint parses directly too; it serves another
// package, so the scan also holds that no source of this package reads it.
func TestEventParseIsRunOnlyThroughTheCountedSeams(t *testing.T) {
	allowed := map[string]map[string]bool{
		"parseLineScan":                 {"var parseLineScanFn": true, "func ParseLine": true, "func ProbeMalformedPairingEndpoint": true},
		"ParseLine":                     {"var parseLineFn": true},
		"ProbeMalformedPairingEndpoint": {},
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	seen := map[string]int{}
	check := func(n ast.Node, owner string) {
		ast.Inspect(n, func(m ast.Node) bool {
			id, ok := m.(*ast.Ident)
			if !ok {
				return true
			}
			owners, watched := allowed[id.Name]
			if !watched {
				return true
			}
			if !owners[owner] {
				t.Errorf("%s: %s is read in %q; the Event-parse count of the #21 tripwire would not see this parse", fset.Position(id.Pos()), id.Name, owner)
				return true
			}
			seen[owner]++
			return true
		})
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				// The function's own name is not a read; its body is. A
				// method is owned by no allowed name.
				owner := "method " + d.Name.Name
				if d.Recv == nil {
					owner = "func " + d.Name.Name
				}
				if d.Body != nil {
					check(d.Body, owner)
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					owner := "declaration"
					if vs, ok := spec.(*ast.ValueSpec); ok && len(vs.Names) == 1 {
						owner = "var " + vs.Names[0].Name
					}
					check(spec, owner)
				}
			}
		}
	}
	if seen["var parseLineScanFn"] == 0 || seen["var parseLineFn"] == 0 {
		t.Fatalf("the parse seams no longer read the parse functions: %v", seen)
	}
}

// TestOnlyTheHeaderGrammarAcceptsAWholeLineScanFloorRow keeps the header
// grammar's pattern from running beside the counted one under another
// spelling. TestFtraceHeaderGrammarIsRunOnlyByTheCountedMatcher finds a second
// copy written with the same text; a re-spelled copy (\d for [0-9], ...)
// differs in text and not in what it accepts. So every regexp the package's
// non-test sources compile from a string literal passed directly to
// regexp.(Must)Compile(POSIX) is run on each row shape of the #21 tripwire's
// fixture, and only ftraceLineRE's may accept a whole row. A pattern held in a
// named constant or built by concatenation is not seen; it stays in the
// tripwire's declared residual.
func TestOnlyTheHeaderGrammarAcceptsAWholeLineScanFloorRow(t *testing.T) {
	body, err := os.ReadFile(writeLineScanFloorTrace(t, 3))
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, line := range strings.Split(strings.TrimSuffix(string(body), "\n"), "\n") {
		if !strings.HasPrefix(line, "#") {
			rows = append(rows, line)
		}
	}
	if len(rows) != 3 {
		t.Fatalf("fixture premise: three row shapes, got %q", rows)
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	own, compiled := 0, 0
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, filepath.Join(".", name), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "regexp" {
				return true
			}
			switch sel.Sel.Name {
			case "MustCompile", "Compile", "MustCompilePOSIX", "CompilePOSIX":
			default:
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatalf("%s: %v", fset.Position(lit.Pos()), err)
			}
			re, err := regexp.Compile(text)
			if err != nil {
				return true
			}
			compiled++
			for _, row := range rows {
				if loc := re.FindStringIndex(row); loc != nil && loc[0] == 0 && loc[1] == len(row) {
					if text == ftraceLineRE.String() {
						own++
					} else {
						t.Errorf("%s: a regexp other than ftraceLineRE accepts the whole fixture row %q; a run of it on every row is not counted by the #21 tripwire", fset.Position(lit.Pos()), row)
					}
					break
				}
			}
			return true
		})
	}
	if compiled == 0 || own != 1 {
		t.Fatalf("scanned %d regexp literals; ftraceLineRE's literal accepted a fixture row %d times (want 1)", compiled, own)
	}
}

// TestWindowGateKeepsInclusiveTimeStartBoundary pins the inclusive window
// head with zero padding: an event exactly at time_start belongs to the
// window (timeInWindow includes both endpoints; the gate must not drop it).
// Default tool-layer padding normally masks an off-by-one here — this pin
// removes the mask.
func TestWindowGateKeepsInclusiveTimeStartBoundary(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "boundary.systrace")
	body := strings.Join([]string{
		" app-10 (10) [000] d..3 9.900000: sched_switch: prev_comm=a prev_pid=10 prev_prio=1 prev_state=S ==> next_comm=b next_pid=11 next_prio=2",
		" app-10 (10) [000] d..3 10.000000: sched_switch: prev_comm=b prev_pid=11 prev_prio=2 prev_state=S ==> next_comm=a next_pid=10 next_prio=1",
		" app-10 (10) [000] d..3 10.100000: sched_switch: prev_comm=a prev_pid=10 prev_prio=1 prev_state=S ==> next_comm=b next_pid=11 next_prio=2",
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := BuildOptions{AllowWindowedParse: true, TimeStart: 10.0, TimeStartSet: true, TimeEnd: 10.5, TimeEndSet: true}
	idx, err := BuildIndexWithOptions(context.Background(), path, opts)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ev := range idx.Events {
		if ev.Ts == 10.0 {
			found = true
		}
		if ev.Ts == 9.9 {
			t.Fatalf("pre-window event must stay outside a zero-padding window: %+v", ev)
		}
	}
	if !found {
		t.Fatalf("event exactly at time_start must be retained (inclusive boundary): %+v", idx.Events)
	}
}

// --- #22: token prescreens must not change validator verdicts -------------

func TestInterruptPrescreenPreservesVerdicts(t *testing.T) {
	cases := []struct {
		line string
		want bool // non-nil violation expected
	}{
		{"  <idle>-0 (-----) [001] d..3 10.0: softirq_entry: vec=banana", true},
		{"  <idle>-0 (-----) [001] d..3 10.0: irq_handler_exit: irq=-2 ret=handled", true},
		{"  <idle>-0 (-----) [001] d..3 10.0: ipi_entry: ", true},
		{"  <idle>-0 (-----) [001] d..3 10.0: softirq_entry: vec=9 [action=RCU]", false},
		{"  app-1 (1) [000] d..3 10.0: sched_switch: prev_comm=a prev_pid=1 prev_prio=1 prev_state=S ==> next_comm=b next_pid=2 next_prio=2", false},
		{"  app-1 (1) [000] d..3 10.0: print: B|1|x", false},
	}
	for _, tc := range cases {
		got := interruptEndpointValidationFailure(1, tc.line) != nil
		if got != tc.want {
			t.Fatalf("interrupt verdict flipped for %q: got %v want %v", tc.line, got, tc.want)
		}
	}
	// Every mintable name must pass the prescreen.
	for _, name := range []string{"irq_handler_entry", "irq_handler_exit", "softirq_entry", "softirq_exit", "ipi_entry", "ipi_exit"} {
		if !interruptEndpointRawCandidate("  x-1 (1) [000] d..3 1.0: " + name + ": ") {
			t.Fatalf("prescreen must admit %s rows", name)
		}
	}
}

func TestDurationEndpointFallbackPrescreenKeepsFallbackReachable(t *testing.T) {
	// Header pid is non-numeric, so ftraceLineRE rejects the row; only the
	// fallback grammar can audit it. The prescreen must keep that lane alive.
	line := "  kworker/u16:5-badpid [002] d..3 10.250000: workqueue_execute_start: work struct=nope"
	failure := durationEndpointRawValidationFailure(7, line)
	if failure == nil || failure.Family != durationOrderWorkqueue {
		t.Fatalf("fallback-grammar workqueue audit lost: %+v", failure)
	}
	if !durationEndpointFallbackCandidate(line) {
		t.Fatal("prescreen must admit workqueue_execute_ rows")
	}
	if durationEndpointFallbackCandidate("  app-1 (1) [000] d..3 10.0: sched_switch: prev_pid=1") {
		t.Fatal("prescreen must reject non-endpoint rows")
	}
}

// --- #3/#23: bounded tracker + amortized resets ---------------------------

func TestDurationTrackerLaneBudgetFailsClosed(t *testing.T) {
	tracker := newDurationOrderTracker()
	for i := 0; i < durationOrderTrackerLaneBudget+50; i++ {
		ev := Event{
			Line: i + 1, Ts: 1.0 + float64(i)*0.001, Type: EventTraceMark, PID: 42,
			SpanAction: "C", SpanName: fmt.Sprintf("counter_%d", i), SpanValue: "1",
			FieldText: fmt.Sprintf("C|42|counter_%d|1", i),
		}
		tracker.observeAll(ev)
	}
	if got := len(tracker.familyLanes[durationOrderTraceCounter]); got > durationOrderTrackerLaneBudget {
		t.Fatalf("counter lanes exceed budget: %d", got)
	}
	if !tracker.capped[durationOrderTraceCounter] {
		t.Fatal("budget overflow must mark the family capped (fail-close), not drop lanes silently")
	}
	if tracker.capped[durationOrderTraceSpan] {
		t.Fatal("unrelated families must stay uncapped")
	}
}

func TestDurationTrackerBudgetSurfacesAsOrderAuditTruncated(t *testing.T) {
	events := make([]Event, 0, durationOrderTrackerLaneBudget+10)
	for i := 0; i < durationOrderTrackerLaneBudget+10; i++ {
		events = append(events, Event{
			Line: i + 1, Ts: 1.0 + float64(i)*0.001, Type: EventTraceMark, PID: 42,
			SpanAction: "C", SpanName: fmt.Sprintf("c%d", i), SpanValue: "1",
			FieldText: fmt.Sprintf("C|42|c%d|1", i),
		})
	}
	idx := &Index{Events: events, TimestampOrder: TraceTimestampOrderUnknown}
	failures := durationOrderFailuresForQuery(idx, Query{})
	violation := failures[durationOrderTraceCounter]
	if violation == nil || violation.Lane != "order_audit_truncated" {
		t.Fatalf("budget overflow must fail-close the family via order_audit_truncated: %+v", violation)
	}
}

func TestDurationTrackerResetPIDClearsOnlyOwnedLanes(t *testing.T) {
	tracker := newDurationOrderTracker()
	open := func(pid int, work string) {
		tracker.observeAll(Event{
			Line: 1, Ts: 1.0, Type: EventWorkqueue, PID: pid,
			Name: "workqueue_execute_start", FieldText: "work struct=0xdeadbeef" + work,
		})
	}
	// Two owners with open workqueue lanes (distinct pointers).
	open(10, "00")
	open(20, "11")
	if len(tracker.last) != 2 {
		t.Fatalf("expected 2 open lanes, got %d", len(tracker.last))
	}
	tracker.resetPID(10)
	if len(tracker.last) != 1 {
		t.Fatalf("resetPID(10) must clear exactly pid 10's lane: %d lanes left", len(tracker.last))
	}
	if len(tracker.ownerLanes[10]) != 0 {
		t.Fatal("inverse owner index must drop the cleared pid")
	}
	if len(tracker.ownerLanes[20]) != 1 {
		t.Fatal("unrelated owner's inverse index must survive")
	}
}

func TestDurationTrackerResetTraceMarkPIDUsesStackMembership(t *testing.T) {
	tracker := newDurationOrderTracker()
	asyncS := func(pid int, name string, cookie string) {
		tracker.observeAll(Event{
			Line: 1, Ts: 1.0, Type: EventTraceMark, PID: pid,
			SpanAction: "S", SpanName: name, SpanValue: cookie,
			FieldText: fmt.Sprintf("S|%d|%s|%s", pid, name, cookie),
		})
	}
	asyncS(10, "sharedLane", "7") // pid 10 opens
	asyncS(20, "otherLane", "9")  // pid 20 opens a different lane
	if len(tracker.traceSpanOwners) != 2 {
		t.Fatalf("expected 2 async lanes, got %d", len(tracker.traceSpanOwners))
	}
	tracker.resetTraceMarkPID(10)
	if len(tracker.traceSpanOwners) != 1 {
		t.Fatalf("reset must clear exactly the lane whose stack holds pid 10: %d lanes", len(tracker.traceSpanOwners))
	}
	for lane := range tracker.traceSpanOwners {
		if !strings.Contains(lane.key, "otherLane") {
			t.Fatalf("wrong lane survived: %+v", lane)
		}
	}
	if len(tracker.spanOwnerLanes[10]) != 0 {
		t.Fatal("span-owner inverse index must drop pid 10")
	}
}

// TestDurationTrackerInverseIndexesStayConsistent pins the bookkeeping
// invariants under a mixed open/close/sample/reset sequence: familyLanes
// mirrors the domain of last; ownerLanes mirrors owners; spanOwnerLanes
// counts match the surviving stacks.
func TestDurationTrackerInverseIndexesStayConsistent(t *testing.T) {
	tracker := newDurationOrderTracker()
	feed := []Event{
		{Line: 1, Ts: 1.0, Type: EventTraceMark, PID: 10, SpanAction: "B", FieldText: "B|10|a"},
		{Line: 2, Ts: 1.1, Type: EventTraceMark, PID: 10, SpanAction: "S", SpanName: "x", SpanValue: "1", FieldText: "S|10|x|1"},
		{Line: 3, Ts: 1.2, Type: EventTraceMark, PID: 11, SpanAction: "S", SpanName: "x", SpanValue: "1", FieldText: "S|11|x|1"},
		{Line: 4, Ts: 1.3, Type: EventWorkqueue, PID: 12, Name: "workqueue_execute_start", FieldText: "work struct=0xdeadbeef22"},
		{Line: 5, Ts: 1.4, Type: EventTraceMark, PID: 10, SpanAction: "E", FieldText: "E|10"},
		{Line: 6, Ts: 1.5, Type: EventTraceMark, PID: 99, SpanAction: "F", SpanName: "x", SpanValue: "1", FieldText: "F|99|x|1"},
		{Line: 7, Ts: 1.6, Type: EventWorkqueue, PID: 12, Name: "workqueue_execute_end", FieldText: "work struct=0xdeadbeef22"},
		{Line: 8, Ts: 1.7, Type: EventTraceMark, PID: 42, SpanAction: "C", SpanName: "ctr", SpanValue: "5", FieldText: "C|42|ctr|5"},
	}
	for _, ev := range feed {
		tracker.observeAll(ev)
	}
	tracker.resetPID(11)
	// Invariant checks.
	familyCount := 0
	for _, lanes := range tracker.familyLanes {
		familyCount += len(lanes)
		for lane := range lanes {
			if _, ok := tracker.last[lane]; !ok {
				t.Fatalf("familyLanes holds lane absent from last: %+v", lane)
			}
		}
	}
	if familyCount != len(tracker.last) {
		t.Fatalf("familyLanes cardinality %d != last %d", familyCount, len(tracker.last))
	}
	ownerCount := 0
	for owner, lanes := range tracker.ownerLanes {
		ownerCount += len(lanes)
		for lane := range lanes {
			if tracker.owners[lane] != owner {
				t.Fatalf("ownerLanes[%d] holds lane owned by %d", owner, tracker.owners[lane])
			}
		}
	}
	if ownerCount != len(tracker.owners) {
		t.Fatalf("ownerLanes cardinality %d != owners %d", ownerCount, len(tracker.owners))
	}
	spanCounts := map[int]map[durationOrderLane]int{}
	for lane, stack := range tracker.traceSpanOwners {
		for _, owner := range stack {
			byLane := spanCounts[owner]
			if byLane == nil {
				byLane = map[durationOrderLane]int{}
				spanCounts[owner] = byLane
			}
			byLane[lane]++
		}
	}
	for owner, wantByLane := range spanCounts {
		for lane, want := range wantByLane {
			if got := tracker.spanOwnerLanes[owner][lane]; got != want {
				t.Fatalf("spanOwnerLanes[%d][%v]=%d want %d", owner, lane, got, want)
			}
		}
	}
	for owner, byLane := range tracker.spanOwnerLanes {
		for lane, got := range byLane {
			if want := spanCounts[owner][lane]; got != want {
				t.Fatalf("stale spanOwnerLanes[%d][%v]=%d want %d", owner, lane, got, want)
			}
		}
	}
}

// --- #24: per-index memo ---------------------------------------------------

func TestDurationOrderFailuresForQueryMemoizedPerIndex(t *testing.T) {
	events := []Event{
		{Line: 1, Ts: 2.0, Type: EventTraceMark, PID: 10, SpanAction: "B", FieldText: "B|10|s"},
		{Line: 2, Ts: 1.5, Type: EventTraceMark, PID: 10, SpanAction: "E", FieldText: "E|10"},
	}
	idx := &Index{Events: events, TimestampOrder: TraceTimestampOrderRegressed}
	first := durationOrderFailuresForQuery(idx, Query{})
	if first[durationOrderTraceSpan] == nil {
		t.Fatalf("rollback must be detected: %+v", first)
	}
	// Mutating Events after the first call must NOT change the verdict —
	// proof that the scan ran once and is served from the per-index memo.
	idx.Events = nil
	second := durationOrderFailuresForQuery(idx, Query{})
	if second[durationOrderTraceSpan] == nil {
		t.Fatal("memoized scan must survive event-slice mutation (scan re-ran instead of memo)")
	}
	// The q filter still applies post-memo: a bounded query that excludes the
	// rollback (both timestamps past TimeEnd is the only exclusion arm).
	filtered := durationOrderFailuresForQuery(idx, Query{TimeEnd: 1.0})
	if filtered[durationOrderTraceSpan] != nil {
		t.Fatalf("post-memo relevance filter lost: %+v", filtered[durationOrderTraceSpan])
	}
}

// TestMemoCapDoesNotFalseCloseInWindowWitness (复核 F3): with the old
// 64-witness memo cap, 64+ violations sitting entirely AFTER the query window
// pushed the single in-window violation past the cap and collapsed the whole
// family into order_audit_truncated. The 1024 memo cap keeps the precise
// witness reachable; capped fail-close survives past the larger cap.
func TestMemoCapDoesNotFalseCloseInWindowWitness(t *testing.T) {
	var all []Event
	line := 1
	// 70 post-window rollbacks on distinct sync lanes (pids 1000+i), minted
	// BEFORE the in-window witness in scan order so they flood the memo cap
	// first (the exact false-close shape).
	for i := 0; i < 70; i++ {
		pid := 1000 + i
		all = append(all,
			Event{Line: line, Ts: 100.0, Type: EventTraceMark, PID: pid, SpanAction: "B", FieldText: "B|x"},
			Event{Line: line + 1, Ts: 99.0, Type: EventTraceMark, PID: pid, SpanAction: "E", FieldText: "E"},
		)
		line += 2
	}
	// One in-window rollback (workqueue lane), scanned LAST.
	all = append(all,
		Event{Line: line, Ts: 5.0, Type: EventWorkqueue, PID: 7, Name: "workqueue_execute_start", FieldText: "work struct=0xdeadbeef77"},
		Event{Line: line + 1, Ts: 4.5, Type: EventWorkqueue, PID: 7, Name: "workqueue_execute_end", FieldText: "work struct=0xdeadbeef77"},
	)
	idx := &Index{Events: all, TimestampOrder: TraceTimestampOrderRegressed}
	failures := durationOrderFailuresForQuery(idx, Query{TimeStart: 4.0, TimeEnd: 6.0})
	violation := failures[durationOrderWorkqueue]
	if violation == nil {
		t.Fatal("in-window workqueue rollback must surface")
	}
	if violation.Lane == "order_audit_truncated" {
		t.Fatalf("post-window witness flood must not collapse the in-window witness into a family truncation: %+v", violation)
	}
	if violation.CurrentTs != 4.5 || violation.PreviousTs != 5.0 {
		t.Fatalf("precise witness expected: %+v", violation)
	}
}

func TestFrequencyOrderIntegrityConsumesSameMemo(t *testing.T) {
	events := []Event{
		{Line: 1, Ts: 2.0, Type: EventCPUFrequency, CPU: 3, Frequency: 100, Name: "cpu_frequency", CPUForField: 3, CPUForFieldValid: true, CPUForFieldPresent: true},
		{Line: 2, Ts: 1.0, Type: EventCPUFrequency, CPU: 3, Frequency: 200, Name: "cpu_frequency", CPUForField: 3, CPUForFieldValid: true, CPUForFieldPresent: true},
	}
	idx := &Index{Events: events, TimestampOrder: TraceTimestampOrderRegressed}
	first := frequencyOrderIntegrityForQuery(idx, Query{})
	if !first.frequencyUnsafe(3) {
		t.Fatalf("cpu3 frequency rollback must fail-close: %+v", first)
	}
	idx.Events = nil
	second := frequencyOrderIntegrityForQuery(idx, Query{})
	if !second.frequencyUnsafe(3) {
		t.Fatal("frequency integrity must consume the per-index memo")
	}
}

// --- #25: pairing hygiene ---------------------------------------------------

// TestResetTraceMarkSyncPairingStateScopesToSource: the reset invalidates
// only the named physical source and emitter (a lifecycle/malformed row in
// one attachment must never erase an identically numbered emitter's open
// state in another attachment). Rebase note (origin/main 4092164e): the async
// half of the original #25 pin was structurally superseded by the typed
// traceMarkAsyncPairer (per-source/per-owner cohort FSM with its own
// lifecycle-cut tests); only the sync-stack scoping remains this pin's
// responsibility.
func TestResetTraceMarkSyncPairingStateScopesToSource(t *testing.T) {
	stacks := map[string][]Event{
		traceMarkSyncPairingKey("srcA", 10): {{PID: 10}},
		traceMarkSyncPairingKey("srcA", 11): {{PID: 11}},
		traceMarkSyncPairingKey("srcB", 10): {{PID: 10}},
	}
	resetTraceMarkSyncPairingState("srcA", 10, stacks)
	if _, ok := stacks[traceMarkSyncPairingKey("srcA", 10)]; ok {
		t.Fatal("srcA/pid10 sync stack must be cleared")
	}
	if _, ok := stacks[traceMarkSyncPairingKey("srcA", 11)]; !ok {
		t.Fatal("srcA/pid11 must survive a pid10 reset")
	}
	if _, ok := stacks[traceMarkSyncPairingKey("srcB", 10)]; !ok {
		t.Fatal("srcB sync stack must survive a srcA reset")
	}
	resetTraceMarkSyncPairingState("", 10, stacks)
	resetTraceMarkSyncPairingState("srcB", -1, stacks)
	if _, ok := stacks[traceMarkSyncPairingKey("srcB", 10)]; !ok {
		t.Fatal("empty-source/negative-pid resets must be no-ops")
	}
}

func TestResolveArtifactSourceIndexMatchesSpanResolution(t *testing.T) {
	sources := []TraceArtifactSource{
		{SourcePath: "a", CausalCompatible: true, LocalLineCount: 10, VirtualLineBase: 0},
		{SourcePath: "iso", CausalCompatible: false, LocalLineCount: 10, VirtualLineBase: 100},
		{SourcePath: "b", CausalCompatible: true, LocalLineCount: 5, VirtualLineBase: 200},
		// Overlapping (hand-built pathological) source to exercise ambiguity.
		{SourcePath: "overlap", CausalCompatible: true, LocalLineCount: 3, VirtualLineBase: 202},
	}
	for _, line := range []int{-1, 0, 1, 10, 11, 100, 105, 200, 201, 202, 203, 205, 206, 300} {
		spans := resolveTraceArtifactSpans(sources, line, line)
		wantOK := len(spans) == 1
		wantPath := ""
		if wantOK {
			wantPath = spans[0].SourcePath
		}
		gotIdx, gotOK := resolveTraceArtifactSourceIndexForLine(sources, line)
		if gotOK != wantOK {
			t.Fatalf("line %d: ok mismatch got %v want %v (spans=%+v)", line, gotOK, wantOK, spans)
		}
		if gotOK && sources[gotIdx].SourcePath != wantPath {
			t.Fatalf("line %d: path mismatch got %q want %q", line, sources[gotIdx].SourcePath, wantPath)
		}
	}
}

func TestBlockPairingLaneDeletionKeepsVerdicts(t *testing.T) {
	idx := &Index{Path: "t.systrace"}
	add := func(line int, ts float64, name string) {
		typ := EventBlockIssue
		if strings.HasSuffix(name, "complete") {
			typ = EventBlockComplete
		}
		idx.Events = append(idx.Events, Event{
			Line: line, Ts: ts, Type: typ, Name: name, PID: 9,
			BlockIOFields: &BlockIOFields{Dev: "8,0", Op: "R", Sector: 100, Len: 8, IdentityParsed: true, IdentityValid: true},
		})
	}
	// Pair 1 closes, identical identity reopens and closes again, then an
	// ambiguous cohort (two concurrent starts) closes suppressed.
	add(1, 1.0, "block_rq_issue")
	add(2, 1.1, "block_rq_complete")
	add(3, 2.0, "block_rq_issue")
	add(4, 2.2, "block_rq_complete")
	add(5, 3.0, "block_rq_issue")
	add(6, 3.1, "block_rq_issue")
	add(7, 3.2, "block_rq_complete")
	add(8, 3.3, "block_rq_complete")
	out := computeBlockIOLatencies(idx, Query{}, 8)
	if len(out.latencies) != 2 {
		t.Fatalf("two clean pairs expected after lane recycling: %+v", out.latencies)
	}
	var ambiguous int
	for _, summary := range out.summaries {
		ambiguous += summary.AmbiguousCohortCount
	}
	if ambiguous != 1 {
		t.Fatalf("depth-2 cohort must stay ambiguous: %+v", out.summaries)
	}
}

// --- #36: dual-coordinate witnesses ----------------------------------------

func TestBundleWitnessesCarrySourceCoordinates(t *testing.T) {
	dir := t.TempDir()
	perftrace := filepath.Join(dir, "cap.perftrace")
	systrace := filepath.Join(dir, "cap.systrace")
	bundle := filepath.Join(dir, "cap.tracebundle.json")
	// Schema V2 reserves the primary systrace as the first merge member. The
	// end-to-end contract here is therefore source/local coordinate retention;
	// TestSingleFileWitnessStaysTerse separately pins non-zero-base rendering.
	perfBody := " app-20 (20) [001] .... 10.001000: perf_sample: cpu=1 pid=20 tid=20 period=9000 event=cpu-cycles symbol=X dso=l.so source=test\n"
	sysBody := strings.Join([]string{
		" app-10 (10) [000] d..3 10.100000: print: B|10|Span",
		" app-10 (10) [000] d..3 10.050000: print: E|10",
		" app-10 (10) [000] d..3 10.200000: sched_switch: prev_comm=app prev_pid=10 prev_prio=100 prev_state=S ==> next_comm=w next_prio=120",
		"",
	}, "\n")
	if err := os.WriteFile(perftrace, []byte(perfBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(systrace, []byte(sysBody), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{"version":"t","systrace":"cap.systrace","artifacts":[
  {"type":"perftrace","path":"cap.perftrace","perf_capability":{"time_domain":"trace_seconds","trace_query_ready":true}},
  {"type":"systrace","path":"cap.systrace"}
],"perf_clock_alignments":[{"artifact_path":"cap.perftrace","perf_time_domain":"trace_seconds","trace_time_domain":"trace_seconds","calibrated":false}]}`
	writeTraceBundleV2ForTest(t, bundle, []byte(manifest))
	idx, err := BuildIndex(context.Background(), bundle)
	if err != nil {
		t.Fatal(err)
	}
	var systraceBase int
	for _, source := range idx.TraceArtifacts {
		if strings.HasSuffix(source.SourcePath, ".systrace") {
			systraceBase = source.VirtualLineBase
		}
	}
	if systraceBase != 0 {
		t.Fatalf("V2 primary systrace must own the first merge slot: %+v", idx.TraceArtifacts)
	}
	foundDuration := false
	for i := range idx.durationOrderFailures {
		failure := &idx.durationOrderFailures[i]
		if failure.Family != durationOrderTraceSpan || failure.SourcePath == "" {
			continue
		}
		foundDuration = true
		if failure.LocalLine != 2 || failure.Line != systraceBase+2 {
			t.Fatalf("duration witness coordinates: %+v (base=%d)", failure, systraceBase)
		}
		reason := failure.reason()
		if !strings.Contains(reason, fmt.Sprintf("line=%d", failure.Line)) ||
			!strings.Contains(reason, "source=") {
			t.Fatalf("bundle witness must render its line and source: %q", reason)
		}
		if strings.Contains(reason, "local_line=") {
			t.Fatalf("coinciding global/local coordinates must stay terse: %q", reason)
		}
	}
	if !foundDuration {
		t.Fatalf("trace-span rollback witness missing: %+v", idx.durationOrderFailures)
	}
	foundRow := false
	for i := range idx.schedulerRowIntegrityFailures {
		failure := &idx.schedulerRowIntegrityFailures[i]
		if failure.SourcePath == "" {
			continue
		}
		foundRow = true
		if failure.LocalLine != 3 || failure.Line != systraceBase+3 {
			t.Fatalf("scheduler row witness coordinates: %+v (base=%d)", failure, systraceBase)
		}
		if reason := failure.reason(); !strings.Contains(reason, "source=") || strings.Contains(reason, "local_line=") {
			t.Fatalf("base-zero scheduler witness must render source without a redundant local line: %q", reason)
		}
	}
	if !foundRow {
		t.Fatalf("scheduler row witness missing: %+v", idx.schedulerRowIntegrityFailures)
	}
}

func TestSingleFileWitnessStaysTerse(t *testing.T) {
	violation := durationOrderViolation{
		Family: durationOrderTraceSpan, Lane: "l", LaneKey: "k",
		PreviousTs: 2, CurrentTs: 1, Line: 7, SourcePath: "/tmp/x.systrace",
	}
	if reason := violation.reason(); strings.Contains(reason, "local_line=") {
		t.Fatalf("physical-coordinate witness must not grow a local_line marker: %q", reason)
	}
	rebased := violation
	rebased.LocalLine = 7
	rebased.Line = 107
	if reason := rebased.reason(); !strings.Contains(reason, "local_line=7") || !strings.Contains(reason, "line=107") {
		t.Fatalf("rebased witness must carry both coordinates: %q", reason)
	}
	// Base-0 artifact: coordinates coincide, marker stays off.
	coinciding := violation
	coinciding.LocalLine = 7
	if reason := coinciding.reason(); strings.Contains(reason, "local_line=") {
		t.Fatalf("coinciding coordinates must stay terse: %q", reason)
	}
}

func TestIncarnationWitnessRendersLocalCoordinates(t *testing.T) {
	conflict := threadIncarnationConflict{
		PID: 11, Signal: "sched_wakeup_new",
		PreviousLine: 105, BoundaryLine: 109, BoundaryTs: 10.4,
		SourcePath: "/tmp/cap.systrace", LocalPreviousLine: 5, LocalBoundaryLine: 9,
	}
	reason := conflict.reason()
	if !strings.Contains(reason, "previous_line=105") || !strings.Contains(reason, "boundary_line=109") ||
		!strings.Contains(reason, "local_previous_line=5") || !strings.Contains(reason, "local_boundary_line=9") {
		t.Fatalf("rebased incarnation witness must carry both coordinate systems: %q", reason)
	}
	physical := conflict
	physical.LocalPreviousLine, physical.LocalBoundaryLine = 105, 109
	physical.PreviousLine, physical.BoundaryLine = 105, 109
	if reason := physical.reason(); strings.Contains(reason, "local_boundary_line=") {
		t.Fatalf("physical-coordinate incarnation witness must stay terse: %q", reason)
	}
}

// --- #37: typed raw-unavailable caveats -------------------------------------

func TestRawUnavailableCaveatsAreReasonSpecific(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "raw.systrace")
	body := " app-10 (10) [000] d..3 10.0: sched_switch: prev_comm=a prev_pid=10 prev_prio=1 prev_state=S ==> next_comm=b next_pid=11 next_prio=2\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	// (a) Artifact deleted while the in-process index stays alive → open
	// failure must NOT be described as an identity mismatch.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	res := Run(idx, Query{View: "event_search", Limit: 5})
	if len(res.Events) == 0 || res.Events[0].RawUnavailableReason != "artifact_open_failed" {
		t.Fatalf("expected artifact_open_failed rows: %+v", res.Events)
	}
	if !containsSubstring(res.Caveats, "raw_artifact_open_failed=true") {
		t.Fatalf("open failure needs its own caveat: %v", res.Caveats)
	}
	if containsSubstring(res.Caveats, "raw_artifact_identity_mismatch") {
		t.Fatalf("open failure must not claim an identity mismatch: %v", res.Caveats)
	}
	// (b) Artifact replaced with different bytes → identity mismatch keeps
	// its historical wording.
	if err := os.WriteFile(path, []byte(body+body), 0o644); err != nil {
		t.Fatal(err)
	}
	res = Run(idx, Query{View: "event_search", Limit: 5})
	if len(res.Events) == 0 || res.Events[0].RawUnavailableReason != "artifact_identity_changed" {
		t.Fatalf("expected artifact_identity_changed rows: %+v", res.Events)
	}
	if !containsSubstring(res.Caveats, "raw_artifact_identity_mismatch=true") {
		t.Fatalf("identity change must keep the identity caveat: %v", res.Caveats)
	}
	// (c) clock_inverse_unsafe describes a precision limit, not withheld raw
	// text.
	fake := Result{View: "event_search", Events: []EventView{{RawUnavailableReason: "clock_inverse_unsafe"}}}
	caveats := resultCaveats(idx, Query{View: "event_search"}, fake)
	if !containsSubstring(caveats, "raw_source_ts_inverse_unsafe=true") {
		t.Fatalf("clock inverse arm needs its own caveat: %v", caveats)
	}
	if containsSubstring(caveats, "raw_artifact_identity_mismatch") {
		t.Fatalf("clock inverse arm must not claim identity mismatch: %v", caveats)
	}
}

// --- #39: child caveats survive composite merge ----------------------------

func TestCompositeMergePreservesChildCaveats(t *testing.T) {
	dir := t.TempDir()
	systrace := filepath.Join(dir, "cap.systrace")
	perftrace := filepath.Join(dir, "cap.perftrace")
	bundle := filepath.Join(dir, "cap.tracebundle.json")
	// Two same-named threads in different processes make the thread selector
	// ambiguous, so the relation-scope seed resolution fails with a caveat.
	sysBody := strings.Join([]string{
		" worker-11 (100) [000] d..3 10.000000: sched_switch: prev_comm=worker prev_pid=11 prev_prio=100 prev_state=S ==> next_comm=x next_pid=1 next_prio=1",
		" worker-22 (200) [000] d..3 10.100000: sched_switch: prev_comm=worker prev_pid=22 prev_prio=100 prev_state=S ==> next_comm=x next_pid=1 next_prio=1",
		"",
	}, "\n")
	if err := os.WriteFile(systrace, []byte(sysBody), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(perftrace, []byte(" app-20 (20) [001] .... 10.001: perf_sample: cpu=1 pid=20 tid=20 period=1 event=cpu-cycles symbol=X dso=l.so source=test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{"version":"t","systrace":"cap.systrace","artifacts":[
  {"type":"systrace","path":"cap.systrace"},
  {"type":"perftrace","path":"cap.perftrace","perf_capability":{"time_domain":"trace_seconds","trace_query_ready":true}}
],"perf_clock_alignments":[{"artifact_path":"cap.perftrace","perf_time_domain":"trace_seconds","trace_time_domain":"trace_seconds","calibrated":false}]}`
	writeTraceBundleV2ForTest(t, bundle, []byte(manifest))
	opts := BuildOptions{
		AllowWindowedParse: true,
		TimeStart:          9.0, TimeStartSet: true, TimeEnd: 11.0, TimeEndSet: true,
		RelationScoped: true, ScopeThread: "worker",
	}
	idx, err := BuildIndexWithOptions(context.Background(), bundle, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !containsSubstring(idx.Caveats, "relation_scope_thread_ambiguous") {
		t.Fatalf("child relation-scope disclosure lost in composite merge: %v", idx.Caveats)
	}
}

// --- #40: one-systrace authority enforced at the finalizer ------------------

func TestPathListLaneInheritsOneSystraceAuthority(t *testing.T) {
	specs := traceArtifactSpecsForPaths([]string{"/tmp/a.systrace", "/tmp/b.systrace"})
	if len(specs) != 2 {
		t.Fatalf("expected 2 specs, got %d", len(specs))
	}
	if !specs[0].source.CausalCompatible {
		t.Fatalf("first systrace keeps causal authority: %+v", specs[0].source)
	}
	second := specs[1].source
	if second.CausalCompatible || second.ClockAlignment != TraceClockAlignmentIsolated {
		t.Fatalf("second systrace must be force-isolated by the finalizer: %+v", second)
	}
	if !strings.Contains(second.IsolationReason, "only one systrace causal authority") {
		t.Fatalf("isolation reason must name the authority rule: %q", second.IsolationReason)
	}
	// The bundle lane keeps its historical behavior (regression guard for
	// the rule's relocation into finalizeTraceArtifactSpecs).
	single := traceArtifactSpecsForPaths([]string{"/tmp/a.systrace", "/tmp/a.perftrace"})
	for _, spec := range single {
		if spec.source.Kind == "systrace" && !spec.source.CausalCompatible {
			t.Fatalf("lone systrace must stay authoritative: %+v", spec.source)
		}
	}
}

// --- #41: composite vs direct interface-join consistency --------------------

func TestInterfaceJoinConsistentAcrossEntryPointsUnderRegression(t *testing.T) {
	body := ` app-10 (10) [000] d..3 5.000000: print: B|10|transact[com.test.IFoo:3]
 app-10 (10) [000] d..3 4.500000: binder_transaction: transaction=77 dest_node=1 dest_proc=99 dest_thread=0 reply=0 flags=0x10 code=0x3
 app-10 (10) [000] d..3 4.600000: print: E|10
 server-99 (99) [001] d..3 5.100000: binder_transaction_received: transaction=77
`
	dirA := t.TempDir()
	direct := filepath.Join(dirA, "direct.systrace")
	if err := os.WriteFile(direct, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	dirB := t.TempDir()
	child := filepath.Join(dirB, "capture.systrace")
	if err := os.WriteFile(child, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(dirB, "wrapped.tracebundle.json")
	if err := os.WriteFile(bundle, []byte(`{"version":"t","systrace":"capture.systrace","artifacts":[{"type":"systrace","path":"capture.systrace"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	idxDirect, err := BuildIndex(context.Background(), direct)
	if err != nil {
		t.Fatal(err)
	}
	idxBundle, err := BuildIndex(context.Background(), bundle)
	if err != nil {
		t.Fatal(err)
	}
	for name, idx := range map[string]*Index{"direct": idxDirect, "bundle": idxBundle} {
		res := BuildIPCGraph(idx, Query{})
		if len(res.Edges) != 1 {
			t.Fatalf("%s: binder edge itself must survive: %+v", name, res.Edges)
		}
		// The trace_span lane order is untrustworthy (physical B/E rollback),
		// so BOTH entry points must withhold the interface join — before this
		// pin, the direct lane published IFoo while the composite lane
		// silently published "" for the same capture.
		if res.Edges[0].Interface != "" {
			t.Fatalf("%s: interface join must fail closed under a trace_span rollback: %+v", name, res.Edges[0])
		}
		if !containsSubstring(res.Caveats, "trace_mark_interface_join_fail_closed=true") {
			t.Fatalf("%s: fail-close needs its typed caveat: %v", name, res.Caveats)
		}
	}
}

// TestInterfaceJoinSurvivesHealthyTrace guards the fail-close gate's
// precision: without a trace_span rollback the interface join must keep
// publishing.
func TestInterfaceJoinSurvivesHealthyTrace(t *testing.T) {
	body := ` app-10 (10) [000] d..3 4.000000: print: B|10|transact[com.test.IFoo:3]
 app-10 (10) [000] d..3 4.500000: binder_transaction: transaction=77 dest_node=1 dest_proc=99 dest_thread=0 reply=0 flags=0x10 code=0x3
 app-10 (10) [000] d..3 4.600000: print: E|10
 server-99 (99) [001] d..3 5.100000: binder_transaction_received: transaction=77
`
	dir := t.TempDir()
	direct := filepath.Join(dir, "healthy.systrace")
	if err := os.WriteFile(direct, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, err := BuildIndex(context.Background(), direct)
	if err != nil {
		t.Fatal(err)
	}
	res := BuildIPCGraph(idx, Query{})
	if len(res.Edges) != 1 || res.Edges[0].Interface != "com.test.IFoo:3" {
		t.Fatalf("healthy trace must keep the verbatim interface join: %+v", res.Edges)
	}
}

// --- #35: direct perftrace capability disclosure ----------------------------

func TestDirectPerftraceCarriesCapabilityUnattestedCaveat(t *testing.T) {
	dir := t.TempDir()
	perftrace := filepath.Join(dir, "solo.perftrace")
	if err := os.WriteFile(perftrace, []byte(" app-20 (20) [001] .... 10.001: perf_sample: cpu=1 pid=20 tid=20 period=1 event=cpu-cycles symbol=X dso=l.so source=test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, err := BuildIndex(context.Background(), perftrace)
	if err != nil {
		t.Fatal(err)
	}
	if !containsSubstring(idx.Caveats, "perftrace_capability_unattested=true") {
		t.Fatalf("direct perftrace must disclose unattested capability: %v", idx.Caveats)
	}
	res := Run(idx, Query{View: "event_search", Limit: 5})
	if !containsSubstring(res.Caveats, "perftrace_capability_unattested=true") {
		t.Fatalf("disclosure must reach query results: %v", res.Caveats)
	}
	// The disclosure is perftrace-lane-scoped: a direct systrace never
	// carries it.
	plain := filepath.Join(dir, "plain.systrace")
	if err := os.WriteFile(plain, []byte(" app-10 (10) [000] d..3 10.0: sched_switch: prev_comm=a prev_pid=10 prev_prio=1 prev_state=S ==> next_comm=b next_pid=11 next_prio=2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plainIdx, err := BuildIndex(context.Background(), plain)
	if err != nil {
		t.Fatal(err)
	}
	if containsSubstring(plainIdx.Caveats, "perftrace_capability_unattested") {
		t.Fatalf("direct systrace must not carry the perftrace disclosure: %v", plainIdx.Caveats)
	}
	// Bundle children must NOT carry it: their rows pass the capability
	// admission gate instead.
	systrace := filepath.Join(dir, "cap.systrace")
	child := filepath.Join(dir, "cap.perftrace")
	bundle := filepath.Join(dir, "cap.tracebundle.json")
	if err := os.WriteFile(systrace, []byte(" app-10 (10) [000] d..3 10.0: sched_switch: prev_comm=a prev_pid=10 prev_prio=1 prev_state=S ==> next_comm=b next_pid=11 next_prio=2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, []byte(" app-20 (20) [001] .... 10.001: perf_sample: cpu=1 pid=20 tid=20 period=1 event=cpu-cycles symbol=X dso=l.so source=test\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest := `{"version":"t","systrace":"cap.systrace","artifacts":[
  {"type":"systrace","path":"cap.systrace"},
  {"type":"perftrace","path":"cap.perftrace","perf_capability":{"time_domain":"trace_seconds","trace_query_ready":true}}
],"perf_clock_alignments":[{"artifact_path":"cap.perftrace","perf_time_domain":"trace_seconds","trace_time_domain":"trace_seconds","calibrated":false}]}`
	writeTraceBundleV2ForTest(t, bundle, []byte(manifest))
	bundleIdx, err := BuildIndex(context.Background(), bundle)
	if err != nil {
		t.Fatal(err)
	}
	if containsSubstring(bundleIdx.Caveats, "perftrace_capability_unattested") {
		t.Fatalf("bundle children pass the admission gate and must not carry the direct-lane caveat: %v", bundleIdx.Caveats)
	}
}
