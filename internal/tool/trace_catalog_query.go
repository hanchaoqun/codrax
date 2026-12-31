package tool

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hanchaoqun/codrax/internal/attachment"
	"github.com/hanchaoqun/codrax/internal/filegeneration"
	"github.com/hanchaoqun/codrax/internal/tracecatalog"
	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func traceCatalogQueryPlan(p traceQueryParams, raw json.RawMessage, artifactID string) (tracecatalog.Plan, error) {
	if err := tracequery.ValidateViewName(p.View); err != nil {
		return tracecatalog.Plan{}, err
	}
	var args map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&args); err != nil {
		return tracecatalog.Plan{}, err
	}
	delete(args, "source")
	delete(args, "path")
	args["view"] = tracequery.CanonicalViewName(p.View)
	object := tracecatalog.Object{Kind: "capture", ID: "all"}
	ip, invalid := traceQueryPacketTarget(p)
	if invalid != nil {
		return tracecatalog.Plan{}, fmt.Errorf("%s", invalid.Summary)
	}
	if _, invalid := traceQueryPacketDurationUnit(p); invalid != nil {
		return tracecatalog.Plan{}, fmt.Errorf("%s", invalid.Summary)
	}
	// Discovery and resume must reject unsupported selectors even when the
	// plan covers all addresses. Check the original keys, including zeros.
	if invalid := traceQueryPacketInventoryInput(raw, p); invalid != nil {
		return tracecatalog.Plan{}, fmt.Errorf("%s", invalid.Summary)
	}
	if ip != nil {
		object = tracecatalog.Object{Kind: "packet_target_ip", ID: ip.String()}
		args["packet_target_ip"] = ip.String()
	}
	if p.PID.Int() > 0 {
		object = tracecatalog.Object{Kind: "thread", ID: strconv.Itoa(p.PID.Int())}
		if p.TargetScope == tracequery.TargetScopeProcess {
			object.Kind = "process"
		}
		args["pid"] = p.PID.Int()
	} else if p.Thread != "" {
		object = tracecatalog.Object{Kind: "thread_selector", ID: p.Thread}
	}
	if p.TimeStart.Set() {
		args["time_start"] = p.TimeStart.Seconds()
	}
	if p.TimeEnd.Set() {
		args["time_end"] = p.TimeEnd.Seconds()
	}
	parameters, err := json.Marshal(args)
	if err != nil {
		return tracecatalog.Plan{}, err
	}
	if len(parameters) > 16<<10 {
		return tracecatalog.Plan{}, fmt.Errorf("planned query exceeds 16 KiB")
	}
	plan := tracecatalog.Plan{ArtifactID: artifactID, Object: object, View: tracequery.CanonicalViewName(p.View), Parameters: parameters}
	if p.TimeStart.Set() && p.TimeEnd.Set() {
		start, ok1 := traceCatalogExactNS(p.TimeStart.Seconds())
		end, ok2 := traceCatalogExactNS(p.TimeEnd.Seconds())
		if ok1 && ok2 && end > start {
			plan.Window = &tracecatalog.Window{StartNS: start, EndNS: end}
		}
	}
	return plan, nil
}

func traceCatalogExactNS(seconds float64) (int64, bool) {
	r, ok := new(big.Rat).SetString(strconv.FormatFloat(seconds, 'g', -1, 64))
	if !ok {
		return 0, false
	}
	r.Mul(r, big.NewRat(1_000_000_000, 1))
	if !r.IsInt() || !r.Num().IsInt64() {
		return 0, false
	}
	return r.Num().Int64(), true
}

type traceCatalogQueryTicket struct {
	catalog            *tracecatalog.Catalog
	artifact           tracecatalog.Artifact
	queryID            string
	raw                json.RawMessage
	predeclared        bool
	revision           string
	fixedPlan          bool
	resumedPlan        bool
	admissionFailed    bool
	executedParameters json.RawMessage
}

