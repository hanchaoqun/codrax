package tracequery

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/types"
)

// The typed form of a per-marker blocked-reason caveat is the producer's own
// statement of what its text is made of. Its Text must be, byte for byte, the
// caveat the engine publishes (written before the form existed as
// "blocked_reason_integrity_degraded=true; " + reason() + tail), so nothing a
// reader, a stored result or the explorer sees can move with it.
func TestBlockedReasonCaveatFormTextIsThePublishedCaveat(t *testing.T) {
	legacy := func(f blockedReasonIntegrityFailure) string {
		if f.PIDCandidateSetTruncated {
			return "blocked_reason_integrity_degraded=true; " + f.reason() + "; blocked_reason_pid_candidate_set_truncated=true affected_pid_scope=all; canonical PID candidate inventory exceeded its deterministic bound, so D/IO/caller interval refinement fails closed while base scheduler states remain available"
		}
		return "blocked_reason_integrity_degraded=true; " + f.reason() + "; only the affected blocked-reason field projection was withdrawn"
	}
	for name, f := range map[string]blockedReasonIntegrityFailure{
		"field withdrawn, source":  {Line: 7, LocalLine: 7, Ts: 1.25, CPU: 3, PIDs: []int{562}, Fields: []string{"delay_invalid"}, SourcePath: "/trace/a.systrace"},
		"bundle source-local line": {Line: 1007, LocalLine: 7, Ts: 1.25, CPU: 3, PIDs: []int{562}, Fields: []string{"delay_invalid", "iowait_invalid"}, SourcePath: "/trace/b.systrace"},
		"no source":                {Line: 9, Ts: 2.5, CPU: -1, PIDs: []int{562}, Fields: []string{"caller_duplicate"}},
		"candidate set truncated":  {Line: 11, LocalLine: 11, Ts: 3.125, CPU: 0, PIDCandidateSetTruncated: true, AffectsAllPIDs: true, Fields: []string{"pid_invalid"}, SourcePath: "/trace/a.systrace"},
	} {
		form := f.caveatForm()
		if form.Text != legacy(f) {
			t.Errorf("%s: form text\n%q\nis not the published caveat\n%q", name, form.Text, legacy(f))
		}
		if form.Text != form.Lead+form.MarkerText+form.Source+form.Locus+form.Tail {
			t.Errorf("%s: declared spans do not compose the text: %+v", name, form)
		}
		wantKind := types.TraceIntegrityCaveatBlockedReasonFieldWithdrawn
		if f.PIDCandidateSetTruncated {
			wantKind = types.TraceIntegrityCaveatBlockedReasonCandidateSetTruncated
		}
		if form.Group != (types.TraceIntegrityCaveatGroup{Kind: wantKind, InvalidFields: strings.Join(f.Fields, ","), SourcePath: f.SourcePath}) ||
			form.Marker != (types.TraceIntegrityCaveatMarker{Ts: f.Ts, CPU: f.CPU, Line: f.Line, LocalLine: f.LocalLine}) {
			t.Errorf("%s: typed key or marker is not the failure's own: %+v", name, form)
		}
		if (f.SourcePath != "") != (form.Source != "") || form.Source != "" && form.Source != " source="+f.SourcePath {
			t.Errorf("%s: source clause %q", name, form.Source)
		}
		if wantLocus := f.SourcePath != "" && f.LocalLine > 0 && f.LocalLine != f.Line; (form.Locus != "") != wantLocus {
			t.Errorf("%s: locus %q (want one: %t)", name, form.Locus, wantLocus)
		}
	}
}

