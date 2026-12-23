package types

import (
	"fmt"
	"math"
	"strings"
)

// TraceQueryWindowScopeRole describes a query's time ruler, not causal
// eligibility, enumeration completeness, or whether another query exists.
type TraceQueryWindowScopeRole string

const (
	TraceQueryWindowScopeRequestedPrincipal    TraceQueryWindowScopeRole = "requested_scope_principal"
	TraceQueryWindowScopeSupportingExploration TraceQueryWindowScopeRole = "supporting_exploration"
	TraceQueryWindowScopeElectedQueryWindow    TraceQueryWindowScopeRole = "elected_query_window"
	TraceQueryWindowScopeUnknownQueryWindow    TraceQueryWindowScopeRole = "unknown_query_window"
)

// TraceQueryWindowScope keeps the validated request ruler separate from the
// actual query ruler. It is compiler-owned disclosure metadata: consumers must
// not use it to clip values, change a target, or remove a valid exploration.
// The zero value denotes a legacy carrier without this disclosure metadata.
type TraceQueryWindowScope struct {
	Role                   TraceQueryWindowScopeRole `json:"role"`
	RequestedWindowKnown   bool                      `json:"requested_window_known,omitempty"`
	RequestedWindowStartTs float64                   `json:"requested_window_start_ts,omitempty"`
	RequestedWindowEndTs   float64                   `json:"requested_window_end_ts,omitempty"`
	QueryWindowStartTs     float64                   `json:"query_window_start_ts,omitempty"`
	QueryWindowEndTs       float64                   `json:"query_window_end_ts,omitempty"`
	// Ordinal is one-based and is set only for a uniquely bound member of a
	// multi-window request. Count does not assert that all members were read.
	RequestedWindowOrdinal int `json:"requested_window_ordinal,omitempty"`
	RequestedWindowCount   int `json:"requested_window_count,omitempty"`
}

// ResolveTraceQueryWindowScope reads only the already-validated request
// profile and producer-owned query endpoints. It never parses a request quote
// or an occurrence interval to recover a missing query window.
func ResolveTraceQueryWindowScope(requested *RuntimeArtifactScopeProfile, start, end float64) TraceQueryWindowScope {
	scope := TraceQueryWindowScope{}
	if windows := requested.ExplicitTimeWindows(); len(windows) > 1 {
		scope.RequestedWindowCount = len(windows)
		if index, ok := requested.MatchExplicitTimeWindow(start, end); ok {
			scope.RequestedWindowOrdinal = index + 1
			scope.RequestedWindowKnown = true
			scope.RequestedWindowStartTs, scope.RequestedWindowEndTs = *windows[index].TimeStart, *windows[index].TimeEnd
		}
		return scope.ForWindow(start, end)
	}
	if requestedStart, requestedEnd, ok := requested.ExplicitTimeWindow(); ok &&
		traceQueryScopeWindowPresent(requestedStart, requestedEnd) {
		scope.RequestedWindowKnown = true
		scope.RequestedWindowStartTs, scope.RequestedWindowEndTs = requestedStart, requestedEnd
	}
	return scope.ForWindow(start, end)
}

// ForWindow reuses the request authority with a different actual QUERY window
// (for example a board or state account). It must not receive a node's own
// occurrence interval. Classification never edits either input ruler.
func (scope TraceQueryWindowScope) ForWindow(start, end float64) TraceQueryWindowScope {
	out := TraceQueryWindowScope{
		Role:                   TraceQueryWindowScopeUnknownQueryWindow,
		RequestedWindowKnown:   scope.RequestedWindowKnown && traceQueryScopeWindowPresent(scope.RequestedWindowStartTs, scope.RequestedWindowEndTs),
		RequestedWindowStartTs: scope.RequestedWindowStartTs,
		RequestedWindowEndTs:   scope.RequestedWindowEndTs,
		RequestedWindowOrdinal: scope.RequestedWindowOrdinal,
		RequestedWindowCount:   scope.RequestedWindowCount,
	}
	if !out.RequestedWindowKnown {
		out.RequestedWindowStartTs, out.RequestedWindowEndTs = 0, 0
	}
	if !traceQueryScopeWindowPresent(start, end) {
		return out
	}
	out.QueryWindowStartTs, out.QueryWindowEndTs = start, end
	out.Role = TraceQueryWindowScopeElectedQueryWindow
	if out.RequestedWindowCount > 1 {
		out.Role = TraceQueryWindowScopeSupportingExploration
	}
	if out.RequestedWindowKnown {
		out.Role = TraceQueryWindowScopeSupportingExploration
		if TraceCausalProjectionPrincipalValueSameWindow(out.RequestedWindowStartTs, out.RequestedWindowEndTs, start, end) {
			out.Role = TraceQueryWindowScopeRequestedPrincipal
		}
	}
	return out
}

func (scope TraceQueryWindowScope) IsSupportingExploration() bool {
	return scope.Role == TraceQueryWindowScopeSupportingExploration
}

func traceQueryScopeWindowPresent(start, end float64) bool {
	return !math.IsInf(start, 0) && !math.IsInf(end, 0) &&
		TraceCausalProjectionWindowPresent(start, end)
}

