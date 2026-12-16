package tool

import (
	"regexp"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

var traceFramePairCaptureLine = regexp.MustCompile(`(?mi)^(目标|基线|target|baseline) Trace(?: (裁片|clip))?[：:]\s*([^\r\n]+)\r?$`)

// The explicit two-frame input names each physical capture on a separate
// line. A named clip takes precedence over the descriptive original filename.
// The seconds below are derived from the user-authored nanosecond intervals.
func bindInputTraceFramePair(raw, repoRoot string) (*types.RuntimeArtifactScopeProfile, types.TraceFramePair) {
	pair, ok := types.ParseTraceFramePair(raw)
	if !ok || !pair.Current.HasWindow() || !pair.Baseline.HasWindow() {
		return nil, pair
	}
	sides, ok := traceFrameCaptureSides(raw)
	if !ok {
		return nil, pair
	}
	for i, anchor := range [2]types.TraceFrameAnchor{pair.Baseline, pair.Current} {
		start, end := anchor.Seconds()
		sides[i].TimeStart, sides[i].TimeEnd = &start, &end
	}
	comparison := &types.RuntimeArtifactComparisonScope{Baseline: sides[0], Current: sides[1]}
	if !comparison.Valid() || types.RuntimeArtifactComparisonPathEqual(sides[0].Path, sides[1].Path, repoRoot) {
		return nil, pair
	}
	return &types.RuntimeArtifactScopeProfile{RequestedScope: types.RuntimeArtifactScopeExplicitWindow, Comparison: comparison, Confidence: 1}, pair
}

func traceFrameCaptureSides(raw string) ([2]types.RuntimeArtifactComparisonSide, bool) {
	var captures, clips [2][]types.RuntimeArtifactComparisonSide
	for _, line := range traceFramePairCaptureLine.FindAllStringSubmatch(raw, -1) {
		i := 1
		if line[1] == "基线" || strings.EqualFold(line[1], "baseline") {
			i = 0
		}
		side := types.RuntimeArtifactComparisonSide{Path: strings.TrimSpace(line[3]), RuntimeArtifactTimeWindow: types.RuntimeArtifactTimeWindow{SourceQuote: strings.TrimSpace(line[0])}}
		if line[2] == "" {
			captures[i] = append(captures[i], side)
		} else {
			clips[i] = append(clips[i], side)
		}
	}
	var sides [2]types.RuntimeArtifactComparisonSide
	for i := range sides {
		selected := captures[i]
		if len(clips[i]) != 0 {
			selected = clips[i]
		}
		if len(selected) != 1 {
			return sides, false
		}
		sides[i] = selected[0]
	}
	return sides, true
}

// Both frame TIDs are already bound to separate input captures. For the exact
// two-frame roster, use the literal declaration span when the model's shared
// quote does not cover both. The ordinary validator still owns the roster.
func bindTraceFramePairTargetQuote(raw string, pair types.TraceFramePair, profile *emitRuntimeTargetProfileParam, targets []types.RuntimeTarget) *emitRuntimeTargetProfileParam {
	if profile == nil || strings.TrimSpace(profile.Declaration) != string(types.RuntimeTargetDeclarationNamedTarget) || len(targets) != 2 || pair.SourceQuote == "" {
		return profile
	}
	for _, target := range targets {
		if target.Kind != types.RuntimeTargetKindThread || target.Source != "user_explicit" {
			return profile
		}
	}
	a, b := targets[0].PID, targets[1].PID
	if !(a == pair.Current.TID && b == pair.Baseline.TID || a == pair.Baseline.TID && b == pair.Current.TID) {
		return profile
	}
	if sourceQuotePresentInCurrentRequest(raw, profile.SourceQuote) && runtimeTargetIdentityInQuote(targets[0], profile.SourceQuote) && runtimeTargetIdentityInQuote(targets[1], profile.SourceQuote) {
		return profile
	}
	repaired := *profile
	repaired.SourceQuote = pair.SourceQuote
	return &repaired
}

func bindTraceFramePairSubTopics(topics []types.SubTopic, pair types.TraceFramePair) {
	// An analyzer can preserve the literal frame in its question summary while
	// emitting a generic marker family in entities. Use the complete marker
	// token so a neighboring frame ID does not enter the shared node.
	frameToken := func(marker string) *regexp.Regexp {
		return regexp.MustCompile(`(?i)(^|[^\p{Latin}\pN_#])` + regexp.QuoteMeta(marker) + `($|[^\p{Latin}\pN_])`)
	}
	baselineToken, currentToken := frameToken(pair.Baseline.Marker), frameToken(pair.Current.Marker)
	for i, topic := range topics {
		if topic.FramePairRole != "" {
			continue
		}
		baseline, current := baselineToken.MatchString(topic.Summary), currentToken.MatchString(topic.Summary)
		for _, entity := range topic.Entities {
			baseline = baseline || strings.EqualFold(entity, pair.Baseline.Marker)
			current = current || strings.EqualFold(entity, pair.Current.Marker)
		}
		switch {
		case baseline && current:
			topics[i].FramePairRole = "difference"
		case baseline:
			topics[i].FramePairRole = "baseline"
		case current:
			topics[i].FramePairRole = "current"
		}
	}
}
