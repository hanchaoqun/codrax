package tracequery

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The publication pins of the launch view's public words (R-391-5 Q1; p1e
// §11 slice 6): every typed value is defined in the teaching part of its
// field, and no published string carries an internal identifier.

// launchPublicWordProblems checks one published view: every typed word is a
// value of its field, and no published string (the machine fields
// protocol_table_version and membership_authority aside, which the text
// never prints) carries an internal identifier.
func launchPublicWordProblems(p LaunchInstancesResult) []string {
	fields := map[string]map[string]bool{}
	for _, f := range LaunchPublicWordFields() {
		fields[f.Field] = map[string]bool{}
		for _, v := range f.Values {
			fields[f.Field][v] = true
		}
	}
	var out []string
	check := func(field, value, where string, optional bool) {
		if value == "" && optional {
			return
		}
		if !fields[field][value] {
			out = append(out, field+"="+value+" at "+where)
		}
	}
	record := func(r LaunchRecordView, where string) {
		check("completion", r.Completion, where, false)
		check("window_relation", r.WindowRelation, where, false)
	}
	derived := func(d LaunchDerivedPhaseView, where string) {
		check("derived_phase", d.Phase, where, false)
		check("derived_status", d.Status, where, false)
		check("window_relation", d.WindowRelation, where, true)
	}
	for _, inst := range p.Instances {
		w := inst.ID
		check("kind", inst.Kind, w, false)
		check("listed_by", inst.ListedBy, w, false)
		check("window_relation", inst.WindowRelation, w, false)
		check("reported_type_basis", inst.ReportedTypeBasis, w, true)
		if !fields["completion"][inst.VendorColdAppStart] {
			check("vendor_cold_app_start", inst.VendorColdAppStart, w, true)
		}
		check("process_phases_at", inst.GenerationPhases, w, true)
		record(inst.Anchor, w)
		for _, r := range append(append([]LaunchRecordView(nil), inst.Phases...), inst.Observations...) {
			record(r, w)
		}
		for _, d := range inst.DerivedPhases {
			derived(d, w)
		}
		for _, g := range inst.Gaps {
			check("gap_attribution", g.Attribution, w, false)
			check("window_relation", g.WindowRelation, w, false)
		}
		for _, ep := range inst.Endpoints {
			check("endpoint_status", ep.Status, w+" "+ep.Kind, false)
			check("endpoint_order", ep.Order, w+" "+ep.Kind, true)
			check("window_relation", ep.WindowRelation, w+" "+ep.Kind, true)
			if ep.Witness != nil {
				record(*ep.Witness, w+" "+ep.Kind)
			}
		}
	}
	for _, g := range p.Generations {
		check("namespace_basis", g.NamespaceBasis, "process", false)
		check("start_kind", g.StartKind, "process", false)
		check("end_kind", g.EndKind, "process", false)
		for _, d := range g.Intervals {
			derived(d, "process interval")
		}
		for _, r := range append(append([]LaunchRecordView(nil), g.Phases...), g.Events...) {
			record(r, "process")
		}
	}
	for _, r := range p.Relations {
		check("relation", r.Relation, r.From, false)
	}
	for _, r := range p.Unattributed {
		record(r, "unattributed")
	}
	for _, c := range p.SourceComments {
		check("window_relation", c.WindowRelation, "source comment", false)
		check("visibility", c.Visibility, "source comment", false)
		check("owner_issue", c.OwnerIssue, "source comment", true)
	}
	// Internal identifiers in every published string.
	raw, err := json.Marshal(p)
	if err != nil {
		return append(out, "marshal: "+err.Error())
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return append(out, "unmarshal: "+err.Error())
	}
	delete(m, "protocol_table_version")
	delete(m, "membership_authority")
	raw, _ = json.Marshal(m)
	out = append(out, LaunchInstancesInternalNameProblems(string(raw))...)
	sort.Strings(out)
	return out
}

