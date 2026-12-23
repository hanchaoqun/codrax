package tool

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/hanchaoqun/codrax/internal/types"
)

// Keep the emitter's strict failure and any higher-priority repair intact.
func withPlanDecodeRepair(res types.ToolResult, retErr error, raw []byte, dst any, err error, reminder string) (types.ToolResult, error) {
	if res.Repair == nil {
		repair := planStringArrayRepair(err, dst)
		var mismatch *json.UnmarshalTypeError
		if repair != nil || (errors.As(err, &mismatch) && (mismatch.Value == "object" || mismatch.Value == "array")) {
			note, paths, syntax := strictDecodeShapeDiagnostics(raw, dst, true)
			if repair == nil && len(paths) > 0 {
				repair = &types.ToolRepair{Code: "tool_param_container_shape", Hint: "Use the listed native JSON shapes and preserve all intended entries"}
			}
			if repair != nil {
				repair.Fields = appendUniqueStrings(repair.Fields, paths...)
				repair.Hint += syntax
				res.Repair = repair
				res.Summary += ". " + repair.Hint + note
				retErr = fmt.Errorf("%w. %s%s", retErr, repair.Hint, note)
			}
		}
	}
	res.Summary += ". " + reminder
	pack := planRepairPackFromToolRepair(res.ToolName, "strict_decode_failed", res.Summary, res.Repair)
	return attachPlanRepairPack(res, pack), retErr
}

// encoding/json reports type string for a bad []string element, and
// []string for a bad carrier. Recover the declared field from the actual
// decoder type; never infer it from the value or coerce the submission.
func planStringArrayRepair(err error, dst any) *types.ToolRepair {
	var mismatch *json.UnmarshalTypeError
	if !errors.As(err, &mismatch) || mismatch.Field == "" {
		return nil
	}
	t := reflect.TypeOf(dst)
	path := "$"
	for _, field := range strings.Split(mismatch.Field, ".") {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
			if t.Kind() == reflect.Slice {
				path += "[]"
			}
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return nil
		}
		// Some Go versions name promoted fields' embedding structs in
		// the decoder path. Untagged embeddings are not JSON objects.
		if f, ok := t.FieldByName(field); ok && f.Anonymous && f.Tag.Get("json") == "" {
			t = f.Type
			continue
		}
		t = strictDecodeStructJSONFields(t)[field]
		if t == nil {
			return nil
		}
		path += "." + field
	}
	if t != reflect.TypeOf([]string{}) {
		return nil
	}
	part := "whole field"
	if mismatch.Type == t.Elem() {
		part = "array element"
	} else if mismatch.Type != t {
		return nil
	}
	advice := "; keep every intended entry and quote each string, including numeric text"
	switch path {
	case "$.verification_probes[].expected_stdout", "$.changes[].verification_probes[].expected_stdout":
		advice = ". " + types.VerificationProbeExpectedStdoutTeaching
	}
	return &types.ToolRepair{
		Code:   "plan_string_array_shape",
		Fields: []string{path},
		Hint:   path + " must be a native JSON array of strings. Invalid " + part + advice,
	}
}

const (
	planRepairToolCode    = types.PlanRepairToolCode
	planRepairMetadataKey = types.PlanRepairMetadataKey
	planRepairSummaryTag  = "PLAN_REPAIR_PACK:"
)

func rejectPlanToolResult(toolName, summary string, pack *types.PlanRepairPack) types.ToolResult {
	res := types.ToolResult{
		ToolName:  toolName,
		Success:   false,
		Summary:   strings.TrimSpace(summary),
		Timestamp: time.Now(),
	}
	return attachPlanRepairPack(res, pack)
}

func attachPlanRepairPack(res types.ToolResult, pack *types.PlanRepairPack) types.ToolResult {
	if pack == nil {
		return res
	}
	normalized := types.NormalizePlanRepairPack(*pack)
	if strings.TrimSpace(normalized.ReasonCode) == "" {
		return res
	}
	if strings.TrimSpace(normalized.ToolName) == "" {
		normalized.ToolName = res.ToolName
	}
	encoded := types.PlanRepairPackJSON(normalized)
	if encoded == "" {
		return res
	}
	if res.Repair == nil {
		res.Repair = &types.ToolRepair{}
	}
	res.Repair.Code = planRepairToolCode
	if res.Repair.Hint == "" {
		res.Repair.Hint = "Use the plan_repair_pack metadata as the bounded typed repair input for the next plan emit. Do not infer hard routing from prose."
	}
	res.Repair.Fields = appendUniqueStrings(res.Repair.Fields, normalized.FailingFieldPaths...)
	for _, p := range normalized.FailingPaths {
		res.Repair.Targets = append(res.Repair.Targets, types.ToolRepairTarget{File: p, Action: "repair_plan_emit"})
	}
	if res.Repair.Metadata == nil {
		res.Repair.Metadata = map[string]string{}
	}
	res.Repair.Metadata[planRepairMetadataKey] = encoded
	res.Repair.Metadata["reason_code"] = normalized.ReasonCode
	res.Repair = attachToolJSONSurfaceMetadata(res.ToolName, res.Repair)
	if res.Summary != "" && !strings.Contains(res.Summary, planRepairSummaryTag) {
		res.Summary += "\n" + planRepairSummaryTag + encoded
	}
	return res
}

