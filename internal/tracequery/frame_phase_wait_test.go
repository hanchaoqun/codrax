package tracequery

import "testing"

func TestFramePhaseWaitsShortSleeps(t *testing.T) {
	marker := func(pid, a, b int, name string) TraceSpanSummary {
		return TraceSpanSummary{Kind: "sync", Thread: ThreadRef{PID: pid}, SourcePath: "f", StartLine: a, EndLine: b, StartTs: float64(a) / 1e5, EndTs: float64(b) / 1e5, Name: name}
	}
	frame := marker(11, 1, 100, "Choreographer#doFrame 23")
	spans := []TraceSpanSummary{marker(11, 2, 75, "measure"), marker(11, 3, 46, "transact[app.Service:3]"), marker(11, 48, 67, "Lock contention on Cache lock (owner tid: 919)"), marker(22, 49, 66, "transact[unrelated:9]")}
	states := []Interval{{State: StateSSleep, StartTs: .0001, EndTs: .0004, StartLine: 10, EndLine: 40}, {State: StateDSleep, StartTs: .0005, EndTs: .0006, StartLine: 50, EndLine: 60}, {State: StateSSleep, StartTs: .0008, EndTs: .0009, StartLine: 80, EndLine: 90}}
	wakes := map[int]*Event{40: {PID: 17, Ts: .0004, Line: 40}, 60: {PID: 17, Ts: .00059, Line: 60}, 90: {PID: 22, Ts: .0009, Line: 90}}
	rows := framePhaseWaits(spans, frame, 22, states, wakes)
	if len(rows) != 3 || rows[0].Phase != "measure" || rows[0].Object != "app.Service:3" || rows[1].Object != "Cache lock" || rows[1].Waker.PID != 0 || rows[2].Phase != "" || rows[2].Kind != "render_wake" {
		t.Fatal(rows)
	}
	name := "monitor contention with owner updater (55) at fn() waiters=0 blocking from request()"
	bindFrameWakerLocks(rows, []TraceSpanSummary{marker(17, 12, 21, name), marker(17, 25, 43, name), marker(13, 15, 22, name)}, "f")
	if len(rows[0].WakerLocks) != 1 || rows[0].WakerLocks[0].Owner != "updater" {
		t.Fatal(rows)
	}
}
