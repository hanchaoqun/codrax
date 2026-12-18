package tracequery

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

var imageDecodeMarker = regexp.MustCompile(`^(?:ImageDecoder_nDecodeBitmap|Decoding [0-9]+x[0-9]+ bitmap)$|^(?:BitmapFactory[.#]decode(?:FileDescriptor|File|Resource|Stream|ByteArray)|ImageDecoder(?:[.#]|::)decode(?:Bitmap|Drawable)|SkCodec::getPixels|SkAndroidCodec::getAndroidPixels|(?:OHOS::Media::)?ImageSource::(?:Decode|DecodeImage|DecodeImageData))(?:$|[ (\[])`)
var jsonParseMarker = regexp.MustCompile(`^(?:JSON[.:#]+(?:parse|Parse)|cJSON_Parse(?:WithOpts)?|nlohmann::(?:[[:alnum:]_:<> ,]+::)?parse)(?:$|[ (\[])`)
var publicHiTraceTrailer = regexp.MustCompile(`^[DICM](?:[0-5][0-9]|6[0-3]){1,2}$`)

func measureKnownMarkerCPUWork(idx *Index, q Query, target ThreadRef, spans []TraceSpanSummary, cache *chainQueryCache) []RootCauseRankItem {
	if q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart {
		return nil
	}
	decode, parse, ffrt, children := findKnownMarkerCPUWork(idx, target.PID, spans)
	var items []RootCauseRankItem
	if len(decode) > 0 {
		if item, ok := measureMarkerRunning(q, target, decode, nil, cache, types.TraceImageDecode, ""); ok {
			items = append(items, item)
		}
	}
	if len(parse) > 0 {
		if item, ok := measureMarkerRunning(q, target, parse, children, cache, types.TraceJSONParse, ""); ok {
			items = append(items, item)
		}
	}
	if item, ok := measureMarkerRunning(q, target, ffrt, nil, cache, types.TraceFFRTExecutorCPU, ""); ok {
		items = append(items, item)
	}
	return items
}

func findKnownMarkerCPUWork(idx *Index, tid int, spans []TraceSpanSummary) (decode, parse, ffrt []TraceSpanSummary, children map[int][]foldInterval) {
	markers := completePhysicalThreadMarkers(idx, tid, spans, nil)
	for _, marker := range markers {
		name := semanticVocabOperationHead(marker.Name)
		switch {
		case imageDecodeMarker.MatchString(name):
			decode = append(decode, marker)
		case jsonParseMarker.MatchString(name):
			parse = append(parse, marker)
		case strings.HasPrefix(name, "FFRT") && ffrtExecutionMarker(publicHiTraceMarkerName(marker)):
			ffrt = append(ffrt, marker)
		}
	}
	if len(parse) > 0 {
		// A nested JSON call may contribute its own Running. Unrelated child
		// calls are excluded from the parent's exclusive Running.
		children = markerChildIntervals(markers, parse)
	}
	return decode, parse, ffrt, children
}

func publicHiTraceMarkerName(marker TraceSpanSummary) string {
	raw := strings.TrimSpace(marker.Name)
	if !strings.HasPrefix(raw, "H:") {
		return raw
	}
	name := semanticVocabOperationHead(raw)
	// A reviewed HiTrace trailer describes the envelope. Multiple valid
	// boundaries cannot establish the producer's operation name.
	metadataOffset := -1
	for bar := strings.IndexByte(name, '|'); bar >= 0; {
		field, _, _ := strings.Cut(name[bar+1:], "|")
		if publicHiTraceTrailer.MatchString(field) {
			if marker.openingHiTraceMetadata || metadataOffset >= 0 {
				return ""
			}
			metadataOffset = bar
		}
		next := strings.IndexByte(name[bar+1:], '|')
		if next < 0 {
			break
		}
		bar += next + 1
	}
	if metadataOffset >= 0 {
		name = name[:metadataOffset]
	}
	return name
}

func ffrtExecutionMarker(name string) bool {
	if !strings.HasPrefix(name, "FFRT") {
		return false
	}
	bar := strings.LastIndexByte(name, '|')
	if bar <= len("FFRT") || !isAllDigits(name[bar+1:]) {
		return false
	}
	_, err := strconv.ParseUint(name[bar+1:], 10, 64)
	return err == nil
}

func markerChildIntervals(markers, selected []TraceSpanSummary) map[int][]foldInterval {
	parents := make(map[int][]foldInterval, len(selected))
	for _, marker := range selected {
		parents[marker.StartLine] = nil
	}
	walkMarkerChildren(markers, func(parent, child TraceSpanSummary) {
		if children, tracked := parents[parent.StartLine]; tracked {
			parents[parent.StartLine] = append(children, foldInterval{start: child.StartTs, end: child.EndTs})
		}
	})
	for line, intervals := range parents {
		parents[line], _ = foldIntervalUnionWithDisjoint(intervals)
	}
	return parents
}

// Both the CPU partition and the operation owner use the direct child of a
// paired synchronous marker. A grandchild is not a second deduction.
func walkMarkerChildren(markers []TraceSpanSummary, visit func(parent, child TraceSpanSummary)) {
	sort.Slice(markers, func(i, j int) bool { return markers[i].StartLine < markers[j].StartLine })
	var stack []TraceSpanSummary
	for _, marker := range markers {
		for len(stack) > 0 && stack[len(stack)-1].EndLine <= marker.EndLine {
			stack = stack[:len(stack)-1]
		}
		if len(stack) > 0 {
			visit(stack[len(stack)-1], marker)
		}
		stack = append(stack, marker)
	}
}
