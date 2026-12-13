package tracequery

import (
	"regexp"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

var hwuiBitmapTransfer = regexp.MustCompile("^CPU -> gralloc transfer \\([0-9]+x[0-9]+\\)$")

type reviewedExecutionGroups struct {
	jit, nativeUpload, frameUpload []TraceSpanSummary
	children                       map[int][]foldInterval
	members                        map[semanticSpanMemberIdentity]bool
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
		groups.members = make(map[semanticSpanMemberIdentity]bool, len(selected))
		for _, marker := range selected {
			groups.members[semanticSpanMemberIdentityOf(marker)] = true
		}
		groups.children = markerChildIntervals(closed, selected)
	}
	return groups
}

// The scoped exact producer owns these rows. Leave the original span
// inventory available for context and for existing off-thread analysis.
func (g reviewedExecutionGroups) withoutLegacySpans(stats WindowStats) WindowStats {
	if len(g.members) == 0 {
		return stats
	}
	remove := func(span TraceSpanSummary) bool { return g.members[semanticSpanMemberIdentityOf(span)] }
	stats.TraceSpans = slices.DeleteFunc(slices.Clone(stats.TraceSpans), remove)
	stats.traceSpanFullInventory = slices.DeleteFunc(slices.Clone(stats.traceSpanFullInventory), remove)
	return stats
}

func measureReviewedExecution(q Query, target ThreadRef, g reviewedExecutionGroups, cache *chainQueryCache) []RootCauseRankItem {
	var items []RootCauseRankItem
	if item, ok := measureMarkerRunning(q, target, g.jit, g.children, cache, types.TraceMeasuredJITCompile, ""); ok {
		items = append(items, item)
	}
	native, nativeOK := measureMarkerStateWithMinimum(q, target, g.nativeUpload, g.children, cache,
		types.TraceMeasuredTextureUpload, "", StateRunning, 1_000_000)
	frame, frameOK := measureMarkerRunning(q, target, g.frameUpload, g.children, cache, types.TraceMeasuredTextureUpload, "")
	switch {
	case nativeOK && frameOK:
		// Each route passed its own threshold. Publish the combined per-call
		// exclusive Running once, so overlapping upload witnesses never add twice.
		combined := append(slices.Clone(g.nativeUpload), g.frameUpload...)
		item, _ := measureMarkerStateWithMinimum(q, target, combined, g.children, cache,
			types.TraceMeasuredTextureUpload, "", StateRunning, 1_000_000)
		items = append(items, item)
	case nativeOK:
		items = append(items, native)
	case frameOK:
		items = append(items, frame)
	}
	return items
}
