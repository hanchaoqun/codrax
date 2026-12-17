package tool

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

const traceQueryEventNameTeaching = "event_types selects normalized categories (legacy aliases may span multiple raw event names, including RQ/BIO). For exact parser-retained event names use event_names, a case-sensitive OR list; it is ANDed with other filters. For trace markers the event name is the carrier (for example tracing_mark_write), not the span label; use pattern/span_name for labels."

func traceQueryEventNameSchema(schema string) string {
	// Keep the existing category aliases stable; do not silently reinterpret a
	// category as a raw name. Both parameter faces carry their distinct meaning.
	categoryTeaching, _ := json.Marshal(traceQueryEventNameTeaching + " Normalized category filters such as ")
	schema = strings.Replace(schema, "Optional event filters such as ", string(categoryTeaching[1:len(categoryTeaching)-1]), 1)
	property, _ := json.Marshal(map[string]any{
		"type": "array", "items": map[string]string{"type": "string"}, "maxItems": tracequery.EventSearchNameLimit,
		"description": "event_search only: exact case-sensitive parser-retained Event.Name OR set, preserving name bytes. Does not search payloads or expand categories. AND with event_types, patterns, identity and query bounds. Omit event_types when only original names are wanted; unknown names match zero rows. " + traceQueryEventNameTeaching,
	})
	return strings.Replace(schema, `"event_types":`, `"event_names": `+string(property)+",\n    "+`"event_types":`, 1)
}

// Keep advisory lookup metadata identical in the preview and inventory.
// Omitting a bound isn't the same as explicitly selecting trace time zero.
func (w traceQueryNormalizedWindow) lookupWindowNotes() (string, string) {
	bound := func(requested, matching float64, set bool) (string, string) {
		if !set && requested == 0 {
			return "unbounded", "unbounded"
		}
		// Tolerance arithmetic can put a whole microsecond one float away
		// from its decimal spelling. Retain the conventional spelling only
		// for that display artifact, never by rounding a caller timestamp.
		rounded := math.Round(matching*1e6) / 1e6
		if requested != matching && rounded != requested && math.Nextafter(matching, rounded) == rounded {
			matching = rounded
		}
		return traceQueryDisplaySeconds(requested), traceQueryDisplaySeconds(matching)
	}
	start, left := bound(w.RequestedStart, w.LookupStart, w.RequestedStartSet)
	end, right := bound(w.RequestedEnd, w.LookupEnd, w.RequestedEndSet)
	return "requested_window=" + start + ".." + end, "matching_window=" + left + ".." + right
}

// The optional follow-up counts endpoint timestamps, not whole requests.
// A lookup-only hit may still close a pair that overlaps the time range.
// Point, line and backfilled bounds follow different rules in io_activity;
// never infer their membership from the search envelope.
func traceQueryIOEndpointWindow(p traceQueryParams) *tracequery.IOActivityWindow {
	if p.LineStart.Int() > 0 || p.LineEnd.Int() > 0 || !p.TimeStart.Set() || !p.TimeEnd.Set() || p.TimeEnd.Seconds() <= p.TimeStart.Seconds() {
		return nil
	}
	return &tracequery.IOActivityWindow{StartTs: p.TimeStart.Seconds(), EndTs: p.TimeEnd.Seconds()}
}

func writeTraceEventFilterAndIONavigation(b *strings.Builder, result tracequery.Result, p traceQueryParams, source string) *tracequery.IOActivityWindow {
	if result.View != "event_search" {
		return nil
	}
	if len(p.EventTypes.Strings()) > 0 || len(p.EventNames) > 0 {
		fmt.Fprintf(b, "event_filter_contract event_types=%s event_names=%s: %s\n",
			traceQueryNameJSON(p.EventTypes.Strings()), traceQueryNameJSON(p.EventNames), traceQueryEventNameTeaching)
	}
	if !traceMarkerNavigationCatalogHasMetric("window_stats", "io_activity") {
		return nil
	}
	for _, event := range result.Events {
		if !tracequery.HasIOActivityEndpoint(event.Event) {
			continue
		}
		// This is a copyable advisory query, never an executed call. Original
		// caller bounds are used, not lookup-tolerant or matched-row envelopes.
		next := map[string]any{"view": "window_stats"}
		if p.Path != "" {
			next["path"] = p.Path
		} else {
			next["source"] = source
		}
		if p.TimeStart.Set() {
			next["time_start"] = traceQuerySecondParamString(p.TimeStart)
		}
		if p.TimeEnd.Set() {
			next["time_end"] = traceQuerySecondParamString(p.TimeEnd)
		}
		if p.LineStart.Int() > 0 {
			next["line_start"] = p.LineStart.Int()
		}
		if p.LineEnd.Int() > 0 {
			next["line_end"] = p.LineEnd.Int()
		}
		if p.BucketMs.Float64() > 0 {
			next["bucket_ms"] = p.BucketMs.Float64()
		}
		encoded, _ := json.Marshal(next)
		fmt.Fprintf(b, "io_query_navigation role=navigation_only section=io_activity optional_next_trace_query=%s\n", encoded)
		window := traceQueryIOEndpointWindow(p)
		if window != nil {
			fmt.Fprintf(b, "io_endpoint_window=[%s,%s) seconds: exclude the right edge from endpoint counts. A pair may still overlap this window.\n",
				traceQueryDisplaySeconds(window.StartTs), traceQueryDisplaySeconds(window.EndTs))
		}
		b.WriteString("Search hits are not IO totals or pairs. For endpoint counts, bytes, rates and distributions use window_stats.io_activity with original bounds, not lookup tolerance or search filters. Keep source, layer (RQ/BIO/MMC/filesystem), family, device and start/completion separate. Covers all issuers, not target-thread waiting, device busy time or causality. Line ranges have no rates; absent sizes are unknown. No extra call is required.\n")
		return window
	}
	return nil
}

func traceQueryNameJSON(names []string) string {
	if len(names) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(names)
	return string(b)
}
