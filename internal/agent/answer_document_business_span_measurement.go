package agent

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/hanchaoqun/codrax/internal/tool"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// The marker has already been printed with its own discovery receipt. A
// separate measurement can supply state detail only under its own identity.
// Compare exact accounts and samples, not rounded display strings or the
// deliberately query-specific segment bindings. A conflict suppresses the
// optional detail; it never changes the business contract or marker row.
func answerDocBusinessSpanMeasurement(rows []types.ObservationRecord, identity *types.AnswerRequestIdentity, zh bool) string {
	if len(rows) == 0 || len(rows) > types.TraceBusinessSpanFactLimit {
		return ""
	}
	type account struct {
		tracequery.TraceSpanSchedulerStates
		Segments tracequery.TraceSpanSchedulerSegments `json:"segments"`
	}
	var first account
	for i, r := range rows {
		raw := traceQueryObservationSupplementNoteValue(r, types.TraceNoteKeyBusinessSpanSchedulerStates)
		var got account
		if len(raw) > 64<<10 || json.Unmarshal([]byte(raw), &got) != nil ||
			tool.TraceBusinessSpanSegmentPreview(r, &got.TraceSpanSchedulerStates, raw, 1024) == "" ||
			i > 0 && !reflect.DeepEqual(first, got) {
			return ""
		}
		first = got
	}
	r := rows[0]
	detail := answerDocBusinessSpanSchedulerMeaning(r, zh)
	if detail == "" {
		return ""
	}
	// Both receipts name the same already cited physical B/E lines. Retain
	// the second query scope unless the request identity table carries it.
	label := fmt.Sprintf("; scheduler_observation_id=%q", r.ID)
	// Leave oversized optional receipts to their original publications.
	scope := fmt.Sprintf("; scheduler_query_scope=%q", r.SourceRef.QueryScopeID)
	if len(label)+len(scope)+len(detail) > 1024 {
		return ""
	}
	ref := identity.RowRef(r.ID, r.SourceRef)
	if ref.QueryScopeID != "" {
		label += scope
	}
	return label + detail
}