// Every value of every typed field is named in the teaching part of its
// field, values listed as defined have exactly one "<value> = " definition
// there, and that part reaches the field legend, which heads the tool result
// and the answer-stage section; the selection row the explorer's surfaces
// carry holds no part of it (U-391-2 ④).
func TestLaunchInstancesTeachingDefinesEveryPublicWord(t *testing.T) {
	for _, f := range LaunchPublicWordFields() {
		if !strings.Contains(LaunchInstancesLegend, f.Part) || !strings.Contains(LaunchInstancesResultTeaching, f.Part) {
			t.Fatalf("field %s: its teaching part is missing from the legend", f.Field)
		}
		if strings.Contains(LaunchInstancesTeaching, f.Part) {
			t.Fatalf("field %s: its teaching part is in the selection row", f.Field)
		}
		for _, v := range f.Values {
			word := regexp.MustCompile(`(^|[^a-z0-9_])` + regexp.QuoteMeta(v) + `([^a-z0-9_]|$)`)
			if !word.MatchString(f.Part) {
				t.Fatalf("field %s: value %s is not named in its teaching part", f.Field, v)
			}
		}
		for _, v := range f.Defined {
			def := regexp.MustCompile(`(^|[^a-z0-9_])` + regexp.QuoteMeta(v) + ` = `)
			if n := len(def.FindAllStringIndex(f.Part, -1)); n != 1 {
				t.Fatalf("field %s: value %s defined %d times in its teaching part", f.Field, v, n)
			}
			if n := len(def.FindAllStringIndex(LaunchInstancesTeaching, -1)); n != 0 {
				t.Fatalf("field %s: value %s defined in the selection row", f.Field, v)
			}
		}
	}
	// The derived end_precedes_begin keeps its one definition (R-391-5 Q1).
	if strings.Count(LaunchInstancesLegend, "end_precedes_begin means") != 1 {
		t.Fatal("derived end_precedes_begin must have one definition")
	}
	// The text prints complete=true|false on every available view; the
	// legend defines complete=false once, in its limits part.
	if strings.Count(LaunchInstancesLegend, "complete=false means some launch protocol rows of the capture could not be admitted or exactly paired") != 1 ||
		strings.Count(launchTeachingLimits, "complete=false means ") != 1 {
		t.Fatal("complete=false must have one definition in the legend's limits part")
	}
	// The default window is stated in the selection row, with the
	// instruction to pass the question's window (critic N1, U-391-2 ④).
	if !strings.Contains(LaunchInstancesTeaching, "Pass the question's window; without time_start/time_end the window is the whole capture.") {
		t.Fatal("the selection row does not state the default window and that the question's window is passed")
	}
	// The teaching itself names no internal identifier.
	for _, s := range []string{LaunchInstancesTeaching, LaunchInstancesLegend, LaunchInstancesResultTeaching} {
		if p := LaunchInstancesInternalNameProblems(s); len(p) > 0 {
			t.Fatalf("internal names in the teaching: %v", p)
		}
	}
}

// The internal-name check finds each kind of internal identifier and lets a
// caveat key through.
func TestLaunchInstancesInternalNameProblemsFindsEveryKind(t *testing.T) {
	for _, text := range []string{"start_kind=pool_specialized（" + string(launchTokSpawnClearEnv) + "）", "basis=no_exact_presentation_record_in_token_table_v1",
		"version " + launchTokenTableVersion, "launching_async_end_not_in_capture:" + launchCompletionOpenAtCaptureEnd, "归属依据=" + processScopeBasisHostTGID + "）",
		"（" + processScopeBasisNamespacePID + "）", "basis " + processScopeBasisNamespaceAmbiguous, processScopeBasisHostTGID + "_slice_only"} {
		if len(LaunchInstancesInternalNameProblems(text)) == 0 {
			t.Fatalf("not found: %s", text)
		}
	}
	for _, text := range []string{"process_scope_namespace_pid_resolved=true; requested_pid=442 host_tgid=7478", "launch_token_rows_without_host_tgid=3",
		"process_scope_namespace_pid_ambiguous=true; foreign_host_tgids=1,2", "AppSpawnExecuteClearEnvHook begin", "no_exact_presentation_record"} {
		if p := LaunchInstancesInternalNameProblems(text); len(p) > 0 {
			t.Fatalf("false finding %v in %s", p, text)
		}
	}
}

// Every fixture view of the public entries passes the word check (launchPublic
// runs it on each); this one adds the vocabulary's own consistency.
func TestLaunchPublicWordFieldsAreDistinctPerField(t *testing.T) {
	for _, f := range LaunchPublicWordFields() {
		seen := map[string]bool{}
		for _, v := range f.Values {
			if seen[v] {
				t.Fatalf("field %s lists %s twice", f.Field, v)
			}
			seen[v] = true
		}
		for _, v := range f.Defined {
			if !seen[v] {
				t.Fatal(fmt.Sprintf("field %s defines %s outside its values", f.Field, v))
			}
		}
	}
}
