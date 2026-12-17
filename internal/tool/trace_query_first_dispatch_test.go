package tool

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestWakeupFirstDispatchRequiresSameNativeSwitchIn(t *testing.T) {
	path, err := filepath.Abs("../../eval/fixtures/hmosperf_sleep_summary/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	idx, err := tracequery.BuildIndex(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	q := tracequery.Query{View: "wakeup_chain", PID: 41, TimeStart: 10.001, TimeEnd: 10.012, MinDurationMs: 0.1}
	type result = tracequery.Result
	type row = tracequery.Interval
	change := func(r *result, line int, fn func(*row)) {
		for i := range r.NativeTargetTimeline().Intervals {
			p := &r.NativeTargetTimeline().Intervals[i]
			if p.StartLine == line {
				fn(p)
				return
			}
		}
		t.Fatal("missing native fixture row", line)
	}
	for _, tc := range []struct {
		name          string
		mutate        func(*result)
		first, second bool
	}{
		{"physical ready to observed CPU0", func(*result) {}, true, true},
		{"unknown actual CPU despite observed target CPU", func(r *result) { change(r, 5, func(v *row) { v.CPUKnown = false }) }, false, true},
		{"timestamp without shared line", func(r *result) { change(r, 4, func(v *row) { v.EndLine++ }) }, false, true},
		{"run not observed", func(r *result) { change(r, 5, func(v *row) { v.State = tracequery.StateRunnable }) }, false, true},
		{"different TGID", func(r *result) { change(r, 5, func(v *row) { v.Thread.TGID++ }) }, false, true},
		{"clipped run start", func(r *result) { change(r, 5, func(v *row) { v.ActualStartTs -= 0.0001 }) }, false, true},
		{"conflicting CPU", func(r *result) {
			var extra row
			change(r, 5, func(v *row) { extra = *v; extra.CPU++ })
			tl := r.NativeTargetTimeline()
			tl.Intervals = append(tl.Intervals, extra)
		}, false, true},
		{"conflicting waker", func(r *result) {
			for _, e := range r.WakeupChain.Edges {
				if e.WakeupLine == 4 {
					e.Waker.PID++
					r.WakeupChain.Edges = append(r.WakeupChain.Edges, e)
					return
				}
			}
		}, false, true},
		{"same physical wake line claimed by another target", func(r *result) {
			for _, e := range r.WakeupChain.Edges {
				if e.WakeupLine == 4 {
					e.Wakee.PID++
					r.WakeupChain.Edges = append(r.WakeupChain.Edges, e)
					return
				}
			}
		}, false, true},
		{"different partition window", func(r *result) { r.NativeTargetTimeline().MeasurementDomain.WindowStartTs++ }, false, false},
		{"different source", func(r *result) { r.TraceArtifacts[0].SourcePath += ".other" }, false, false},
		{"unknown clock", func(r *result) { r.TraceArtifacts[0].TimeDomain = "" }, false, false},
		{"serialized or grafted timeline", func(r *result) {
			tl := r.NativeTargetTimeline()
			b, e := json.Marshal(r)
			if e != nil {
				t.Fatal(e)
			}
			var replay result
			if e = json.Unmarshal(b, &replay); e != nil {
				t.Fatal(e)
			}
			replay.Timeline = tl
			*r = replay
		}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := tracequery.Run(idx, q)
			r.TraceArtifacts = append([]tracequery.TraceArtifactSource(nil), r.TraceArtifacts...)
			tc.mutate(&r)
			rows := traceQueryTypedObservations(r, "trace_query", "fixture-generation-a", "raw", "", time.Time{}, q)
			var seen [2]bool
			for _, rec := range rows {
				d, e, ok := types.DecodeTraceWakeupFirstDispatch(rec)
				if !ok {
					continue
				}
				switch e.Line {
				case 4:
					seen[0] = true
					if d.Line != 5 || d.Timestamp != 10.0045 || d.CPU != 0 {
						t.Fatalf("wrong first dispatch %+v", d)
					}
				case 8:
					seen[1] = true
					if d.Line != 9 || d.Timestamp != 10.007 || d.CPU != 0 {
						t.Fatalf("wrong second dispatch %+v", d)
					}
				default:
					t.Fatalf("unexpected witness %+v", e)
				}
				for _, alter := range []func(*types.ObservationRecord){
					func(x *types.ObservationRecord) { x.SourceRef.PayloadRef = "fixture-generation-b" },
					func(x *types.ObservationRecord) { x.SourceRef.TimeDomain = "other" },
					func(x *types.ObservationRecord) { x.SourceRef.QueryScopeID += "different" },
					func(x *types.ObservationRecord) { x.SourceRef.QueryWindowEndTs++ },
					func(x *types.ObservationRecord) { x.SupportRefs = []string{"other:5"} },
					func(x *types.ObservationRecord) { x.Producer = "model" },
				} {
					x := rec
					alter(&x)
					if _, _, ok := types.DecodeTraceWakeupFirstDispatch(x); ok {
						t.Fatal("transport authorized a foreign witness")
					}
				}
				x := rec
				x.RichNotes = append([]string(nil), rec.RichNotes...)
				for j, n := range x.RichNotes {
					const prefix = types.TraceNoteKeyWakeupMeasuredWait + "="
					if wire, ok := strings.CutPrefix(n, prefix); ok {
						var p types.TraceWakeupMeasuredWaitPublication
						if err := json.Unmarshal([]byte(wire), &p); err != nil {
							t.Fatal(err)
						}
						verifyRejected := func(label string, broken json.RawMessage) {
							p.FirstDispatch = broken
							b, err := json.Marshal(p)
							if err != nil {
								t.Fatal(err)
							}
							x.RichNotes[j] = prefix + string(b)
							if _, ok := types.DecodeTraceWakeupMeasuredWait(x); !ok {
								t.Fatalf("%s revoked the original wait", label)
							}
							if _, _, ok := types.DecodeTraceWakeupFirstDispatch(x); ok {
								t.Fatalf("%s was accepted", label)
							}
						}
						good := p.FirstDispatch
						verifyRejected("malformed extension", json.RawMessage(`"invalid extension"`))
						for _, key := range []string{"ts", "line", "cpu"} {
							for _, null := range []bool{false, true} {
								var fields map[string]json.RawMessage
								if err := json.Unmarshal(good, &fields); err != nil {
									t.Fatal(err)
								}
								if null {
									fields[key] = json.RawMessage("null")
								} else {
									delete(fields, key)
								}
								b, err := json.Marshal(fields)
								if err != nil {
									t.Fatal(err)
								}
								verifyRejected("absent operand "+key, b)
							}
						}
					}
				}
			}
			if seen != [2]bool{tc.first, tc.second} {
				t.Fatalf("witnessed %v, want [%t %t]", seen, tc.first, tc.second)
			}
		})
	}
}