// Called on an already decoded explicit path, before preparation. Failed
// preparation is therefore retained instead of vanishing from the roster.
func traceCatalogBeginQuery(ctx *types.BusContext, p traceQueryParams, raw json.RawMessage) []traceCatalogQueryTicket {
	if ctx == nil || ctx.Mutable == nil || p.Path == "" || p.Source == "attached_trace" {
		return nil
	}
	path := resolveToolPath(ctx, p.Path)
	if canonical, err := filepath.EvalSymlinks(path); err == nil {
		path = canonical
	}
	originalPath := traceCatalogQueryOriginalPath(ctx, path)
	raw = traceCatalogQueryMemberParams(ctx, path, raw)
	var tickets []traceCatalogQueryTicket
	for _, c := range ctx.Mutable.TraceCatalogs() {
		a, ok := c.ArtifactForPath(originalPath)
		if !ok && originalPath != path {
			// A separately admitted manifest remains its own catalog input.
			a, ok = c.ArtifactForPath(path)
		}
		if !ok {
			continue
		}
		plan, err := traceCatalogQueryPlan(p, raw, a.ID)
		if err != nil {
			continue
		}
		q, err := c.RegisterPlannedQuery(contextFromBus(ctx), plan)
		if err != nil {
			continue
		}
		tickets = append(tickets, traceCatalogQueryTicket{catalog: c, artifact: a, queryID: q.ID, raw: append(json.RawMessage(nil), raw...), predeclared: c.IsDeclaredQuery(q.ID)})
	}
	return tickets
}

func traceCatalogBindQuery(ctx *types.BusContext, tickets []traceCatalogQueryTicket, p traceQueryParams, path string, material *attachment.TraceMaterial) error {
	if len(tickets) == 0 {
		return nil
	}
	archive := material != nil && material.ArchiveMember() != ""
	var fingerprint string
	var validate func(context.Context) error
	if archive {
		// The catalog owns the physical original. Each query owns a separate
		// selected member; changing that selector is not a source-generation
		// change and must not invalidate healthy sibling queries.
		if err := material.Validate(contextFromBus(ctx), material.Preview()); err != nil {
			return err
		}
		identity, err := filegeneration.FromPath(material.SourcePath())
		if err != nil {
			return err
		}
		original, err := filepath.EvalSymlinks(material.SourcePath())
		if err != nil {
			return err
		}
		fingerprint = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(original+"\x00"+identity.CacheToken())))
		validate = material.ValidateOriginalSource
	} else if tracequery.IsPacketView(p.View) {
		// The scheduler version probe admits text only. Bind the same
		// generation as the native packet reader, independent of selector.
		v, err := tracequery.CapturePacketSourceVersion(contextFromBus(ctx), path)
		if err != nil {
			return err
		}
		fingerprint = v.Fingerprint()
		validate = func(c context.Context) error {
			if material != nil {
				if err := material.Validate(c, material.Preview()); err != nil {
					return err
				}
			}
			return v.Validate(c)
		}
	} else {
		v, err := tracequery.CaptureTraceSourceVersionContext(contextFromBus(ctx), path)
		if err != nil {
			return err
		}
		fingerprint = v.Fingerprint()
		validate = func(c context.Context) error {
			if material != nil {
				if err := material.Validate(c, material.Preview()); err != nil {
					return err
				}
			}
			return v.ValidateContext(c, path)
		}
	}
	for i := range tickets {
		t := &tickets[i]
		if err := t.catalog.BindSource(contextFromBus(ctx), t.artifact.ID, fingerprint, validate); err != nil {
			return err
		}
		plan, err := traceCatalogQueryPlan(p, t.raw, t.artifact.ID)
		if err != nil {
			return err
		}
		if !t.fixedPlan {
			q, err := t.catalog.RegisterPlannedQuery(contextFromBus(ctx), plan)
			if err != nil {
				return err
			}
			t.queryID = q.ID
		}
		t.executedParameters = plan.Parameters
		if archive {
			// Even automatic unique selection discloses the actual member, while
			// its original unselected plan remains distinct navigation intent.
			t.executedParameters = traceCatalogMemberParams(t.executedParameters, material.ArchiveMember())
		}
		t.revision = fingerprint
	}
	return nil
}

