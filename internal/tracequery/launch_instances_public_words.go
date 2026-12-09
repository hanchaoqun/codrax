package tracequery

import (
	"regexp"
	"strings"
)

// launch_instances_public_words.go — the closed public vocabulary of the
// launch_instances view (R-391-5 Q1) and the internal identifiers that never
// reach a published view or its text (p1e §11 slice 6). The publication pins
// read both: every typed word a view publishes is a value of its field here,
// and every value here is defined in the teaching part that names its field.

// LaunchPublicWordField is one typed field of the published view: Values are
// the words it may carry, Part is the teaching part that defines them, and
// Defined lists the values defined there as "<value> = ..." (the others are
// listed by name in that part).
type LaunchPublicWordField struct {
	Field   string
	Part    string
	Values  []string
	Defined []string
}

var launchCompletionWords = []string{launchCompletionClosed, "open", launchCompletionBeginBeforeCapture, launchCompletionEndOnlyInCapture,
	launchCompletionOpenAtLifecycle, launchCompletionPairingReset, launchCompletionAmbiguous, launchCompletionInstant}

var launchWindowWords = []string{launchWindowInside, launchWindowBeginsBefore, launchWindowEndsAfter, launchWindowSpans, launchWindowOutside,
	launchWindowEndOnly, launchWindowBeginsBeforeEndUnknown, launchWindowEndsAfterBeginUnknown}

// LaunchPublicWordFields is the view's typed vocabulary, field by field.
func LaunchPublicWordFields() []LaunchPublicWordField {
	kinds := []string{string(launchProtocolNativeAbility), string(launchProtocolNativeExtension), string(launchProtocolContainerProcess),
		string(launchProtocolContainerApp), string(launchProtocolSystemLaunch), string(launchProtocolDesktopScene)}
	typeBasis := []string{"relayed_from_completion_record", "no_completion_record", "completion_record_not_bindable_launch_not_unique", "conflicting_completion_records_not_relayed"}
	vendor := []string{"absent", "not_bindable_launch_not_unique", "ambiguous_multiple_records"}
	derived := []string{launchStatusWitnessed, "begin_not_witnessed", "end_not_witnessed", launchStatusNotWitnessed, "belongs_to_first_launch_of_generation"}
	endpoint := []string{launchStatusWitnessed, launchStatusCandidate, launchStatusAmbiguous, launchStatusNotWitnessed}
	return []LaunchPublicWordField{
		{Field: "completion", Part: LaunchInstancesCompletionTeaching, Values: launchCompletionWords, Defined: launchCompletionWords},
		{Field: "kind", Part: launchTeachingInstance, Values: kinds, Defined: kinds},
		{Field: "listed_by", Part: launchTeachingInstance, Values: []string{"target_process", "exact_relation"}, Defined: []string{"target_process", "exact_relation"}},
		{Field: "reported_type_basis", Part: launchTeachingInstance, Values: typeBasis, Defined: typeBasis},
		{Field: "vendor_cold_app_start", Part: launchTeachingInstance, Values: vendor, Defined: vendor},
		{Field: "process_phases_at", Part: launchTeachingInstance, Values: []string{"own", "first_launch_of_generation"}, Defined: []string{"own", "first_launch_of_generation"}},
		{Field: "start_kind", Part: launchTeachingInstance, Values: []string{launchStartCreatedInCapture, launchStartPoolSpecialized, launchStartExistedBefore, launchStartUnknown},
			Defined: []string{launchStartCreatedInCapture, launchStartPoolSpecialized, launchStartExistedBefore, launchStartUnknown}},
		{Field: "end_kind", Part: launchTeachingInstance, Values: []string{launchEndDiedInCapture, launchEndAliveAtCaptureEnd, launchEndUnknown},
			Defined: []string{launchEndDiedInCapture, launchEndAliveAtCaptureEnd}},
		{Field: "namespace_basis", Part: launchTeachingInstance, Values: []string{launchNamespaceSame, launchNamespaceUnique, launchNamespaceAmbiguous, launchNamespaceNoEmission},
			Defined: []string{launchNamespaceSame, launchNamespaceUnique, launchNamespaceAmbiguous, launchNamespaceNoEmission}},
		{Field: "visibility", Part: launchTeachingInstance, Values: []string{launchVisibilityTypedCommentOnly}, Defined: []string{launchVisibilityTypedCommentOnly}},
		{Field: "owner_issue", Part: launchTeachingInstance, Values: []string{"null_reference", "invalid_reference"}, Defined: []string{"null_reference", "invalid_reference"}},
		{Field: "derived_status", Part: launchTeachingDerived, Values: append(append([]string(nil), derived...), "end_precedes_begin"), Defined: derived},
		{Field: "derived_phase", Part: launchTeachingDerived, Values: []string{"process_create", "app_ability_load", "business_init", "page_load", "page_refresh", launchIntervalForkToSpecialization}},
		{Field: "endpoint_status", Part: launchTeachingEndpoints, Values: endpoint, Defined: endpoint},
		{Field: "endpoint_order", Part: launchTeachingEndpoints, Values: []string{launchOrderBeforeAnchor, launchOrderFirstAfterAnchor, launchOrderAfterFirstReport, launchOrderAfterAnchor}},
		{Field: "relation", Part: launchTeachingEndpoints, Values: []string{launchRelationSameGeneration, launchRelationSelfReported, launchRelationExactPackage, launchRelationTimeOverlap}},
		{Field: "window_relation", Part: launchTeachingWindow, Values: launchWindowWords},
		{Field: "gap_attribution", Part: launchTeachingLimits, Values: []string{"unattributed"}},
	}
}

// launchInternalWordPattern matches a process-scope identity basis used as a
// value (a caveat's "key=" is the shared caveat vocabulary of every view).
var launchInternalWordPattern = regexp.MustCompile(`(^|[^a-z0-9_])(` + regexp.QuoteMeta(processScopeBasisHostTGID) + `_slice_only|` +
	regexp.QuoteMeta(processScopeBasisNamespacePID) + `|` + regexp.QuoteMeta(processScopeBasisNamespaceAmbiguous) + `|` +
	regexp.QuoteMeta(processScopeBasisHostTGID) + `)([^a-z0-9_=]|$)`)

// LaunchInstancesInternalNameProblems lists the internal identifiers a
// published launch text carries: protocol table row ids, the table's name and
// version, the internal completion value and process-scope identity bases.
func LaunchInstancesInternalNameProblems(text string) []string {
	var out []string
	for _, tok := range launchTokenTableV1 {
		if strings.Contains(text, string(tok.ID)) {
			out = append(out, "row id "+string(tok.ID))
		}
	}
	for _, s := range []string{launchTokenTableVersion, "launch_tokens", "token_table", launchCompletionOpenAtCaptureEnd} {
		if strings.Contains(text, s) {
			out = append(out, "internal name "+s)
		}
	}
	for _, m := range launchInternalWordPattern.FindAllStringSubmatch(text, -1) {
		out = append(out, "identity basis "+m[2])
	}
	return out
}
