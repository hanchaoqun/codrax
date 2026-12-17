package tool

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Donghu, Yuanbao cold launch. Line 57585 is a marker from TID 27313 at
// exactly the time of the wake on 57586, not a witness of the dependency.
func TestDonghuYuanbaoWakeupHMC395(t *testing.T) {
	path := os.Getenv("CODRAX_HMC395_TRACE")
	if path == "" {
		t.Skip("set CODRAX_HMC395_TRACE to the pinned Yuanbao recording")
	}
	checkOriginal := func() {
		t.Helper()
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		hash := sha256.New()
		if n, err := io.Copy(hash, f); err != nil || n != 58926511 || fmt.Sprintf("%x", hash.Sum(nil)) != "42ed79ea1a68ef85770e95423fa3b7974a9143b7e3646305967fcad9514f02f4" {
			t.Fatalf("unexpected source: %d bytes, %x, %v", n, hash.Sum(nil), err)
		}
	}
	checkOriginal()
	t.Cleanup(checkOriginal)
	hmc176DisableExternalProviders(t)
	ctx, _, _ := hmc17NamedPathContextIn(t, t.TempDir())
	reg := NewRegistry()
	RegisterDefaults(reg)
	const start, wake, run, end = 10722.623062, 10722.760198, 10722.760224, 10722.762690
	const target, waker, wakeLine = 57534, 57555, 57586
	query := func(view string) (types.ToolResult, tracequery.Result) {
		t.Helper()
		args, err := json.Marshal(map[string]any{"view": view, "source": "path", "path": path, "pid": target, "time_start": start, "time_end": end})
		if err != nil {
			t.Fatal(err)
		}
		r, err := reg.Execute(ctx, "trace_query", args)
		if err != nil || !r.Success {
			t.Fatalf("%s: %v %s", view, err, r.Summary)
		}
		p := hmc17NamedPayload(t, r)
		if p.View != view || p.TimeStart != start || p.TimeEnd != end || p.TimeUnit != "seconds" {
			t.Fatalf("wrong query scope: %s [%v,%v) %s", p.View, p.TimeStart, p.TimeEnd, p.TimeUnit)
		}
		return r, p
	}
	r, p := query("thread_timeline")
	want := []struct {
		state           tracequery.ThreadState
		label           string
		a, b            float64
		first, last, us int
	}{
		{tracequery.StateSSleep, "S态睡眠", start, wake, 35953, wakeLine, 137136},
		{tracequery.StateRunnable, "可运行", wake, run, wakeLine, 57589, 26},
		{tracequery.StateRunning, "运行", run, end, 57589, 57807, 2466},
		// clampIntervals retains the next physical interval at the right
		// boundary, but its 825 us must contribute exactly zero here.
		{tracequery.StateSSleep, "S态睡眠", end, end, 57807, 57987, 0},
	}
	tl := p.Timeline
	if tl == nil || tl.Thread.PID != target || tl.IntegrityFailure != "" || len(tl.Intervals) != len(want) {
		t.Fatalf("target partition not available: %+v", tl)
	}
	table := nativeTimelinePublicTable(t, r, "thread_timeline_observation")
	if len(table.Rows) != len(want) {
		t.Fatalf("expected three measured intervals and a clamped boundary: %v", table.Rows)
	}
	for i, w := range want {
		iv := tl.Intervals[i]
		if iv.Thread.PID != target || iv.State != w.state || iv.StartTs != w.a || iv.EndTs != w.b ||
			iv.StartLine != w.first || iv.EndLine != w.last || math.Round(iv.DurationMs*1000) != float64(w.us) {
			t.Errorf("interval %d: got %+v, want %+v", i, iv, w)
		}
		row := table.Rows[i]
		if len(row) < 10 || row[1] != w.label || row[2] != fmt.Sprintf("%.6f", w.a) || row[3] != fmt.Sprintf("%.6f", w.b) ||
			row[8] != strconv.Itoa(w.first) || row[9] != strconv.Itoa(w.last) {
			t.Errorf("published interval %d shifted or relabeled: %v", i, row)
		} else if ms, err := strconv.ParseFloat(row[4], 64); err != nil || math.Round(ms*1000) != float64(w.us) {
			t.Errorf("published duration %q ms, want %d us", row[4], w.us)
		}
	}
	tail := tl.Intervals[3]
	if tail.DurationMs != 0 || tail.ActualStartTs != end || tail.ActualEndTs != 10722.763515 ||
		math.Round(tail.ActualDurationMs*1000) != 825 || len(table.Rows[3]) < 8 || table.Rows[3][4] != "0" || table.Rows[3][7] != "10722.763515" {
		t.Errorf("right-boundary witness leaked or lost its actual interval: %+v, %v", tail, table.Rows[3])
	}
	if tl.Intervals[1].WakeupLine != wakeLine || !tl.Intervals[2].CPUKnown || tl.Intervals[2].CPU != 4 {
		t.Error("wake and dispatch on CPU4 must remain separate")
	}
	r, p = query("wakeup_chain")
	c := p.WakeupChain
	if c == nil || c.Target.PID != target {
		t.Fatal("missing target wakeup chain")
	}
	direct := 0
	for _, edge := range c.Edges {
		if edge.WakeupLine == 57585 || edge.EvidenceLine == 57585 {
			t.Error("coincident marker promoted to dependency")
		}
		if edge.Wakee.PID == target {
			direct++
			if edge.WakeupLine != wakeLine || edge.WakeupTs != wake || edge.Waker.PID != waker || math.Round(edge.LatencyMs*1000) != 137136 {
				t.Errorf("wrong wakeup or pre-wake interval: %+v", edge)
			}
		}
	}
	if direct != 1 {
		t.Errorf("got %d target wakes, want one", direct)
	}
	for _, node := range c.Nodes {
		if node.EvidenceLine == 57585 {
			t.Error("coincident marker promoted to chain evidence")
		}
	}
	for _, root := range c.RootEvidence {
		if root.Thread.PID == 27313 && (root.LineStart == 57585 || root.LineEnd == 57585) {
			t.Error("coincident marker promoted to a root cause")
		}
	}
	published := 0
	for _, obs := range r.Observations {
		dispatch, event, ok := types.DecodeTraceWakeupFirstDispatch(obs)
		if !ok || event.Wakee.PID != target {
			continue
		}
		published++
		wait, ok := types.DecodeTraceWakeupMeasuredWait(obs)
		if !ok || wait.StartLine != 35953 || wait.StartTs != start || wait.EndTs != wake || wait.SegmentState != string(tracequery.StateSSleep) ||
			event.Line != wakeLine || event.Timestamp != wake || event.Waker.PID != waker ||
			dispatch.Line != 57589 || dispatch.Timestamp != run || dispatch.CPU != 4 {
			t.Fatalf("handoff mismatch: wait=%+v wake=%+v dispatch=%+v", wait, event, dispatch)
		}
	}
	if published != 1 {
		t.Fatalf("expected one published wake and first dispatch, got %d", published)
	}
}
