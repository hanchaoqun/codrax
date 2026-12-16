package tracequery

import (
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Keep the Workbench native_clues order. A marker owns at most one family.
// Image decoding and texture upload participate in classification precedence,
// while their existing agent producers continue to own those report rows.
var nativeAPIRules = [...]struct {
	mechanism string
	exact     []string
	prefix    []string
}{
	{types.TraceMediaCodec, []string{"mediacodec", "acodec", "ccodec", "omxcodec", "omxnodeinstance"},
		[]string{"c2soft", "c2.android.", "oh_videodecoder_", "oh_videoencoder_", "oh_audiodecoder_", "oh_audioencoder_"}},
	{types.TraceGraphicsAPIWork, []string{"eglswapbuffers", "eglswapbufferswithdamagekhr", "eglcreatecontext", "eglmakecurrent",
		"glfinish", "glflush", "gldrawarrays", "gldrawelements", "vkqueuesubmit", "vkqueuesubmit2", "vkqueuepresentkhr",
		"vkwaitforfences", "vkdevicewaitidle"}, nil},
	{"texture_upload", []string{"glteximage2d", "gltexsubimage2d", "teximage", "texsubimage", "texture upload", "texture_upload",
		"hardwarebitmapuploader"}, nil},
	{types.TraceGraphicsBufferWork, []string{"dequeuebuffer", "queuebuffer", "requestbuffer", "flushbuffer", "graphicbuffer", "gralloc"},
		[]string{"ahardwarebuffer_", "oh_nativewindow_"}},
	{types.TraceImageDecode, []string{"dodecode", "bitmapfactory", "skcodec", "skandroidcodec"}, []string{"oh_imagedecoder_"}},
	{types.TraceAudioProcessing, []string{"audiotrack", "audiorecord", "audiomixer"},
		[]string{"aaudiostream_", "oh_audiostreambuilder_", "oh_audiorenderer_", "oh_audiocapturer_"}},
}

func nativeAPIWorkFamily(name string) string {
	name = strings.ToLower(name)
	for _, rule := range nativeAPIRules {
		scope := name
		if rule.mechanism == "texture_upload" {
			if arguments := strings.IndexAny(scope, "([{"); arguments >= 0 {
				scope = scope[:arguments]
			}
		}
		for _, operation := range rule.exact {
			if nativeAPIMarkerWord(scope, operation, false) {
				return rule.mechanism
			}
		}
		for _, operation := range rule.prefix {
			if nativeAPIMarkerWord(scope, operation, true) {
				return rule.mechanism
			}
		}
	}
	return ""
}

func nativeAPIMarkerWord(name, word string, prefix bool) bool {
	for offset := 0; offset < len(name); {
		index := strings.Index(name[offset:], word)
		if index < 0 {
			return false
		}
		start := offset + index
		end := start + len(word)
		if (start == 0 || !nativeAPIIdentifierByte(name[start-1])) &&
			(prefix || end == len(name) || !nativeAPIIdentifierByte(name[end])) {
			return true
		}
		offset = start + 1
	}
	return false
}

func nativeAPIIdentifierByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '$' || c >= 128
}

func nativeAPIRunningMarkers(closed []TraceSpanSummary) (map[string][]TraceSpanSummary, map[int][]foldInterval) {
	var groups map[string][]TraceSpanSummary
	var selected []TraceSpanSummary
	for _, marker := range closed {
		switch family := nativeAPIWorkFamily(publicHiTraceMarkerName(marker)); family {
		case types.TraceMediaCodec, types.TraceGraphicsAPIWork, types.TraceGraphicsBufferWork, types.TraceAudioProcessing:
			if groups == nil {
				groups = make(map[string][]TraceSpanSummary)
			}
			groups[family] = append(groups[family], marker)
			selected = append(selected, marker)
		}
	}
	if len(selected) == 0 {
		return nil, nil
	}
	return groups, markerChildIntervals(closed, selected)
}

func measureNativeAPIRunning(idx *Index, q Query, target ThreadRef, spans []TraceSpanSummary, cache *chainQueryCache) []RootCauseRankItem {
	if q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart {
		return nil
	}
	groups, children := nativeAPIRunningMarkers(completePhysicalThreadMarkers(idx, target.PID, spans, nil))
	var items []RootCauseRankItem
	// The Workbench's Running mechanism defaults to a 1 ms family minimum.
	// Keep each qualifying measurement available to the agent's existing rank.
	for _, rule := range nativeAPIRules {
		if item, ok := measureMarkerStateWithMinimum(q, target, groups[rule.mechanism], children, cache,
			rule.mechanism, "", StateRunning, 1_000_000); ok {
			items = append(items, item)
		}
	}
	return items
}
