package types

import (
	"context"

	"github.com/hanchaoqun/codrax/internal/attachment"
)

// Both the shared table contract and specialized fact handoff use this same
// current-result origin/window check. An observation ID cannot borrow another
// result's valid read receipt, even when that ID is present in the contract.
func runtimeMeasurementQueryDisplayScope(input ObservationLedgerInput, result ToolResult, r ObservationRecord) (*RuntimeArtifactScopeProfile, string, bool) {
	original := runtimeMeasurementOriginalSource(input, result, r.SourceRef)
	requested, qualified := runtimeMeasurementQueryDisplayScopeForSource(input, result, r, original)
	if !qualified {
		return nil, "", false
	}
	return requested, original, true
}

func runtimeMeasurementQueryDisplayScopeForSource(input ObservationLedgerInput, result ToolResult, r ObservationRecord, original string) (*RuntimeArtifactScopeProfile, bool) {
	var requested *RuntimeArtifactScopeProfile
	if input.RequestModel != nil {
		requested = input.RequestModel.RuntimeArtifactScopeProfile
	}
	start, end, known := TraceObservationContinuousQueryWindow(r.SourceRef)
	if r.Predicate == RuntimeResourceMeasurementPredicate && original == "" {
		return nil, false
	}
	requested, qualified := RuntimeArtifactDisplayScopeForOriginal(requested, original, input.RepoRoot)
	_, resourcePoints := runtimeResourceProjectionOriginal(result, r, input.RequestModel)
	if resourcePoints {
		_, resourcePoints = runtimeResourceProjectEvents(r, input.RequestModel, requested)
	}
	if !qualified || !runtimeSamplingMeasurementWithinWindows(r, requested) || !resourcePoints && !runtimeResourceMeasurementWithinWindows(r, requested) {
		return nil, false
	}
	// Event receipts own individual points and are projected row-by-row from a
	// wider lookup envelope; other native query windows must be contained.
	if requested.HasExplicitTimeWindows() && known && !requested.ContainsExplicitTimeWindow(start, end) && r.Predicate != TraceEventSearchInventoryPredicate && !resourcePoints {
		return nil, false
	}
	return requested, true
}

// RuntimeResourceSupplementaryQueryCurrent validates this exact native result,
// not a same-ID contract entry. It grants only supplementary fact display.
func RuntimeResourceSupplementaryQueryCurrent(input ObservationLedgerInput, result ToolResult, r ObservationRecord) bool {
	if !result.Success || result.ToolName != "trace_query" || result.ReusedFromRunMemo || !RuntimeResourceQueryIsSupplementary(r, input.RequestModel) {
		return false
	}
	if _, valid := DecodeRuntimeMeasurementPublication(r); !valid {
		return false
	}
	_, _, valid := runtimeMeasurementQueryDisplayScope(input, result, r)
	return valid
}

// The original input comes from a current private prepared/replay receipt,
// not SourceRef display strings, model parameters or a derived-file basename.
func runtimeMeasurementOriginalSource(input ObservationLedgerInput, result ToolResult, source ObservationSourceRef) string {
	original, _ := runtimeMeasurementOriginalSourceReplay(input, result, source)
	return original
}

// Return the same validated private witness with its original input. Native
// display cannot infer a different replay lane from visible source strings.
func runtimeMeasurementOriginalSourceReplay(input ObservationLedgerInput, result ToolResult, source ObservationSourceRef) (string, TraceQueryWindowReplayRef) {
	consumer := input.runtimeMeasurementPairConsumer
	if consumer == nil {
		return "", TraceQueryWindowReplayRef{}
	}
	ref := result.TraceQueryWindowReplay
	if nav := ref.preparedSource; nav != nil {
		path, _, current := consumer.resolveTracePreparedQuerySource(context.Background(), nav)
		if current && nav.material != nil && path == source.Path {
			return runtimeMeasurementBoundOriginalSource(input, nav.material, nav.material.SourcePath()), ref
		}
		return "", TraceQueryWindowReplayRef{}
	}
	if nav := ref.nativeNavigation; nav != nil {
		path, _, current := consumer.resolveTracePreparedQuerySource(context.Background(), nav)
		if current && path == source.Path {
			if nav.material == nil {
				return runtimeMeasurementNativeOriginal(input, nav.source), ref
			}
			return runtimeMeasurementBoundOriginalSource(input, nav.material, path), ref
		}
		return "", TraceQueryWindowReplayRef{}
	}
	path, _, current := consumer.ResolveTraceQueryWindowReplay(ref)
	if !current {
		ref = result.TraceStatistics.replay
		path, _, current = consumer.ResolveTraceQueryWindowReplay(ref)
	}
	if current && path == source.Path {
		return runtimeMeasurementNativeOriginal(input, ref.source), ref
	}
	return "", TraceQueryWindowReplayRef{}
}

// The caller has validated the physical read and epoch. Restore only the
// unique request spelling that still names this exact file version. Never
// change replay paths or equate aliases during ordinary path comparison.
func runtimeMeasurementNativeOriginal(input ObservationLedgerInput, source TraceQuerySourceReadRef) string {
	if input.RequestModel == nil || input.RequestModel.RuntimeArtifactScopeProfile == nil ||
		input.RequestModel.RuntimeArtifactScopeProfile.Comparison == nil {
		return source.path
	}
	owner := ""
	for _, side := range input.RequestModel.RuntimeArtifactScopeProfile.Comparison.Sides() {
		path, identity, ok := traceSourcePhysicalPath(RuntimeArtifactComparisonLocalPath(side.Path, input.RepoRoot))
		if !ok || !source.identity.SameVersion(identity) {
			continue
		}
		if !RuntimeArtifactComparisonPathEqual(path, source.path, input.RepoRoot) {
			if identity.Strong() {
				return "" // A second hard link is not an independent capture.
			}
			continue
		}
		if owner != "" {
			return ""
		}
		owner = side.Path
	}
	return owner
}

func runtimeMeasurementBoundOriginalSource(input ObservationLedgerInput, material *attachment.TraceMaterial, original string) string {
	if material == nil || input.RequestModel == nil || input.RequestModel.RuntimeArtifactScopeProfile == nil {
		return original
	}
	matched := ""
	for _, side := range input.RequestModel.RuntimeArtifactScopeProfile.Comparison.Sides() {
		if material.MatchesOriginalSource(RuntimeArtifactComparisonLocalPath(side.Path, input.RepoRoot)) {
			if matched != "" {
				return "" // Two requested aliases cannot own one physical input.
			}
			matched = side.Path
		}
	}
	if matched != "" {
		return matched
	}
	return original
}
