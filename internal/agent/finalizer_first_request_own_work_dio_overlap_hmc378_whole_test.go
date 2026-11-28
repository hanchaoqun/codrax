package agent

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// The own-work × D overlap in the first finalizer request on two complete
// original captures no evaluation case reads (opt-in; skipped without the
// variable, failing when the file is not the pinned original). Expected
// figures are the standalone raw oracle's (the D time inside the thread's own
// class verifications in the ftrace text): 3.437 ms on Honeybird device-reboot
// cold start 5 (TID 10566; parts 3.372 + 0.065 ms) and 6.534 ms on Yuanbao
// device-reboot cold start 2 (TID 10500).
//
// The relation roster states one relation for the own-work / D row pair with
// the oracle; the own-work row carries its clause toward the merged D row with
// the oracle, and so does the D row where the request prints it (on the
// Honeybird board the D row is rank 12, past the eight seats the request lists,
// so only the roster and the own-work row carry the pair there); no part is
// stated as a relation.
func TestHMC378WholeOriginalFirstRequestStatesOwnWorkDOverlap(t *testing.T) {
	for _, w := range []struct {
		c        hmc377Capture
		oracle   float64
		parts    []float64
		dPrinted bool
	}{
		{hmc377Capture{"honeybird_reboot5", "CODRAX_HMC377_HONEYBIRD_REBOOT",
			"54405241db707b901057b41a5c94e69a3fc233425fdf7a1f745e43585cf248d4", 124269104, 10566, 162.372184, 163.616645}, 3.437, []float64{3.372, 0.065}, false},
		{hmc377Capture{"yuanbao_reboot2", "CODRAX_HMC377_YUANBAO_REBOOT2",
			"6bdca58a1a7cefd4d33c0d9cc0f9e5b7a7591b15c69644714c31d5f78a466b2c", 78415317, 10500, 158.534971, 159.728532}, 6.534, nil, true},
	} {
		t.Run(w.c.name, func(t *testing.T) {
			path := hmc377PinnedCapture(t, w.c)
			ctx := hmc377CaptureFinalizerContext(t, w.c, path)
			messages, _ := hmc377CaptureFirstRequest(t, ctx)
			var request strings.Builder
			for _, message := range messages {
				request.WriteString(message.Content)
				request.WriteString("\n")
			}
			text := request.String()
			figure := regexp.QuoteMeta(fmt.Sprintf("%.3fms", w.oracle))
			relation := regexp.MustCompile("relation_scope=`cross_direction`; direction_a=`(self_workload|io_dependency)`; direction_b=`(self_workload|io_dependency)`; member_refs=`[^`]+`; physical_relation=`overlap`; addition=`forbidden`; measured_physical_overlap=" + figure + ";")
			if !relation.MatchString(text) {
				t.Errorf("the roster states the own-work / D pair once with the oracle %s:\n%s", figure, traceSplitLines(text))
			}
			own := regexp.MustCompile("kind=`class_verification`[^\n]*physical_overlap_[0-9]+=`" + figure + "@lines:[0-9]+\\.\\.[0-9]+`; peer_fix_direction=`io_dependency`")
			if !own.MatchString(text) {
				t.Errorf("the own-work row lacks its clause toward the D row %s", own)
			}
			back := regexp.MustCompile("kind=`d_state_or_io_wait`[^\n]*physical_overlap_[0-9]+=`" + figure + "@lines:[0-9]+\\.\\.[0-9]+`; peer_fix_direction=`self_workload`")
			if back.MatchString(text) != w.dPrinted {
				t.Errorf("the D row's clause toward the own-work row: printed=%v, want %v (%s)", back.MatchString(text), w.dPrinted, back)
			}
			for _, part := range w.parts {
				if strings.Contains(text, fmt.Sprintf("measured_physical_overlap=%.3fms", part)) {
					t.Errorf("a part (%.3f ms) is stated as a relation", part)
				}
			}
		})
	}
}
