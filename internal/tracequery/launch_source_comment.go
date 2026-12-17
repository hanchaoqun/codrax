package tracequery

import (
	"github.com/hanchaoqun/codrax/internal/tracewire"
)

// launch_source_comment.go — HMC-04.3 slice 7 (dimension i): a SQLite
// app_startup interval is a source-table comment, never a launch instance.
// Its rows are relayed with visibility typed_comment_only beside the
// standard_row instances; they mint no instance, endpoint or phase and are
// never compared with a protocol record.

const (
	launchVisibilityTypedCommentOnly = "typed_comment_only"
	launchSourceTableAppStartup      = "app_startup"
	launchProcessIntervalEventName   = "codrax_process_interval"
)

type launchSourceComment struct {
	Table      string
	Name       string
	NameStatus string
	RowID      int64
	OwnerPID   int
	OwnerIssue string
	StartNS    int64
	EndNS      int64
	Begin      *launchPoint
	End        *launchPoint
}

// observeSourceInterval records one endpoint row of an app_startup source
// interval; the begin and end rows of one source row share its row id.
func (b *launchLedgerBuilder) observeSourceInterval(ev Event, origin *tracewire.MarkerNameOrigin) {
	if origin == nil || origin.Record == nil || origin.SourceTable != launchSourceTableAppStartup {
		return
	}
	rec := origin.Record
	c := b.sourceComments[rec.RowID]
	if c == nil {
		c = &launchSourceComment{Table: origin.SourceTable, NameStatus: origin.Name.Status, RowID: rec.RowID, OwnerIssue: rec.OwnerIssue, StartNS: rec.StartNS, EndNS: rec.EndNS}
		if origin.Name.Name != nil {
			c.Name = *origin.Name.Name
		}
		if rec.OwnerPID != nil && *rec.OwnerPID > 0 {
			c.OwnerPID = int(*rec.OwnerPID)
		}
		if b.sourceComments == nil {
			b.sourceComments = map[int64]*launchSourceComment{}
		}
		b.sourceComments[rec.RowID] = c
		b.sourceCommentOrder = append(b.sourceCommentOrder, rec.RowID)
	}
	pt := launchPoint{Line: ev.Line, Ts: ev.Ts}
	switch ev.SpanAction {
	case "source_begin":
		if c.Begin == nil {
			c.Begin = &pt
		}
	case "source_end":
		if c.End == nil {
			c.End = &pt
		}
	}
}

func (c launchSourceComment) view(w launchWindow) LaunchSourceCommentRow {
	v := LaunchSourceCommentRow{Table: c.Table, Name: c.Name, NameStatus: c.NameStatus, RowID: c.RowID, OwnerPID: c.OwnerPID, OwnerIssue: c.OwnerIssue,
		StartNS: c.StartNS, EndNS: c.EndNS, Begin: launchPointView(c.Begin), End: launchPointView(c.End), Visibility: launchVisibilityTypedCommentOnly}
	b, e := float64(c.StartNS)/1e9, float64(c.EndNS)/1e9
	r := launchRecord{Begin: &launchPoint{Ts: b}, End: &launchPoint{Ts: e}, Completion: launchCompletionClosed}
	if e < b {
		r.End, r.Completion = nil, ""
	}
	v.WindowRelation, _ = launchRecordWindowRelation(r, w, &launchLedger{})
	return v
}
