package types

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/hanchaoqun/codrax/internal/attachment"
	"github.com/hanchaoqun/codrax/internal/filegeneration"
)

const PreparedFrameMeasurementMemo = "prepared_frame_measurement"

// RuntimeMeasurementPairRef holds immutable producer data and run-local source
// receipts. Go value copies are safe; JSON/history cannot recreate authority.
type RuntimeMeasurementPairRef struct {
	report     string
	owner      *MutableState
	generation *traceSourceReadGeneration
	replay     [2]TraceQueryWindowReplayRef
	material   [2]*attachment.TraceMaterial
	// Preserve producer-private coverage through the report's JSON copy-out.
	// These decoded values are never exposed or reconstructed from JSON.
	publications      [2][]RuntimeMeasurementPublication
	comparisonResults [2]*ToolResult
	selectedFrames    *TraceFramePair
}

// WithSelectedFrames records the frame catalog producer's selection alongside
// the current, independently revalidatable native measurements.
func (r RuntimeMeasurementPairRef) WithSelectedFrames(frames TraceFramePair) RuntimeMeasurementPairRef {
	r.selectedFrames = &frames
	return r
}

// FrameBundleReplays carries only the producer-approved views and their
// replay receipts. A consumer must still resolve the current source version.
func (r RuntimeMeasurementPairRef) FrameBundleReplays() []ToolResult {
	var out []ToolResult
	for _, child := range r.comparisonResults {
		if child != nil && len(child.TraceFrameBundleCoveredViews) > 0 {
			out = append(out, ToolResult{RawRef: child.RawRef, TraceQueryWindowReplay: child.TraceQueryWindowReplay,
				TraceFrameBundleCoveredViews: append([]string(nil), child.TraceFrameBundleCoveredViews...)})
		}
	}
	return out
}

// WithFrameProjectionEvidence gives the reader's projection the same sealed
// frame evidence as the comparison. Do not add an investigation, a ranking
// vote or a new measurement publication to the shared ledger.
func (input ObservationLedgerInput) WithFrameProjectionEvidence() ObservationLedgerInput {
	if input.RequestModel == nil || input.runtimeMeasurementPairConsumer == nil {
		return input
	}
	pair, ok := input.RequestModel.RequestedTraceFramePair()
	if !ok {
		return input
	}
	prepared, ok := input.runtimeMeasurementPairConsumer.ToolResultMemo(PreparedFrameMeasurementMemo, "window_stats")
	if !ok {
		return input
	}
	sides := input.RequestModel.RuntimeArtifactScopeProfile.Comparison.Sides()
	account := func(result ToolResult, side int) bool {
		anchor := [2]TraceFrameAnchor{pair.Baseline, pair.Current}[side]
		for _, row := range result.Observations {
			for _, m := range row.TraceComparisonMeasurements {
				if m.Metric != "frame.window_duration" || !matchesFrameStateAccount(anchor, m) {
					continue
				}
				source, _ := runtimeMeasurementOriginalSourceReplay(input, result, row.SourceRef)
				return RuntimeArtifactComparisonPathEqual(source, sides[side].Path, input.RepoRoot) &&
					input.runtimeMeasurementPairConsumer.CurrentNativeTracePublication(result)
			}
		}
		return false
	}
	for i, child := range prepared.RuntimeMeasurementPair.comparisonResults {
		if child == nil || !slices.Contains(child.TraceFrameBundleCoveredViews, "window_stats") || !account(*child, i) {
			continue
		}
		matches := func(result ToolResult) bool {
			// A second projection may recognize its own display copy. Check
			// the same producer and full seal again, without ever publishing
			// this local copy or removing the filter from the ledger.
			if result.frameWindowStatsOnly {
				if result.TraceQueryWindowReplay.currentRows != child.TraceQueryWindowReplay.currentRows {
					return false
				}
				result.frameWindowStatsOnly = false
			}
			// A wake chain or blocking query can also carry a complete
			// target-state partition, but lacks the window's work inventory.
			var query struct {
				View string `json:"view"`
			}
			covered := slices.Contains(result.TraceFrameBundleCoveredViews, "window_stats") ||
				json.Unmarshal([]byte(result.TraceQueryWindowReplay.params), &query) == nil && query.View == "window_stats"
			return covered && account(result, i)
		}
		if !slices.ContainsFunc(input.ToolResults, matches) && !slices.ContainsFunc(input.SystemTraceSupplementResults, matches) {
			display := *child
			display.frameWindowStatsOnly = true
			input.ToolResults = append(slices.Clip(input.ToolResults), display)
		}
	}
	return input
}

