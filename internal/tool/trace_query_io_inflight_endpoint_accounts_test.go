package tool

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Inspect the query's actual bound distribution; expected marginals are
// independent of both its retained request preview and its operation subtotal.
func TestIOInFlightEndpointAccountsPublicDistribution(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	bus, result, _ := ioActivityPublicQuery(t, string(body), map[string]any{"time_start": 1, "time_end": 1.010})
	in := types.ObservationLedgerInputFromBusContext(bus, types.ObservationPromptRecordLimit)
	in.ToolResults = []types.ToolResult{result}
	contract := types.BuildRuntimeMeasurementContract(in)
	for _, obs := range result.Observations {
		if obs.Predicate != types.RuntimeIOInFlightGroupsPredicate {
			continue
		}
		r := types.AnswerRuntimeMeasurementReceipt{ObservationID: obs.ID, View: types.RuntimeMeasurementDistribution}
		if !types.BindRuntimeMeasurementReceipt(&r, contract) || r.BoundTable == nil || r.BoundTable.MemberSet != nil {
			t.Fatal("endpoint accounts lost their source or gained roster authority")
		}
		table := r.BoundTable
		if len(table.Rows) != 5 || len(table.Columns) != 15 {
			t.Fatal("endpoint marginals changed selectable rows or their original numeric cells")
		}
		want := map[[3]string][4]int{
			{"block_rq", "8,0", "R"}: {6, 3, 2, 1}, {"block_rq", "8,0", "W"}: {2, 2, 2, 2},
			{"block_bio", "8,0", "R"}: {1, 1, 0, 0}, {"block_rq", "8,1", "R"}: {1, 1, 1, 1},
			{"block_rq", "8,0", "同层同设备 2 种操作合并"}: {8, 5, 4, 3},
		}
		for i, row := range table.Rows {
			op := row[4]
			if op == "全部已纳入操作" {
				op = row[3]
			}
			key := [3]string{row[1], row[2], op}
			n, ok := want[key]
			note := fmt.Sprintf("第 %d 行 — block/%s %s %s：窗内发起事件 %d；已配对请求中，发起在窗内 %d，完成在窗内 %d，两端均在窗内 %d。", i+1, key[0], key[1], key[2], n[0], n[1], n[2], n[3])
			if !ok || !slices.Contains(table.Notes, note) {
				t.Fatalf("wrong row or population: %q not found", note)
			}
			delete(want, key)
		}
		if len(want) != 0 {
			t.Fatalf("missing domains: %v", want)
		}
		return
	}
	t.Fatal("missing native census")
}

func TestIOInFlightEndpointAccountsScopeAndBudget(t *testing.T) {
	window := &tracequery.IOInFlightWindow{StartTs: 0, EndTs: 1}
	c := &tracequery.IOInFlightEndpointWindowCounts{BothInside: 1, CompleteOnly: 3}
	one, bad := 1, 2
	g := tracequery.IOInFlightGroup{SourcePath: "one", Layer: "storage", EndpointFamily: "ufs", Dev: "8,0", Operation: "read", AcceptedPairCount: 4, IssueCount: 1, EndpointWindowCounts: c, PairedStartsInWindow: &one}
	s := tracequery.IOInFlightStats{Window: window, GroupCount: 9, OmittedGroups: 1}
	for i := 0; i < 8; i++ {
		row := g
		row.Dev = fmt.Sprint(i)
		s.Groups = append(s.Groups, row)
	}
	r := types.ObservationRecord{ID: "io", SourceRef: types.ObservationSourceRef{Path: "one"}}
	table, ok := ioInFlightEndpointDistribution(r, &s)
	if !ok || len(table.Rows) != 8 || len(table.Notes) != 12 || !strings.Contains(table.Notes[10], "省略 1 组") || !strings.Contains(table.Notes[11], "不代表设备排队") {
		t.Fatal("truncated group selection hid its original boundary or claimed an unseen row")
	}
	if !strings.Contains(table.Notes[9], "第 8 行 — storage/ufs 7 read：窗内发起事件 1；已配对请求中，发起在窗内 1，完成在窗内 4，两端均在窗内 1") {
		t.Fatal("carry-ins cannot be bounded by inside starts, even without displayed member witnesses")
	}
	s.LineStart = 1
	if _, ok := ioInFlightEndpointDistribution(r, &s); ok || ioInFlightEndpointNote(&s, g) != "" {
		t.Fatal("line window produced wall-clock marginal counts")
	}
	s.LineStart, s.Window = 0, nil
	if _, ok := ioInFlightGroupEndpoints(&s, g); ok {
		t.Fatal("unknown window is not measured zero")
	}
	for _, bounds := range []tracequery.IOInFlightWindow{{StartTs: 0, EndTs: 0}, {StartTs: math.Inf(-1), EndTs: 1}, {StartTs: 0, EndTs: math.NaN()}} {
		s.Window = &bounds
		if _, ok := ioInFlightGroupEndpoints(&s, g); ok {
			t.Fatal("invalid window acquired a known marginal")
		}
	}
	if _, ok := ioInFlightEndpoints(nil, 4, 1, &one); ok {
		t.Fatal("legacy started marginal cannot reconstruct completed count")
	}
	if _, ok := ioInFlightEndpoints(c, 4, 2, &bad); ok {
		t.Fatal("contradictory start marginal admitted")
	}
	if _, ok := ioInFlightEndpoints(&tracequery.IOInFlightEndpointWindowCounts{BothInside: math.MaxInt, CompleteOnly: 1}, math.MaxInt, math.MaxInt, nil); ok {
		t.Fatal("overflowing partition admitted")
	}
	if a, ok := ioInFlightEndpoints(&tracequery.IOInFlightEndpointWindowCounts{}, 0, 7, nil); !ok || a.issues != 7 || a.pairedStarts() != 0 || a.pairedCompletions() != 0 {
		t.Fatal("known empty partition lost independent real arrivals")
	}
}