func planRepairPackFromToolRepair(toolName, reasonCode, message string, repair *types.ToolRepair) *types.PlanRepairPack {
	pack := &types.PlanRepairPack{
		ToolName:          toolName,
		ReasonCode:        reasonCode,
		Message:           message,
		FailingFieldPaths: append([]string(nil), repairFields(repair)...),
		RetryInstruction:  repairHint(repair),
		Metadata:          map[string]string{},
	}
	if repair != nil {
		if repair.Code != "" {
			pack.Metadata["tool_repair_code"] = repair.Code
		}
		for k, v := range repair.Metadata {
			pack.Metadata[k] = v
		}
	}
	normalized := types.NormalizePlanRepairPack(*pack)
	return &normalized
}

func planRepairPackFromStructuredEditDiagnostic(toolName, message string, diagnostic structuredEditDiagnostic) *types.PlanRepairPack {
	reason := strings.TrimSpace(diagnostic.ReasonCode)
	if reason == "" {
		reason = "structured_edit_rejected"
	}
	failingFields := []string{"$.changes[].edits"}
	if reason == "multiline_old_text_requires_end_line" {
		failingFields = []string{"$.changes[].edits[].end_line"}
	}
	pack := &types.PlanRepairPack{
		ToolName:          toolName,
		ReasonCode:        reason,
		Message:           message,
		FailingFieldPaths: failingFields,
		FailingPaths:      []string{diagnostic.Path},
		RetryInstruction:  diagnostic.RetryInstruction,
		CurrentBytes: []types.PlanRepairCurrentBytes{{
			Path:             diagnostic.Path,
			EditIndex:        diagnostic.EditIndex,
			FileLineCount:    diagnostic.FileLineCount,
			StartLine:        diagnostic.StartLine,
			EndLine:          diagnostic.EndLine,
			SuggestedEndLine: diagnostic.SuggestedEndLine,
			AnchorLine:       diagnostic.AnchorLine,
			CurrentBytes:     diagnostic.CurrentBytes,
			SuppliedOldText:  diagnostic.SuppliedOldText,
			ExpectedOldText:  diagnostic.ExpectedOldText,
			CurrentByteLen:   diagnostic.CurrentByteLen,
			SuppliedByteLen:  diagnostic.SuppliedByteLen,
			SafeEditKinds:    append([]string(nil), diagnostic.SafeEditKinds...),
			RelocationCandidates: append([]types.PlanRepairRelocationCandidate(nil),
				diagnostic.RelocationCandidates...),
		}},
	}
	normalized := types.NormalizePlanRepairPack(*pack)
	return &normalized
}

func planRepairPackFromReason(toolName, reasonCode, message string, fields []string, paths []string) *types.PlanRepairPack {
	pack := &types.PlanRepairPack{
		ToolName:          toolName,
		ReasonCode:        reasonCode,
		Message:           message,
		FailingFieldPaths: append([]string(nil), fields...),
		FailingPaths:      append([]string(nil), paths...),
	}
	normalized := types.NormalizePlanRepairPack(*pack)
	return &normalized
}

func planRepairPackWithEnums(toolName, reasonCode, message string, fields []string, enums map[string][]string) *types.PlanRepairPack {
	pack := planRepairPackFromReason(toolName, reasonCode, message, fields, nil)
	if pack == nil {
		return nil
	}
	pack.AcceptedEnums = enums
	normalized := types.NormalizePlanRepairPack(*pack)
	return &normalized
}

func repairFields(repair *types.ToolRepair) []string {
	if repair == nil {
		return nil
	}
	return append([]string(nil), repair.Fields...)
}

func repairHint(repair *types.ToolRepair) string {
	if repair == nil {
		return ""
	}
	return repair.Hint
}

func appendUniqueStrings(base []string, add ...string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(base)+len(add))
	for _, s := range append(append([]string(nil), base...), add...) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func planRepairPackFromMetadataJSON(raw string) (types.PlanRepairPack, bool) {
	return types.PlanRepairPackFromJSON(raw)
}
