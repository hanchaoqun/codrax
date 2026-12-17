package tracequery

import (
	"sort"
	"strconv"
	"strings"

	"github.com/hanchaoqun/codrax/internal/types"
)

func bufferMarkerNumber(name, key string, bits int) (string, bool) {
	prefix, tail, found := strings.Cut(name, key)
	if !found || strings.Contains(tail, key) || prefix != "" && !strings.ContainsRune(" ,|", rune(prefix[len(prefix)-1])) {
		return "", false
	}
	tail = strings.TrimLeft(tail, " ")
	end := strings.IndexAny(tail, " ,|")
	if end >= 0 {
		tail = tail[:end]
	}
	value, err := strconv.ParseUint(tail, 10, bits)
	if err != nil {
		return "", false
	}
	return strconv.FormatUint(value, 10), true
}

func collectBufferWaits(idx *Index, q Query, spans []TraceSpanSummary) *types.TraceBufferWaitAccount {
	if q.PID <= 0 || q.TimeEnd <= q.TimeStart || len(idx.TraceArtifacts) != 1 || idx.TraceArtifacts[0].VirtualLineBase != 0 {
		return nil
	}
	var requests []TraceSpanSummary
	releases := make(map[int][]TraceSpanSummary)
	for _, span := range spans {
		if span.Kind != "sync" {
			continue
		}
		span.Name = publicHiTraceMarkerName(span)
		if span.Thread.PID == q.PID && (bufferProducerMarker(span.Name) || harmonyStageNamed(span.Name, "RequestBuffer")) {
			requests = append(requests, span)
		}
		if strings.HasPrefix(span.Name, "ReleaseBuffer name:") {
			releases[span.Thread.PID] = append(releases[span.Thread.PID], span)
		}
	}
	if len(requests) == 0 {
		return nil
	}
	cache := newChainQueryCache(idx, q.runCancel)
	timeline := cache.timeline(q, requests[0].Thread)
	if timeline.IntegrityFailure != "" {
		return nil
	}
	out := &types.TraceBufferWaitAccount{WaiterTID: q.PID}
	var blocked []foldInterval
	linked := make(map[[2]int]int)
	var wakeups map[int]*Event
	for _, request := range requests {
		if q.runCancel.tick() {
			return nil
		}
		queue, known := bufferMarkerNumber(request.Name, "queueId:", 64)
		// Only the device request protocol assigns an unambiguous queue
		// namespace. Generic queue/EGL calls still explain measured wait.
		known = known && strings.HasPrefix(request.Name, "RequestBuffer name:")
		first := sort.Search(len(timeline.Intervals), func(i int) bool { return timeline.Intervals[i].EndTs > request.StartTs })
		for _, interval := range timeline.Intervals[first:] {
			if interval.StartTs >= request.EndTs {
				break
			}
			if interval.State != StateSSleep && interval.State != StateDSleep && interval.State != StateIOWait {
				continue
			}
			start, end := max(request.StartTs, interval.StartTs), min(request.EndTs, interval.EndTs)
			if end <= start {
				continue
			}
			blocked = append(blocked, foldInterval{start: start, end: end})
			if !known || request.Thread.TGID <= 0 || interval.EndTs >= request.EndTs {
				continue
			}
			if wakeups == nil {
				wakeups = waitClosingWakeups(cache, request.Thread)
			}
			wake := wakeups[interval.EndLine]
			if wake == nil || wake.PID <= 0 || wake.TGID != request.Thread.TGID || wake.Ts < start || wake.Ts > end {
				continue
			}
			var link *types.TraceBufferReleaseLink
			for _, release := range releases[wake.PID] {
				if release.StartTs > wake.Ts || release.EndTs < wake.Ts || release.StartLine >= wake.Line || release.EndLine <= wake.Line {
					continue
				}
				releaseQueue, queueOK := bufferMarkerNumber(release.Name, "queueId:", 64)
				sequence, sequenceOK := bufferMarkerNumber(release.Name, "seq:", 32)
				if !queueOK || releaseQueue != queue || !sequenceOK {
					continue
				}
				if link != nil {
					link = nil
					break
				}
				link = &types.TraceBufferReleaseLink{
					QueueID: queue, BufferSequence: sequence, ReleaserTID: wake.PID, WakeupLine: wake.Line,
					RequestLine: request.StartLine, RequestEndLine: request.EndLine, ReleaseLine: release.StartLine,
				}
			}
			if link != nil {
				key := [2]int{link.WakeupLine, link.ReleaseLine}
				if at, exists := linked[key]; !exists {
					linked[key] = len(out.Links)
					out.Links = append(out.Links, *link)
				} else if previous := out.Links[at]; link.RequestLine >= previous.RequestLine && link.RequestEndLine <= previous.RequestEndLine {
					out.Links[at] = *link
				}
			}
		}
	}
	out.ObservedWaitMs, _ = foldIntervalUnionMs(blocked)
	if out.ObservedWaitMs == 0 {
		return nil
	}
	return out
}