// TraceObservationContinuousQueryWindow reads the producer's query receipt,
// never an observed event envelope. A line selector takes precedence over
// accompanying time arguments, so those arguments cannot become a population
// denominator. Point/absent/non-finite windows remain unknown, not zero.
func TraceObservationContinuousQueryWindow(ref ObservationSourceRef) (float64, float64, bool) {
	if ref.QueryLineRangeKnown && (ref.QueryLineStart > 0 || ref.QueryLineEnd > 0) ||
		!ref.QueryWindowKnown || !traceQueryScopeWindowPresent(ref.QueryWindowStartTs, ref.QueryWindowEndTs) {
		return 0, 0, false
	}
	return ref.QueryWindowStartTs, ref.QueryWindowEndTs, true
}

// ResolveTraceObservationQueryWindowScope is the receipt-aware disclosure
// counterpart of ResolveTraceQueryWindowScope. It grants no causal authority.
func ResolveTraceObservationQueryWindowScope(requested *RuntimeArtifactScopeProfile, ref ObservationSourceRef) TraceQueryWindowScope {
	start, end, _ := TraceObservationContinuousQueryWindow(ref)
	return ResolveTraceQueryWindowScope(requested, start, end)
}

// Format is the shared reader-facing scope explanation. Matching windows do
// not imply complete coverage; a mismatching query does not imply the absence
// of an exact-window account elsewhere. Internal role tokens never appear.
func (scope TraceQueryWindowScope) Format(lang string) string {
	if scope.Role == "" {
		return ""
	}
	zh := strings.HasPrefix(strings.ToLower(strings.TrimSpace(lang)), "zh")
	requested := FormatTraceTimeRange(scope.RequestedWindowStartTs, scope.RequestedWindowEndTs, "–")
	query := FormatTraceTimeRange(scope.QueryWindowStartTs, scope.QueryWindowEndTs, "–")
	// A causal member can be close enough to align without having the
	// same event population. Keep its role, but disclose both clocks.
	if scope.Role == TraceQueryWindowScopeRequestedPrincipal && scope.RequestedWindowKnown &&
		(scope.RequestedWindowStartTs != scope.QueryWindowStartTs || scope.RequestedWindowEndTs != scope.QueryWindowEndTs) {
		ordinal := ""
		if scope.RequestedWindowCount > 1 {
			ordinal = fmt.Sprintf("%d/%d ", scope.RequestedWindowOrdinal, scope.RequestedWindowCount)
		}
		if zh {
			return fmt.Sprintf("用户指定范围 %s%s 秒；查询范围 %s 秒（端点接近但不同，不能替代指定范围的精确统计）", ordinal, requested, query)
		}
		return fmt.Sprintf("requested window %s%s seconds; query window %s seconds (nearby endpoints, not exact requested-window statistics)", ordinal, requested, query)
	}
	if scope.RequestedWindowCount > 1 {
		if scope.Role == TraceQueryWindowScopeRequestedPrincipal && scope.RequestedWindowOrdinal > 0 {
			if zh {
				return fmt.Sprintf("用户指定第 %d/%d 个时间窗 %s 秒；查询范围 %s 秒（与该时间窗一致，不表示其他时间窗已完成分析）", scope.RequestedWindowOrdinal, scope.RequestedWindowCount, requested, query)
			}
			return fmt.Sprintf("requested window %d/%d %s seconds; query window %s seconds (matches this window; other requested windows are not thereby analyzed)", scope.RequestedWindowOrdinal, scope.RequestedWindowCount, requested, query)
		}
		if scope.Role == TraceQueryWindowScopeUnknownQueryWindow {
			if zh {
				return fmt.Sprintf("用户指定 %d 个独立时间窗；实际查询范围未明确，无法对应唯一指定时间窗", scope.RequestedWindowCount)
			}
			return fmt.Sprintf("%d independent requested windows; actual query window is unknown and cannot be matched to one requested window", scope.RequestedWindowCount)
		}
		if zh {
			return fmt.Sprintf("用户指定 %d 个独立时间窗；补充查询范围 %s 秒；无法对应唯一指定时间窗，不能代替其独立统计", scope.RequestedWindowCount, query)
		}
		return fmt.Sprintf("%d independent requested windows; supplementary query window %s seconds; no unique requested window is bound and this query cannot substitute for its independent statistics", scope.RequestedWindowCount, query)
	}
	if scope.Role == TraceQueryWindowScopeUnknownQueryWindow {
		if scope.RequestedWindowKnown {
			if zh {
				return fmt.Sprintf("用户指定范围 %s 秒；实际查询范围未明确，不能视为指定范围的账户", requested)
			}
			return fmt.Sprintf("requested window %s seconds; actual query window is unknown and cannot be treated as an account of the requested window", requested)
		}
		if zh {
			return "实际查询范围未明确"
		}
		return "actual query window is unknown"
	}
	if scope.Role == TraceQueryWindowScopeSupportingExploration {
		if zh {
			return fmt.Sprintf("用户指定范围 %s 秒；补充查询范围 %s 秒；本查询数值不能代替指定范围的独立账户", requested, query)
		}
		return fmt.Sprintf("requested window %s seconds; supplementary query window %s seconds; this query does not substitute for an account of the requested window", requested, query)
	}
	if scope.Role == TraceQueryWindowScopeRequestedPrincipal {
		if zh {
			return fmt.Sprintf("用户指定范围 %s 秒；查询范围 %s 秒（与指定范围一致）", requested, query)
		}
		return fmt.Sprintf("requested window %s seconds; query window %s seconds (matches the requested window)", requested, query)
	}
	if scope.Role == TraceQueryWindowScopeElectedQueryWindow {
		if zh {
			return fmt.Sprintf("查询范围 %s 秒（未绑定明确的用户时间窗）", query)
		}
		return fmt.Sprintf("query window %s seconds (no explicit requested time window is bound)", query)
	}
	return ""
}