// NativeMeasurementPairSide is an internal producer input, not a model schema.
type NativeMeasurementPairSide struct {
	Request  json.RawMessage
	Result   ToolResult
	Material *attachment.TraceMaterial
}

type RuntimeMeasurementPairSideReport struct {
	Role           string                                `json:"role"`
	Request        json.RawMessage                       `json:"request,omitempty"`
	Status         string                                `json:"status"`
	Detail         string                                `json:"detail,omitempty"`
	Generation     string                                `json:"source_generation,omitempty"`
	Device         string                                `json:"device"`
	Workload       string                                `json:"workload"`
	SourceMetadata []attachment.TraceSourceMetadataField `json:"source_metadata,omitempty"`
	Publications   []RuntimeMeasurementPublication       `json:"publications,omitempty"`
	ProducerStates []RuntimeMeasurementPairProducerState `json:"producer_states,omitempty"`
}

type RuntimeMeasurementPairProducerState struct {
	ObservationID string `json:"observation_id"`
	Predicate     string `json:"predicate"`
	State         string `json:"state"`
}

type RuntimeMeasurementPairReport struct {
	ID       string                              `json:"id"`
	Sides    [2]RuntimeMeasurementPairSideReport `json:"sides"`
	Boundary string                              `json:"boundary"`
}

// NewNativeMeasurementPair retains only publications independently accepted by
// the existing native decoder. Values, unknowns and per-view rulers are never
// read back from formatted text or synthesized from the other side.
func NewNativeMeasurementPair(owner *MutableState, sides [2]NativeMeasurementPairSide) RuntimeMeasurementPairRef {
	ref := RuntimeMeasurementPairRef{owner: owner}
	if owner != nil {
		owner.mu.RLock()
		ref.generation = owner.traceSourceReadGeneration
		owner.mu.RUnlock()
	}
	report := RuntimeMeasurementPairReport{Boundary: "两侧独立取数；来源、窗口、单位、分母和覆盖分别保留。设备未知、负载未知不由名称推断；并列展示不证明可比性、同一时钟、差值或因果。"}
	for i, input := range sides {
		side := &report.Sides[i]
		side.Role = []string{"baseline", "current"}[i]
		side.Device, side.Workload = "设备未知", "负载未知"
		// Preparation context remains useful for failed/unexecuted queries, but
		// carries no publication, no-data or investigation-completion authority.
		ref.material[i] = input.Material
		if input.Material != nil {
			if fields, err := input.Material.SourceMetadata(context.Background()); err == nil {
				side.SourceMetadata = fields
				side.Device, side.Workload, _ = runtimeMeasurementMetadataLabels(fields)
				if identity, err := filegeneration.FromPath(input.Material.SourcePath()); err == nil {
					side.Generation = identity.CacheToken()
				}
			}
		}
		side.Request = append(json.RawMessage(nil), input.Request...)
		side.Status = "not_requested"
		if len(input.Request) == 0 {
			if owner != nil {
				if request := owner.RequestModel(); request != nil && request.RuntimeArtifactScopeProfile != nil && request.RuntimeArtifactScopeProfile.Comparison.Valid() {
					side.Status = "not_executed"
				}
			}
			continue
		}
		side.Status, side.Detail = "failed", input.Result.Summary
		if input.Result.TraceViewCancellation != nil {
			side.Status = "cancelled"
			continue
		}
		if !input.Result.Success || input.Result.ToolName != "trace_query" || input.Result.ReusedFromRunMemo {
			continue
		}
		if _, ok := nativeFactCurrentPublication(owner, input.Result); ok {
			child := input.Result
			ref.comparisonResults[i] = &child
		}
		side.Status, side.Detail = "unavailable", "查询完成，但没有可绑定的原生测量表；不是值为0。"
		for _, record := range input.Result.Observations {
			if publication, ok := DecodeRuntimeMeasurementPublication(record); ok {
				side.Publications = append(side.Publications, publication)
				side.ProducerStates = append(side.ProducerStates, RuntimeMeasurementPairProducerState{record.ID, record.Predicate, record.Object})
			}
		}
		if len(side.Publications) == 0 {
			continue
		}
		ref.publications[i] = side.Publications
		side.Status, side.Detail = "available", "原生表保留各自单位、分母、区间、未知和省略；没有记录不等于量值为0。"
		allUnavailable := true
		for _, state := range side.ProducerStates {
			if state.State != "unavailable" {
				allUnavailable = false
			}
		}
		if allUnavailable {
			side.Status, side.Detail = "unavailable", "查询完成，但生产者明确量测不可用；保留其空表和缺测说明，不补0。"
		}
		ref.replay[i], ref.material[i] = input.Result.TraceQueryWindowReplay, input.Material
		if ref.replay[i].source.generation == nil {
			// Some statistics views need their original physical-source replay
			// fallback. Preserve the independent prepared/native provenance too;
			// replacing the whole receipt would erase its display identity.
			fallback := input.Result.TraceStatistics.replay
			fallback.preparedSource = ref.replay[i].preparedSource
			fallback.nativeNavigation = ref.replay[i].nativeNavigation
			ref.replay[i] = fallback
		}
		side.Generation = ref.replay[i].source.identity.CacheToken()
		if input.Material != nil {
			if identity, err := filegeneration.FromPath(input.Material.SourcePath()); err == nil {
				side.Generation = identity.CacheToken()
			}
		}
	}
	raw, _ := json.Marshal(report)
	digest := sha256.Sum256(raw)
	report.ID = "trace_measurement_pair:" + hex.EncodeToString(digest[:12])
	raw, _ = json.Marshal(report)
	ref.report = string(raw)
	return ref
}