func traceCatalogFinishQuery(ctx *types.BusContext, tickets []traceCatalogQueryTicket, out *types.ToolResult, executeErr error) {
	if out == nil {
		return
	}
	for _, t := range tickets {
		completion := tracecatalog.Completion{Outcome: tracecatalog.OutcomeSuccess, SourceRevision: t.revision, RawRef: out.RawRef, ExecutedParameters: t.executedParameters}
		if out.EnumerationAuthority != nil {
			completion.Truncated = out.EnumerationAuthority.Status == "incomplete"
		}
		for _, record := range out.Observations {
			if completion.PayloadRef == "" {
				completion.PayloadRef = record.SourceRef.PayloadRef
			}
		}
		// Zero is an executed result of this exact view, never an empty
		// preview or one empty component of a wider/composite query.
		if q, ok := t.catalog.Query(t.queryID); ok && !completion.Truncated &&
			traceCatalogNativeQueryEmpty(q.View, out.Observations) {
			completion.Outcome = tracecatalog.OutcomeEmpty
		}
		if out.TraceViewCancellation != nil || errors.Is(executeErr, context.Canceled) || contextFromBus(ctx).Err() != nil {
			completion.Outcome = tracecatalog.OutcomeCanceled
			completion.Error = &tracecatalog.Issue{Code: "query_canceled", Path: t.artifact.Path, Message: "Query was canceled; available partial results do not prove completion."}
		}
		if !out.Success || executeErr != nil {
			if completion.Outcome != tracecatalog.OutcomeCanceled {
				completion.Outcome = tracecatalog.OutcomeFailure
			}
			code := "query_failed"
			if out.Repair != nil && out.Repair.Code != "" {
				code = out.Repair.Code
			}
			message := out.Summary
			if len(message) > tracecatalog.MaxTextBytes {
				message = message[:tracecatalog.MaxTextBytes-3]
				for !utf8.ValidString(message) {
					message = message[:len(message)-1]
				}
				message += "..."
			}
			completion.Error = &tracecatalog.Issue{Code: code, Path: t.artifact.Path, Message: message}
		}
		var currentErr error
		if !t.admissionFailed {
			_, currentErr = t.catalog.Resolve(contextFromBus(ctx), t.artifact.ID)
		}
		if currentErr != nil && contextFromBus(ctx).Err() == nil {
			completion.Outcome = tracecatalog.OutcomeStale
			completion.Error = &tracecatalog.Issue{Code: "source_changed", Path: t.artifact.Path, Message: currentErr.Error()}
		}
		completed, completionErr := t.catalog.Complete(contextFromBus(ctx), t.queryID, completion)
		if completionErr == nil && len(completed.Attempts) > 0 {
			t.catalog.CaptureExportReferences(contextFromBus(ctx), completed.ID, completed.Attempts[len(completed.Attempts)-1].ID, ctxWorkDir(ctx))
		}
		if completionErr != nil {
			out.Summary += "\nCapture index update failed: " + completionErr.Error()
		}
		// Resume's current execution roster is distinct from the discovery-time
		// declared-window marker. Only a fully re-admitted reference may isolate
		// a member's preparation failure; replay/repetition cannot mint it.
		independent := completionErr == nil && currentErr == nil && !t.admissionFailed && (t.predeclared || t.resumedPlan) && len(t.catalog.Snapshot().Artifacts) > 1
		// Exact request-owned comparison inputs retain a failed/stale side
		// without terminating the other side. JSON snapshots cannot mint it.
		independent = independent || t.catalog.IndependentInput(t.artifact.ID) && contextFromBus(ctx).Err() == nil && (completionErr == nil || errors.Is(completionErr, tracecatalog.ErrStale))
		if independent && !out.Success && out.Repair != nil && out.Repair.Metadata["stage"] == "trace_input_admission" && out.Repair.Metadata["status"] == types.ToolRepairStatusActionRequired &&
			!strings.HasSuffix(strings.ToLower(t.artifact.Path), ".tracebundle.json") {
			out.TraceCatalogIndependentFailure = true
		}
		if _, err := saveTraceCatalogAfterAttempt(ctx, t.catalog); err != nil {
			out.Summary += "\nCapture index persistence failed: " + err.Error()
		}
	}
}

// Use only existing typed native completeness/count signals. Other views stay
// successful-but-unclassified until they have their own precise zero receipt.
// Failure, cancellation and stale-source precedence remains at the caller.
func traceCatalogNativeQueryEmpty(view string, records []types.ObservationRecord) bool {
	matched := 0
	for _, record := range records {
		switch view {
		case "resource_stack":
			if stack, ok := DecodeTraceResourceStack(record); ok {
				if stack.Status != "available" || stack.MatchedEvents != 0 {
					return false
				}
				matched++
			}
		case "event_search":
			if record.EventSearchInventory == nil {
				continue
			}
			if !types.IsValidTraceEventSearchInventoryRecord(record) {
				return false
			}
			i := record.EventSearchInventory
			if !i.Coverage.ScopeComplete || !i.Coverage.EnumerationComplete || !i.RowsComplete ||
				i.Coverage.MatchedTotal != 0 || i.Coverage.Emitted != 0 {
				return false
			}
			matched++
		default:
			return false
		}
	}
	return matched == 1
}
