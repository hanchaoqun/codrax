package tool

import (
	"regexp"
	"sort"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

// The typed slots of the launch_instances text (TraceLaunchInstancesText,
// TraceLaunchInstancesToolText): each slot carries one typed public word of
// one vocabulary field (tracequery.LaunchPublicWordFields). The publication
// pins read every rendered launch surface the model reads — the explorer's
// tool result and the answer-stage section — through
// TraceLaunchInstancesTextProblems, on the fixtures and on the corpus.
var launchTextTypedSlots = []struct {
	field string
	re    *regexp.Regexp
}{
	{"kind", regexp.MustCompile(`；类型=([a-z_]+)；`)},
	{"listed_by", regexp.MustCompile(`列出依据=([a-z_]+)`)},
	{"window_relation", regexp.MustCompile(`窗口关系=([a-z_]+)`)},
	{"completion", regexp.MustCompile(`；completion=([a-z_]+)；`)},
	{"reported_type_basis", regexp.MustCompile(`；reported_type_basis=([a-z_]+)`)},
	{"vendor_cold_app_start", regexp.MustCompile(`；vendor_cold_app_start=([a-z_]+)`)},
	{"process_phases_at", regexp.MustCompile(`；process_phases_at=([a-z_]+)`)},
	{"start_kind", regexp.MustCompile(`：start_kind=([a-z_]+)（`)},
	{"end_kind", regexp.MustCompile(`；end_kind=([a-z_]+) end=`)},
	{"namespace_basis", regexp.MustCompile(`namespace_pid=(?:[0-9]+|未发布)（([a-z_]+)）`)},
	{"visibility", regexp.MustCompile(`（visibility=([a-z_]+)）`)},
	{"owner_issue", regexp.MustCompile(` owner_issue="([a-z_]+)"`)},
	{"derived_phase", regexp.MustCompile(`(?:派生阶段|进程区间) ([a-z_]+)：status=`)},
	{"derived_status", regexp.MustCompile(`(?:派生阶段|进程区间) [a-z_]+：status=([a-z_]+)`)},
	{"endpoint_status", regexp.MustCompile(`端点 [a-z_]+：([a-z_]+)；依据=`)},
	{"endpoint_order", regexp.MustCompile(`；顺序=([a-z_]+)`)},
	{"relation", regexp.MustCompile(`- 关系 ([a-z_]+)（exact=`)},
	{"gap_attribution", regexp.MustCompile(`记录间隔（([a-z_]+)）：`)},
}

// TraceLaunchInstancesTextProblems lists what one rendered launch text must
// not carry: a typed word outside its field's vocabulary (the vendor field
// also takes the record completions it relays) and any internal identifier
// (tracequery.LaunchInstancesInternalNameProblems).
func TraceLaunchInstancesTextProblems(text string) []string {
	values := map[string]map[string]bool{}
	for _, f := range tracequery.LaunchPublicWordFields() {
		values[f.Field] = map[string]bool{}
		for _, v := range f.Values {
			values[f.Field][v] = true
		}
	}
	var out []string
	for _, slot := range launchTextTypedSlots {
		for _, m := range slot.re.FindAllStringSubmatch(text, -1) {
			v := m[1]
			if values[slot.field][v] || slot.field == "vendor_cold_app_start" && values["completion"][v] {
				continue
			}
			out = append(out, slot.field+"="+v)
		}
	}
	out = append(out, tracequery.LaunchInstancesInternalNameProblems(text)...)
	sort.Strings(out)
	return out
}
