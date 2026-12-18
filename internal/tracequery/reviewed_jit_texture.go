package tracequery

import (
	"regexp"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

var hwuiBitmapTransfer = regexp.MustCompile("^CPU -> gralloc transfer \\([0-9]+x[0-9]+\\)$")

type reviewedExecutionGroups struct {
	jit, nativeUpload, frameUpload, gc []TraceSpanSummary
	children                           map[int][]foldInterval
	members                            []TraceSpanSummary
}

func artJITExecution(name string) bool {
	method, ok := strings.CutPrefix(name, "JIT compiling ")
	if !ok {
		return false
	}
	method, suffix, ok := strings.Cut(method, " (kind=")
	if !ok || method == "" {
		return false
	}
	kind, dex, ok := strings.Cut(suffix, ") from ")
	return ok && kind != "" && dex != ""
}

func reviewedExecutionMarkers(closed []TraceSpanSummary) reviewedExecutionGroups {
	var groups reviewedExecutionGroups
	var selected []TraceSpanSummary
	for _, marker := range closed {
		name := publicHiTraceMarkerName(marker)
		switch {
		case isMeasuredGCCollection(marker):
			groups.gc = append(groups.gc, marker)
		case artJITExecution(name), name == "JIT::Compiler frontend", name == "JIT::Compiler backend":
			groups.jit = append(groups.jit, marker)
		case hwuiBitmapTransfer.MatchString(name):
			groups.frameUpload = append(groups.frameUpload, marker)
		case nativeAPIWorkFamily(name) == "texture_upload":
			groups.nativeUpload = append(groups.nativeUpload, marker)
		default:
			// The Workbench also has frame-scoped uploadTexture/UploadBitmap
			// witnesses. Use operation boundaries and exclude argument text.
			head := strings.ToLower(name)
			if arguments := strings.IndexAny(head, "([{"); arguments >= 0 {
				head = head[:arguments]
			}
			if !nativeAPIMarkerWord(head, "uploadtexture", false) && !nativeAPIMarkerWord(head, "uploadbitmap", false) {
				continue
			}
			groups.frameUpload = append(groups.frameUpload, marker)
		}
		selected = append(selected, marker)
	}
	if len(selected) > 0 {
		if len(groups.gc) > 0 {
			if owned := platformOperationMembers(closed, groups.gc); len(owned) > 0 {
				retained := func(s TraceSpanSummary) bool { return owned[s.StartLine] }
				groups.gc = slices.DeleteFunc(groups.gc, retained)
				selected = slices.DeleteFunc(selected, retained)
			}
		}
		groups.members = selected
		groups.children = markerChildIntervals(closed, selected)
	}
	return groups
}

// A classified operation owns the time of its own phases. Its elapsed
// account (including any proven wait share) and its CPU intersection already
// exist in the semantic fold and target partition. A different operation
// directly inside it requires the exclusive producer instead. Standalone
// phases and collector cycles have no such elapsed account.
func platformOperationMembers(closed, measured []TraceSpanSummary) map[int]bool {
	owners := make(map[int]platformSpanMembership)
	for _, marker := range measured {
		if entry := semanticPlatformMembership(marker.Name); entry.role == vocabOp &&
			entry.family == marker.SemanticClass && !semanticSpanRecordsWait(marker.Name) {
			owners[marker.StartLine] = entry
		}
	}
	if len(owners) == 0 {
		return nil
	}
	walkMarkerChildren(closed, func(parent, child TraceSpanSummary) {
		owner, tracked := owners[parent.StartLine]
		if !tracked {
			return
		}
		entry := semanticPlatformMembership(child.Name)
		if entry.role != vocabPhase || entry.platform != owner.platform || entry.family != owner.family {
			delete(owners, parent.StartLine)
		}
	})
	owned := make(map[int]bool)
	end := 0
	for _, marker := range closed { // walkMarkerChildren ordered the physical source lines.
		if _, ok := owners[marker.StartLine]; ok {
			end = max(end, marker.EndLine)
		}
		if marker.EndLine <= end && isMeasuredGCCollection(marker) {
			owned[marker.StartLine] = true
		}
	}
	return owned
}

// The scoped exact producer owns these rows. Leave the original span
// inventory available for context and for existing off-thread analysis.
func withoutExecutionSpans(stats WindowStats, claimed []TraceSpanSummary) WindowStats {
	if len(claimed) == 0 {
		return stats
	}
	members := make(map[semanticSpanMemberIdentity]bool, len(claimed))
	for _, marker := range claimed {
		members[semanticSpanMemberIdentityOf(marker)] = true
	}
	remove := func(span TraceSpanSummary) bool { return members[semanticSpanMemberIdentityOf(span)] }
	stats.TraceSpans = slices.DeleteFunc(slices.Clone(stats.TraceSpans), remove)
	stats.traceSpanFullInventory = slices.DeleteFunc(slices.Clone(stats.traceSpanFullInventory), remove)
	return stats
}

func measureReviewedExecution(q Query, target ThreadRef, g reviewedExecutionGroups, cache *chainQueryCache) (items []RootCauseRankItem, claimed []TraceSpanSummary) {
	measure := func(markers []TraceSpanSummary, token string, minimumNS int64) (RootCauseRankItem, []TraceSpanSummary) {
		if len(markers) == 0 {
			return RootCauseRankItem{}, nil
		}
		return measureMarkerStateEvidence(q, target, map[ThreadState][]TraceSpanSummary{StateRunning: markers}, g.children, cache, token, "", minimumNS)
	}
	add := func(item RootCauseRankItem, members []TraceSpanSummary) {
		if len(members) > 0 {
			items = append(items, item)
			claimed = append(claimed, members...)
		}
	}
	minimum := markerStateMinimumNS(q)
	add(measure(g.jit, types.TraceMeasuredJITCompile, minimum))
	add(measure(g.gc, types.TraceGCExecution, minimum))
	native, nativeMembers := measure(g.nativeUpload, types.TraceMeasuredTextureUpload, 1_000_000)
	frame, frameMembers := measure(g.frameUpload, types.TraceMeasuredTextureUpload, minimum)
	switch {
	case len(nativeMembers) > 0 && len(frameMembers) > 0:
		// Each route passed its own threshold. Publish the combined per-call
		// exclusive Running once, so overlapping upload witnesses never add twice.
		add(measure(append(nativeMembers, frameMembers...), types.TraceMeasuredTextureUpload, 1_000_000))
	case len(nativeMembers) > 0:
		add(native, nativeMembers)
	default:
		add(frame, frameMembers)
	}
	return items, claimed
}