func writeBlockedReasonFormsCapture(t *testing.T, extra ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "blocked-forms.systrace")
	content := strings.Join(append([]string{
		"idle-0 (0) [004] .... 0.999000: sched_switch: prev_comm=idle prev_pid=0 prev_prio=120 prev_state=R ==> next_comm=worker next_pid=562 next_prio=120",
		"worker-562 (562) [004] .... 1.000001: tracing_mark_write: B|562|work",
		"worker-20 (20) [004] .... 1.000002: sched_blocked_reason: pid=562 iowait=1 caller=f2fs_wait_on_block delay=-1",
		"worker-21 (21) [002] .... 1.000003: sched_blocked_reason: pid=562 iowait=0 caller=f2fs_wait_on_block delay=-1",
		"worker-22 (22) [001] .... 1.000004: sched_blocked_reason: pid=562 iowait=1 caller=f2fs_wait_on_block delay=-1",
		"worker-23 (23) [003] .... 1.000005: sched_blocked_reason: pid=562 iowait=9 caller=f2fs_wait_on_block delay=7",
		"worker-562 (562) [004] .... 1.000010: tracing_mark_write: E|562",
	}, extra...), "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Through the public engine entries (the four result assembly sites that
// publish blocked-reason caveats): every per-marker caveat a result
// publishes has its typed form on the result, in the order published; a
// retained failure the query does not publish (here a marker outside the
// window) has none; the forms of one malformed field and capture share one
// group key; and the form never reaches the serialized result (the stored
// result and the tool output stay as they are).
func TestEngineResultsCarryTheTypedFormOfEveryBlockedReasonCaveatTheyPublishAndNoOther(t *testing.T) {
	path := writeBlockedReasonFormsCapture(t,
		"worker-24 (24) [003] .... 5.000000: sched_blocked_reason: pid=562 iowait=1 caller=f2fs_wait_on_block delay=-1")
	q := Query{View: "event_search", PID: 562, TimeStart: 0.99, TimeEnd: 1.0001, Limit: 8}
	streamed, err := StreamEventSearch(context.Background(), path, q)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.blockedReasonIntegrityFailures) != 5 {
		t.Fatalf("fixture must retain five failures, got %d", len(idx.blockedReasonIntegrityFailures))
	}
	ran := Run(idx, Query{View: "thread_timeline", PID: 562, TimeStart: 0.99, TimeEnd: 1.0001, Limit: 8})
	sweep, err := StreamWindowSweep(context.Background(), path, Query{View: ViewWindowSweep, PID: 562, TimeStart: 0.99, TimeStartSet: true, TimeEnd: 1.0001, TimeEndSet: true, BucketMs: 50})
	if err != nil {
		t.Fatal(err)
	}
	cluster, err := StreamStateCluster(context.Background(), path, Query{PID: 562, TimeStart: 0.99, TimeEnd: 1.0001, Limit: 8}, 8)
	if err != nil {
		t.Fatal(err)
	}
	// The window sweep's scan index retains no blocked-reason failure, so it
	// publishes no per-marker caveat and carries no form; the other three
	// sites publish the four of the window.
	for lane, tc := range map[string]struct {
		res  Result
		want int
	}{"stream event_search": {streamed, 4}, "indexed thread_timeline": {ran, 4}, "stream window sweep": {sweep, 0}, "stream state cluster": {cluster, 4}} {
		res := tc.res
		var published []string
		groups := map[types.TraceIntegrityCaveatGroup]int{}
		for _, caveat := range res.Caveats {
			if strings.HasPrefix(caveat, blockedReasonCaveatLeadPrefix) {
				published = append(published, caveat)
			}
		}
		if len(published) != tc.want || len(res.IntegrityCaveatForms) != tc.want {
			t.Fatalf("%s: want %d published per-marker caveats and as many forms, got %d and %d: %v", lane, tc.want, len(published), len(res.IntegrityCaveatForms), res.Caveats)
		}
		if tc.want == 0 {
			continue
		}
		for i, form := range res.IntegrityCaveatForms {
			if form.Text != published[i] {
				t.Fatalf("%s: form %d is not the published caveat in its place:\n%q\n%q", lane, i, form.Text, published[i])
			}
			groups[form.Group]++
		}
		if len(groups) != 2 {
			t.Fatalf("%s: want two typed groups (delay, iowait), got %v", lane, groups)
		}
		for group, n := range groups {
			if group.InvalidFields == "delay_invalid" && n != 3 || group.InvalidFields == "iowait_invalid" && n != 1 || filepath.Base(group.SourcePath) != filepath.Base(path) {
				t.Errorf("%s: group %+v holds %d caveats", lane, group, n)
			}
		}
		wire, err := json.Marshal(res)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(wire), "IntegrityCaveatForm") || strings.Contains(string(wire), "MarkerText") {
			t.Fatalf("%s: typed caveat forms leaked into the serialized result", lane)
		}
	}
}

