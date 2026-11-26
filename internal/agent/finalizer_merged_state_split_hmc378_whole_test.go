package agent

import (
	"math"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/analysis/tracefinding"
	"github.com/hanchaoqun/codrax/internal/types"
)

// A ×N merged D row's breakdown on a complete original capture (opt-in;
// skipped without the variable, failing when the file is not the pinned
// original). The capture is one no evaluation case reads: Honeybird,
// device-reboot cold start 5, main thread 10566, the closed bindApplication
// window. The engine splits the thread's D account into one seat per
// blocked_reason cause and merges the nine non-IO seats into one row of
// 18.031 ms. Expected numbers are the standalone raw oracle's (the thread's D
// intervals in the ftrace text, by reported cause, iowait=0): 13.356 with no
// reported caller + 4.167 + 0.185 + 0.095 + 0.085 + 0.071 + 0.051 + 0.013 +
// 0.008 = 18.031 ms of D and no I/O wait. The row's breakdown used to be the
// first member's 13.356 ms; the pin reads the projection row, every
// wait-composition sentence of the first request and the side file's.
func TestHMC378WholeOriginalMergedDStateRowBreakdown(t *testing.T) {
	c := hmc377Capture{"honeybird_reboot5", "CODRAX_HMC377_HONEYBIRD_REBOOT",
		"54405241db707b901057b41a5c94e69a3fc233425fdf7a1f745e43585cf248d4", 124269104, 10566, 162.372184, 163.616645}
	path := hmc377PinnedCapture(t, c)
	ctx := hmc377CaptureFinalizerContext(t, c, path)
	const subject = "ele.crowdsource-10566"
	set := types.CompileTraceCausalProjectionSet(answerDocObservationLedger(ctx))
	rows := 0
	for _, projection := range set.Projections {
		for _, lane := range [][]types.TraceCausalProjectionNode{projection.RankedSeats, projection.OnChainCauses} {
			for _, node := range lane {
				if node.Subject != subject || node.Object != "d_state_or_io_wait" || node.MergedCount != 9 {
					continue
				}
				rows++
				if math.Abs(node.ImpactMS-18.031) > 0.0005 || math.Abs(node.DStateSplitMS-18.031) > 0.0005 || node.IOWaitSplitMS != 0 ||
					node.MergedStateSplitBasis != "" {
					t.Errorf("the ×9 D row must break down as 18.031 ms of D and no I/O wait, plain: value %.3f d_state %.3f io_wait %.3f basis %q",
						node.ImpactMS, node.DStateSplitMS, node.IOWaitSplitMS, node.MergedStateSplitBasis)
				}
			}
		}
	}
	if rows != 2 {
		t.Fatalf("premise: the ×9 D row sits on the rank board and on the chain, found %d", rows)
	}
	messages, _ := hmc377CaptureFirstRequest(t, ctx)
	var request strings.Builder
	for _, message := range messages {
		request.WriteString(message.Content)
		request.WriteString("\n")
	}
	text := request.String()
	const zh = "等待组成：D 状态（未标记为 IO 等待） 18.031 ms，I/O 等待 0.000 ms；不是可直接消除的承诺"
	const en = "wait composition: D-state without an IO-wait mark 18.031 ms, I/O wait 0.000 ms; not a promise of directly eliminable time"
	for _, want := range []string{zh, en} {
		if !strings.Contains(text, want) {
			t.Errorf("the first request must state the merged row's composition %q:\n%s", want, traceSplitLines(text))
		}
	}
	for _, seed := range []string{"13.356 ms，I/O 等待", "13.356 ms, I/O wait"} {
		if strings.Contains(text, seed) {
			t.Errorf("the first request still states the first member's split (%q):\n%s", seed, traceSplitLines(text))
		}
	}
	contract := ctx.Mutable.TraceFindingContract()
	if contract == nil || !contract.RootCauseReportEnabled {
		t.Fatalf("no root-cause roster: %+v", contract)
	}
	in := &types.TraceRootCauseReportV2{SchemaVersion: types.TraceRootCauseReportSchemaVersion}
	for _, candidate := range tracefinding.SelectableRootCauseCandidates(contract) {
		in.RootCauses = append(in.RootCauses, &types.TraceRootCauseItemV2{CandidateID: candidate.Decision.CandidateID})
	}
	report, err := tracefinding.BindRootCauseReportSelection(in, contract)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range report.RootCauses {
		evidence := strings.Join(item.Evidence, " ")
		if strings.Contains(evidence, "13.356 ms，I/O 等待") {
			t.Errorf("the side file still states the first member's split: %s", evidence)
		}
		found = found || strings.Contains(evidence, subject) && strings.Contains(evidence, zh)
	}
	if !found {
		t.Errorf("the side file must state the merged row's composition %q", zh)
	}
}
