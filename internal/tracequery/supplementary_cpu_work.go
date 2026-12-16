package tracequery

import (
	"regexp"

	"github.com/hanchaoqun/codrax/internal/types"
)

// These operation families mirror the Workbench function_work_causes rules.
// A function can match more than one rule. Each family measures its own
// exclusive Running; overlapping reports across families are not additive.
var supplementaryCPURules = [...]struct {
	token string
	name  *regexp.Regexp
}{
	{types.TraceDataSerialize, regexp.MustCompile("(?:JSON[.:#]+(?:stringify|Stringify)|cJSON_Print(?:Unformatted)?|ObjectOutputStream[.#]writeObject)\\b")},
	{types.TraceCompression, regexp.MustCompile("(?:zlib::(?:inflate|deflate)|Brotli(?:DecoderDecompress|EncoderCompress)|ZSTD_(?:decompress|compress)|LZ4_(?:decompress_safe|compress_default))\\b")},
	{types.TraceCrypto, regexp.MustCompile("(?:EVP_(?:Encrypt|Decrypt)(?:Update|Final_ex)|AES_(?:encrypt|decrypt)|Cipher[.#]doFinal)\\b")},
	{types.TraceDataSort, regexp.MustCompile("(?:std::(?:stable_sort|sort)|Arrays[.#]sort|Collections[.#]sort)\\b")},
	{types.TraceObjectAllocation, regexp.MustCompile("(?:art::gc::Heap::AllocObject\\w*|ObjectFactory::New\\w+)\\b")},
}

func supplementaryCPUMarkers(closed []TraceSpanSummary) ([len(supplementaryCPURules)][]TraceSpanSummary, map[int][]foldInterval) {
	var groups [len(supplementaryCPURules)][]TraceSpanSummary
	var selected []TraceSpanSummary
	for _, marker := range closed {
		name := publicHiTraceMarkerName(marker)
		matched := false
		for i, rule := range supplementaryCPURules {
			if rule.name.MatchString(name) {
				groups[i] = append(groups[i], marker)
				matched = true
			}
		}
		if matched {
			selected = append(selected, marker)
		}
	}
	if len(selected) == 0 {
		return groups, nil
	}
	return groups, markerChildIntervals(closed, selected)
}

func measureSupplementaryCPUWork(idx *Index, q Query, target ThreadRef, spans []TraceSpanSummary, cache *chainQueryCache) []RootCauseRankItem {
	if q.TargetScope == TargetScopeProcess || q.TimeEnd <= q.TimeStart {
		return nil
	}
	groups, children := supplementaryCPUMarkers(completePhysicalThreadMarkers(idx, target.PID, spans, nil))
	var items []RootCauseRankItem
	for i, rule := range supplementaryCPURules {
		if item, ok := measureMarkerRunning(q, target, groups[i], children, cache, rule.token, ""); ok {
			items = append(items, item)
		}
	}
	return items
}