// Report is a fresh copy for audit output. State revalidation never mutates the
// original report; one replaced source invalidates only that side's tables.
func (r RuntimeMeasurementPairRef) Report() (RuntimeMeasurementPairReport, bool) {
	return r.reportFor(r.owner)
}

func (r RuntimeMeasurementPairRef) reportFor(consumer *MutableState) (RuntimeMeasurementPairReport, bool) {
	var report RuntimeMeasurementPairReport
	if r.report == "" || json.Unmarshal([]byte(r.report), &report) != nil {
		return report, false
	}
	for i := range report.Sides {
		side := &report.Sides[i]
		if len(side.Publications) == 0 && r.material[i] == nil {
			continue
		}
		current := consumer != nil && r.generation != nil
		if current {
			consumer.mu.RLock()
			current = consumer.traceSourceReadGeneration == r.generation
			consumer.mu.RUnlock()
		}
		if current && r.material[i] == nil {
			_, _, current = consumer.ResolveTraceQueryWindowReplay(r.replay[i])
		}
		if current && r.material[i] != nil {
			current = r.material[i].Validate(context.Background(), r.material[i].Preview()) == nil
			for _, publication := range side.Publications {
				current = current && r.material[i].OwnsQueryArtifact(publication.Source.Path)
			}
		}
		if !current {
			side.Status, side.Detail, side.Publications = "stale", "来源或本轮代次已变化，旧测量不再作为当前值；另一侧独立保留。", nil
			side.SourceMetadata, side.Device, side.Workload = nil, "设备未知", "负载未知"
			continue
		}
		// report and publications were minted together. Copy each full table
		// only after source/epoch validation; no returned slice aliases the
		// retained producer value, including its private coverage scope.
		for j, publication := range r.publications[i] {
			side.Publications[j].rawFacts = publication.rawFacts
			side.Publications[j].queryWindowEnd = publication.queryWindowEnd
			for k, table := range publication.Tables {
				side.Publications[j].Tables[k] = table.Clone()
			}
		}
	}
	return report, true
}