// The forms a result carries are a function of the caveats it publishes: a
// windowed index retains only the failures near its window, a full index
// retains every failure of the capture, and for the same query both publish
// the same caveats and so carry the same forms.
func TestEqualPublishedCaveatsFromAFullAndAWindowedIndexGiveEqualForms(t *testing.T) {
	path := writeBlockedReasonFormsCapture(t,
		"worker-24 (24) [003] .... 5.000000: sched_blocked_reason: pid=562 iowait=1 caller=f2fs_wait_on_block delay=-1",
		"worker-25 (25) [003] .... 6.000000: sched_blocked_reason: pid=562 iowait=7 caller=f2fs_wait_on_block delay=2")
	full, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	windowed, err := BuildIndexWithOptions(context.Background(), path, BuildOptions{AllowWindowedParse: true, TimeStart: 0.99, TimeStartSet: true, TimeEnd: 1.0001, TimeEndSet: true})
	if err != nil {
		t.Fatal(err)
	}
	if !windowed.Windowed || len(windowed.blockedReasonIntegrityFailures) >= len(full.blockedReasonIntegrityFailures) {
		t.Fatalf("fixture must retain fewer failures in the windowed index: windowed=%t %d vs full %d", windowed.Windowed, len(windowed.blockedReasonIntegrityFailures), len(full.blockedReasonIntegrityFailures))
	}
	for _, view := range []string{"thread_timeline", "event_search"} {
		q := Query{View: view, PID: 562, TimeStart: 0.99, TimeEnd: 1.0001, Limit: 8}
		a, b := Run(full, q), Run(windowed, q)
		var pa, pb []string
		for _, caveat := range a.Caveats {
			if strings.HasPrefix(caveat, blockedReasonCaveatLeadPrefix) {
				pa = append(pa, caveat)
			}
		}
		for _, caveat := range b.Caveats {
			if strings.HasPrefix(caveat, blockedReasonCaveatLeadPrefix) {
				pb = append(pb, caveat)
			}
		}
		if len(pa) != 4 || !reflect.DeepEqual(pa, pb) {
			t.Fatalf("%s: the two indexes must publish the same four caveats:\n%q\n%q", view, pa, pb)
		}
		if len(a.IntegrityCaveatForms) != 4 || !reflect.DeepEqual(a.IntegrityCaveatForms, b.IntegrityCaveatForms) {
			t.Fatalf("%s: equal published caveats carry different forms:\n%+v\n%+v", view, a.IntegrityCaveatForms, b.IntegrityCaveatForms)
		}
	}
}

// A caveat list that holds no per-marker caveat costs nothing: no form is
// minted and nothing is allocated, however many failures the index retains.
func TestBlockedReasonCaveatFormsOfAListWithoutAPerMarkerCaveatAllocateNothing(t *testing.T) {
	path := writeBlockedReasonFormsCapture(t)
	idx, err := BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.blockedReasonIntegrityFailures) == 0 {
		t.Fatal("fixture retains no failure")
	}
	published := []string{"mode=stream_state_cluster", "blocked_reason_integrity_degraded=true; blocked_reason_integrity_audit_truncated=true; no additional D/IO withdrawal is required"}
	if forms := blockedReasonIntegrityCaveatFormsPublished(idx, published); forms != nil {
		t.Fatalf("forms for a list without a per-marker caveat: %+v", forms)
	}
	if allocs := testing.AllocsPerRun(20, func() { _ = blockedReasonIntegrityCaveatFormsPublished(idx, published) }); allocs != 0 {
		t.Fatalf("a list without a per-marker caveat allocated %.1f times", allocs)
	}
	// An index without a retained failure mints nothing either, even for a
	// list that holds a per-marker caveat's text.
	one := idx.blockedReasonIntegrityFailures[0].caveatForm().Text
	empty := &Index{}
	if allocs := testing.AllocsPerRun(20, func() { _ = blockedReasonIntegrityCaveatFormsPublished(empty, []string{one}) }); allocs != 0 {
		t.Fatalf("an index without failures allocated %.1f times", allocs)
	}
	// A list that repeats one caveat carries its form once.
	if forms := blockedReasonIntegrityCaveatFormsPublished(idx, []string{one, "x", one}); len(forms) != 1 || forms[0].Text != one {
		t.Fatalf("a repeated caveat: %+v", forms)
	}
}
