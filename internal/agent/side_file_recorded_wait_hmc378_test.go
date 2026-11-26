package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/analysis/tracefinding"
	"github.com/hanchaoqun/codrax/internal/types"
)

// hmc378SideFileCapture mirrors internal/tool's hmc378RecordedWaitCapture
// (intentional cross-package double-write): main-100 records the marker over
// [10.010, 10.250), sleeps at 10.012 and is woken at 10.2005; relay-200 of the
// same process records the same marker over [10.011, 10.2003), is woken by
// HeapTaskDaemon-150 at 10.200 and wakes main.
func hmc378SideFileCapture(t *testing.T, marker string) string {
	t.Helper()
	var c hmc377R12Trace
	c.run(10.000000, "main", 100, 100, 1)
	c.run(10.000200, "relay", 200, 100, 2)
	c.run(10.000100, "HeapTaskDaemon", 150, 100, 3)
	c.span(10.005000, 10.199900, "HeapTaskDaemon", 150, 100, 3, "Background concurrent copying GC")
	c.span(10.010000, 10.250000, "main", 100, 100, 1, marker)
	c.span(10.011000, 10.200300, "relay", 200, 100, 2, marker)
	c.sleep(10.011500, "relay", 200, 100, 2)
	c.sleep(10.012000, "main", 100, 100, 1)
	c.add(10.200000, "HeapTaskDaemon", 150, 100, 3, "sched_wakeup: comm=relay pid=200 prio=120 target_cpu=002")
	c.sleep(10.200050, "HeapTaskDaemon", 150, 100, 3)
	c.run(10.200100, "relay", 200, 100, 2)
	c.add(10.200500, "relay", 200, 100, 2, "sched_wakeup: comm=main pid=100 prio=120 target_cpu=001")
	c.sleep(10.201000, "relay", 200, 100, 2)
	c.run(10.200600, "main", 100, 100, 1)
	c.sleep(10.300000, "main", 100, 100, 1)
	path := filepath.Join(t.TempDir(), "hmc378_side_file.ftrace")
	if err := os.WriteFile(path, []byte(c.text()), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// hmc378SideFile selects every selectable candidate of the capture's contract,
// the way the side file is bound, and returns the bound report.
func hmc378SideFile(t *testing.T, marker string) *types.TraceRootCauseReportV2 {
	t.Helper()
	ctx := hmc377CaptureFinalizerContext(t, hmc377Capture{name: "hmc378 side file", tid: 100, start: 10.000, end: 10.310}, hmc378SideFileCapture(t, marker))
	if err := prepareTraceFindingContract(ctx); err != nil {
		t.Fatal(err)
	}
	contract := ctx.Mutable.TraceFindingContract()
	if contract == nil || !contract.RootCauseReportEnabled {
		t.Fatalf("no root-cause report contract: %+v", contract)
	}
	in := &types.TraceRootCauseReportV2{SchemaVersion: types.TraceRootCauseReportSchemaVersion}
	for _, c := range tracefinding.SelectableRootCauseCandidates(contract) {
		in.RootCauses = append(in.RootCauses, &types.TraceRootCauseItemV2{CandidateID: c.Decision.CandidateID})
	}
	report, err := tracefinding.BindRootCauseReportSelection(in, contract)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// The side file words a seat whose marker records a wait as a recorded wait:
// the thread is parked in the marker until other work ends, so the sentence
// must not call that time deterministic work. The typed category, the value
// and every other sentence are the ones a marker of executed work gets.
func TestHMC378SideFileWordsARecordedWaitAsAWait(t *testing.T) {
	const (
		chain    = "；唤醒链：HeapTaskDaemon-150 → relay-200 → main-100"
		unproven = "；语义完成机理未证（仅披露，等待内份/相交份仍按凭证规则计价）"
	)
	for _, c := range []struct {
		label, marker, noun, other string
	}{
		{"a recorded wait", "GC: Wait For Completion Alloc", "已记录的等待", "确定性语义工作"},
		{"executed work", "SuspendAllForGC", "确定性语义工作", "已记录的等待"},
	} {
		t.Run(c.label, func(t *testing.T) {
			report := hmc378SideFile(t, c.marker)
			var own, relay *types.TraceRootCauseItemV2
			for _, item := range report.RootCauses {
				if item.Category != types.TraceRootCauseGCLongPause || item.ImpactSeconds == nil {
					continue
				}
				switch {
				case item.ThreadName == "main-100" && *item.ImpactSeconds > 0.188 && *item.ImpactSeconds < 0.189:
					own = item
				case item.ThreadName == "relay-200":
					relay = item
				}
			}
			if own == nil || relay == nil {
				t.Fatalf("the marker's two seats keep their typed category and value: %+v", report.RootCauses)
			}
			if relay.ImpactSeconds == nil || *relay.ImpactSeconds < 0.1882 || *relay.ImpactSeconds > 0.1884 || relay.Summary != "GC耗时长" || own.Summary != "GC耗时长" {
				t.Fatalf("typed value or summary moved: own=%+v relay=%+v", own, relay)
			}
			mechanism := "机理与边界：状态=s_sleep；" + c.noun + " " + c.marker + "（gc_pause）；修向=内存"
			wantRelay := []string{
				"链路关系：位于目标 main-100 唤醒依赖链第 1 级（分支 1）；凭证=交集证明：该" + c.noun + "与目标唤醒链的 typed 区间精确相交，相交份计入" + chain,
				mechanism + unproven,
			}
			if len(relay.Evidence) != 4 || relay.Evidence[1] != wantRelay[0] || relay.Evidence[2] != wantRelay[1] {
				t.Errorf("relay seat:\n got %q\nwant %q", relay.Evidence, wantRelay)
			}
			if len(own.Evidence) != 4 || own.Evidence[2] != mechanism {
				t.Errorf("own seat:\n got %q\nwant %q", own.Evidence, mechanism)
			}
			for _, item := range report.RootCauses {
				if joined := strings.Join(item.Evidence, "\n"); strings.Contains(joined, c.other) {
					t.Errorf("%s-%s: the side file must not say %q here:\n%s", item.ThreadName, item.Category, c.other, joined)
				}
			}
		})
	}
}