func buildRuntimeMeasurementPairPublications(input ObservationLedgerInput) []RuntimeMeasurementPublication {
	var out []RuntimeMeasurementPublication
	sharedCatalog, _, _ := runtimeMeasurementComparisonCatalog(input)
	for _, group := range [][]ToolResult{input.ToolResults, input.SystemTraceSupplementResults} {
		for _, result := range group {
			if result.ToolName != "trace_query" {
				continue
			}
			report, ok := result.RuntimeMeasurementPair.reportFor(input.runtimeMeasurementPairConsumer)
			if !ok {
				continue
			}
			status := RuntimeMeasurementTable{ObservationID: report.ID, View: RuntimeMeasurementSummary, Label: "两份采集的独立取数状态", DefaultPresentation: true,
				Columns: []string{"角色", "状态", "本侧查询请求", "来源/代次", "原生测量引用与实际窗口", "原件背景信息", "单位、分母与覆盖"}, Notes: []string{report.Boundary, "角色和本侧窗口来自查询选择；不另授予原始用户问题中的逐源窗口绑定。失败/取消/未请求不能补0。完整原生值在各侧独立表中。"}}
			if input.RequestModel != nil && input.RequestModel.RuntimeArtifactScopeProfile != nil && input.RequestModel.RuntimeArtifactScopeProfile.Comparison != nil {
				status.Notes[1] = "每侧实际原始来源分别校验；只约束本侧明确指定的窗口，未指定不补造端点。失败/取消/未执行不能补0。完整原生值在各侧独立表中。"
			}
			for sideIndex, side := range report.Sides {
				var references, sources []string
				if len(side.Publications) == 0 && len(side.SourceMetadata) > 0 {
					if material := result.RuntimeMeasurementPair.material[sideIndex]; material != nil {
						sources = append(sources, material.SourcePath()+" @"+side.Generation)
					}
				}
				for _, publication := range side.Publications {
					start, end, known := TraceObservationContinuousQueryWindow(publication.Source)
					original := ""
					if material := result.RuntimeMeasurementPair.material[sideIndex]; material != nil {
						original = runtimeMeasurementBoundOriginalSource(input, material, material.SourcePath())
					} else {
						original = runtimeMeasurementNativeOriginal(input, result.RuntimeMeasurementPair.replay[sideIndex].source)
					}
					var requested *RuntimeArtifactScopeProfile
					if input.RequestModel != nil {
						requested = input.RequestModel.RuntimeArtifactScopeProfile
					}
					if requested != nil && requested.Comparison != nil {
						if !RuntimeArtifactComparisonPathEqual(requested.Comparison.Sides()[sideIndex].Path, original, input.RepoRoot) {
							side.Status, side.Detail = "outside_requested_source_window", "实际来源和窗口不匹配本侧已接受的用户范围；保留状态，不作为请求量测。"
							continue
						}
						var bound bool
						requested, bound = RuntimeArtifactDisplayScopeForOriginal(requested, original, input.RepoRoot)
						if !bound {
							continue
						}
					}
					if requested.HasExplicitTimeWindows() && known && !requested.ContainsExplicitTimeWindow(start, end) {
						side.Status, side.Detail = "outside_requested_window", "实际查询不在已接受的用户窗口中；保留取数状态，不作为该窗口测量。"
						continue
					}
					ruler := "连续窗口未知"
					if known {
						ruler = newRuntimeMeasurementSourceWindow(publication.Source, publication.queryWindowEnd).format("zh")
					}
					references = append(references, publication.ObservationID+" "+ruler)
					sources = append(sources, publication.Source.Path+" @"+side.Generation)
					origin := ObservationRecord{Origin: AnswerEvidenceOriginRuntimeArtifact, SourceRef: publication.Source}
					for i, table := range publication.Tables {
						publication.Tables[i] = qualifyRuntimeMeasurementNativeDisplay(table, publication.Source, original != "", requested)
					}
					if !runtimeMeasurementCoverageSourceAllowed(origin, input) {
						for i := range publication.Tables {
							publication.Tables[i].coverageScope = nil
						}
					}
					if requested.HasExplicitTimeWindows() && !known {
						for i, table := range publication.Tables {
							publication.Tables[i] = runtimeMeasurementUnverifiedWindowTable(table)
						}
					}
					qualifyRuntimeMeasurementFactIdentity(&publication, original, result.RuntimeMeasurementPair.replay[sideIndex])
					qualifyRuntimeRawFactPublication(&publication, original != "")
					// reportFor already revalidated the private source/epoch and
					// restored these producer publications. Reuse exactly the
					// same display admission as a fresh standalone query, never
					// infer a producer from table shape or the public pair status.
					predicate, matches := "", 0
					for _, state := range side.ProducerStates {
						if state.ObservationID == publication.ObservationID {
							predicate, matches = state.Predicate, matches+1
						}
					}
					// Dedicated domains keep their pre-existing pair display and
					// selector rules; this fills only the ordinary measurement lane.
					if matches == 1 && nativeMeasurementGenericDisplayPredicate(predicate) {
						qualifyCurrentNativeMeasurementDisplay(&publication, predicate, original, result.RuntimeMeasurementPair.replay[sideIndex], requested, false)
					}
					publication.sourcePresentation = runtimeMeasurementQuerySourcePresentation(input, publication.Source, original, result.RuntimeMeasurementPair.replay[sideIndex])
					if p := publication.sourcePresentation; p != nil && p.roleBasis == "" {
						p.role, p.roleBasis = side.Role, "query_side"
					}
					out = append(out, publication)
				}
				metadata := runtimeMeasurementMetadataContext(side.SourceMetadata)
				status.Rows = append(status.Rows, []string{side.Role, side.Status, string(side.Request), strings.Join(sources, "; "), strings.Join(references, "; "), metadata, side.Detail})
			}
			if sharedCatalog == nil {
				sealRuntimeRawFactTable(&status)
				out = append(out, RuntimeMeasurementPublication{Version: 1, ObservationID: report.ID, Tables: []RuntimeMeasurementTable{status},
					sourcePresentation: &runtimeMeasurementSourcePresentation{}})
			}
		}
	}
	return out
}
