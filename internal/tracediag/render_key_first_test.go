package tracediag

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
)

func TestRenderStepBodyWindowStatsKeyFirstSurvivesSmallLineCap(t *testing.T) {
	step := &Step{View: "window_stats", effMaxLines: 7}
	res := &tracequery.Result{
		View: "window_stats",
		Caveats: []string{
			"typed completeness caveat must precede ordinary detail",
		},
		Compactions: []tracequery.ViewCompaction{{
			View: "window_stats", Dimension: "rows", Total: 20, Emitted: 8,
			LastEmittedTs: 5.007, LastEmittedLine: 700,
		}},
		WindowStats: &tracequery.WindowStats{
			Window: tracequery.TimeWindow{StartTs: 5, EndTs: 5.007},
			WakeupTargetCPUIntegrity: &tracequery.WakeupTargetCPUIntegritySummary{
				Status:        tracequery.WakeupTargetCPUIntegritySuspectedDegradedAllZero,
				ObservedCount: 1697, ZeroCount: 1697, EmitterCPUCount: 6,
			},
			SchedulerHeadCoverage: &tracequery.SchedulerHeadCoverage{
				Status: "unknown", BoundaryTs: 5, Reason: "missing pre-window checkpoint",
				MissingCPUCount: 1, MissingCPUs: []int{7},
				MissingThreadCount: 1, MissingThreadPIDs: []int{100},
			},
			CounterQuality: &tracequery.TraceCounterQualitySummary{
				Rows: 12, ValidIdentityRows: 10, NumericRows: 9, InvalidRows: 2,
				NonNumericRows: 1, DerivedInvalidSeries: 1, TotalSeries: 4,
				TotalSeriesStatus: "exact", PublishedSeries: 2, SuppressedSeries: 1,
				TruncatedSeries: 1, SeriesBudget: 3, SeriesBudgetExceeded: true,
				OverflowRows: 2, BaselinePolicy: "first_numeric", UnitPolicy: "verbatim",
			},
			StorageLatencyByLayer: []tracequery.StorageLatencySummary{{
				Layer: "block", Count: 6, PairedCount: 2, UnpairedStartCount: 1,
				UnpairedDoneCount: 1, AmbiguousCohortCount: 1, PairingSuppressedCount: 2,
			}},
			WorkqueueActivity: []tracequery.WorkqueueActivity{{
				Count: 3, PairedCount: 1, UnpairedStartCount: 1,
				AmbiguousCohortCount: 1, PairingSuppressedCount: 1,
			}},
			CPU: []tracequery.CPUStats{{
				CPU: 7, BusyMs: 6.5,
				FrequencyResidency: []tracequery.CPUFrequencyResidency{
					{Frequency: 400000, DurationMs: 1},
					{Frequency: 800000, DurationMs: 2},
					{Frequency: 1600000, DurationMs: 3},
				},
			}},
		},
	}

	body := renderStepBody(step, stepOutcome{result: res})
	report := strings.Join(body.lines, "\n")
	for _, want := range []string{
		"engine_diagnostics(引擎原文去重账目): caveats=1 compactions=1",
		"key_first.completeness window_stats: status=unknown",
		"wakeup_target_cpu_integrity={status=suspected_degraded_all_zero observed=1697 zero=1697 emitter_cpus=6 authority=advisory_only raw_rows=preserved placement_conclusion=withheld_when_suspected}",
		"key_first.counter_quality window_stats: rows=12",
		"key_first.pairing window_stats: storage={groups=1 paired=2 unpaired_start=1 unpaired_done=1 ambiguous=1 suppressed=2}",
		"engine_caveat source=result",
		"引擎截断记录: source=result view=window_stats",
	} {
		if !strings.Contains(report, want) {
			t.Fatalf("small-cap report missing %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "frequency_residency") || strings.Contains(report, "1600000") {
		t.Fatalf("bulk CPU residency displaced key-first fields:\n%s", report)
	}
	if strings.Count(report, "wakeup_target_cpu_integrity") != 1 {
		t.Fatalf("target_cpu integrity must render exactly once through key-first policy:\n%s", report)
	}
	if len(body.lines) != step.EffectiveMaxLines() || body.total <= len(body.lines) {
		t.Fatalf("cap accounting lines=%d total=%d cap=%d", len(body.lines), body.total, step.EffectiveMaxLines())
	}
}

func TestRenderStepBodyRootCapabilityAndSplitKeyFirst(t *testing.T) {
	step := &Step{View: "root_cause_rank", effMaxLines: 4}
	res := &tracequery.Result{
		View:    "root_cause_rank",
		Caveats: []string{"root caveat stays ahead of ordinary rank detail"},
		RootCauseRank: &tracequery.RootCauseRankResult{
			Items: []tracequery.RootCauseRankItem{{
				Rank: 1, Type: "priority_inversion_candidate", Summary: "ordinary rank detail must be capped",
				GatedCapabilitySource: "freq_only", GatedClusterTopology: "keyed_rail",
				SupplyFoldBasis: &tracequery.SupplyFoldBasis{
					KnownMs: 1.2, UnknownMs: 0.1, CapabilitySource: "freq_only",
					ClusterTopologySource: "keyed_rail",
					CapabilitySplitAudit:  "cpu2↔cpu3 @5.001000 判定臂=mid_stream_divergence",
				},
			}},
		},
	}

	body := renderStepBody(step, stepOutcome{result: res})
	report := strings.Join(body.lines, "\n")
	for _, want := range []string{
		"key_first.capability: carriers=2",
		`capability_source=shown=1/1["freq_only"]`,
		`cluster_topology=shown=1/1["keyed_rail"]`,
		"cpu2↔cpu3 @5.001000 判定臂=mid_stream_divergence",
		"engine_caveat source=result",
	} {
		if !strings.Contains(report, want) {
			t.Fatalf("root key-first report missing %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "ordinary rank detail must be capped") {
		t.Fatalf("ordinary rank detail displaced capability audit:\n%s", report)
	}
	if body.total <= len(body.lines) {
		t.Fatalf("fixture did not exercise truncation: lines=%d total=%d", len(body.lines), body.total)
	}
}

func TestRenderV2DiscoveryDecisionSurfacePrecedesCandidateRoster(t *testing.T) {
	spec := &WindowDiscovery{effMaxLines: 5}
	endpoint := &tracequery.WindowDiscoveryEndpointProvenance{Action: "B", SourcePath: "/customer/private/trace.systrace", Line: 10, Ts: 1, EmitterPID: 20, Name: "VerifyClass"}
	result := &tracequery.WindowDiscoveryResult{
		Complete: true, IdentityComplete: true, ParseComplete: true, ScannedLineCount: 100,
		EndpointCount: 20, ScopedEndpointCount: 2, RetainedCandidateCount: 20,
		SelectionBasis: "soft semantic selection; no causal claim",
		Families:       []tracequery.WindowDiscoveryFamilyStats{{Family: tracequery.WindowDiscoveryFamilyTraceSync, EndpointCount: 20, StartCount: 10, DoneCount: 10, CompletedPairCount: 10}},
		Windows: []tracequery.DiscoveredWindow{{
			Ordinal: 1, CandidateRank: 20, CandidateWindow: 1, Family: tracequery.WindowDiscoveryFamilyTraceSync, Kind: "exact_pair",
			StartTs: .995, EndTs: 1.005, CoreStartTs: 1, CoreEndTs: 1.001, CoreLineStart: 10, CoreLineEnd: 11,
			PairingStatus: tracequery.WindowDiscoveryPairingCompleteExact, CarryClass: tracequery.WindowDiscoveryInsidePair,
			SemanticClass: "class_verification", StartEndpoint: endpoint, EndEndpoint: &tracequery.WindowDiscoveryEndpointProvenance{Action: "E", SourcePath: endpoint.SourcePath, Line: 11, Ts: 1.001, EmitterPID: 20},
		}},
		Caveats: []string{"typed quality caveat must remain visible"},
	}
	for i := 0; i < 20; i++ {
		result.Candidates = append(result.Candidates, tracequery.WindowDiscoveryCandidate{Rank: i + 1, Family: tracequery.WindowDiscoveryFamilyTraceSync, Kind: "pairing_issue"})
	}
	body := renderV2DiscoveryBody(spec, result)
	report := strings.Join(body.lines, "\n")
	for _, want := range []string{"generated_window ordinal=1", "semantic_class=class_verification", "typed quality caveat must remain visible"} {
		if !strings.Contains(report, want) {
			t.Fatalf("small-cap discovery report lost decision surface %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "candidate rank=") {
		t.Fatalf("candidate detail displaced the discovery decision surface:\n%s", report)
	}
	if strings.Contains(report, "/customer/private/") {
		t.Fatalf("endpoint rendering leaked an absolute source path:\n%s", report)
	}
	if len(body.lines) != spec.EffectiveMaxLines() || body.total <= len(body.lines) {
		t.Fatalf("discovery cap accounting lines=%d total=%d cap=%d", len(body.lines), body.total, spec.EffectiveMaxLines())
	}
}

func TestNonEventKeyFirstTypedFieldsAreNotRepeatedByGenericWalker(t *testing.T) {
	step := &Step{View: "window_stats", effMaxLines: 100}
	res := &tracequery.Result{
		View: "window_stats",
		WindowStats: &tracequery.WindowStats{
			CounterQuality: &tracequery.TraceCounterQualitySummary{
				Rows: 1, TotalSeriesStatus: "exact", BaselinePolicy: "first", UnitPolicy: "raw",
			},
			StorageLatencyByLayer: []tracequery.StorageLatencySummary{{
				Layer: "block", Count: 2, PairedCount: 1, UnpairedDoneCount: 1,
			}},
			PerfSamples: &tracequery.PerfContext{Quality: &tracequery.PerfQualitySummary{
				InputIntegrityIssues: []tracequery.PerfValueCount{{Value: "cpu_duplicate_conflict", SampleCount: 2, Period: 2}},
				ParserCaveats: []tracequery.PerfValueCount{{
					Value: "lost_events=unknown; lost_events_status=aggregate_overflow; lost_samples=5; aux_bytes=4096", SampleCount: 2, Period: 2,
				}},
				Caveats: []string{
					"raw perf parser reported capture/conversion caveat on 2 sample(s): lost_events=unknown; lost_events_status=aggregate_overflow; lost_samples=5; aux_bytes=4096",
				},
			}},
		},
	}

	body := renderStepBody(step, stepOutcome{result: res})
	report := strings.Join(body.lines, "\n")
	if got := strings.Count(report, "key_first.counter_quality"); got != 1 {
		t.Fatalf("counter quality render count=%d:\n%s", got, report)
	}
	if strings.Contains(report, "paired_count=") || strings.Contains(report, "unpaired_done_count=") {
		t.Fatalf("generic detail repeated key-first pairing fields:\n%s", report)
	}
	if got := strings.Count(report, "cpu_duplicate_conflict"); got != 1 || !strings.Contains(report, "input_integrity_issues=1") {
		t.Fatalf("perf input integrity was hidden or repeated: count=%d\n%s", got, report)
	}
	keyFirstQuality := 0
	engineQuality := 0
	for _, line := range body.lines {
		if strings.Contains(line, "key_first.perf_quality window_stats.perf_samples:") && strings.Contains(line, "aggregate_overflow") {
			keyFirstQuality++
		}
		if strings.Contains(line, "engine_caveat source=window_stats.perf_samples.quality") && strings.Contains(line, "aggregate_overflow") {
			engineQuality++
		}
	}
	if keyFirstQuality != 1 || engineQuality != 1 || !strings.Contains(report, "parser_caveats=1") ||
		!strings.Contains(report, "lost_samples=5") || !strings.Contains(report, "aux_bytes=4096") {
		t.Fatalf("raw parser typed row or model-facing caveat was hidden/repeated: key_first=%d engine=%d\n%s", keyFirstQuality, engineQuality, report)
	}
}

func TestNonEventPrioritySchemaPins(t *testing.T) {
	types := make([]reflectTypeName, 0, len(nonEventPrioritySchemaPins))
	for typ := range nonEventPrioritySchemaPins {
		types = append(types, reflectTypeName{name: typ.PkgPath() + "." + typ.Name(), typ: typ})
	}
	sort.Slice(types, func(i, j int) bool { return types[i].name < types[j].name })
	for _, item := range types {
		got, schema := detailSchemaFingerprint(item.typ)
		if item.typ == reflect.TypeOf(tracequery.Result{}) {
			previous := resultSchemaBeforeResourceStack(t, schema)
			sum := sha256.Sum256([]byte(previous))
			got = hex.EncodeToString(sum[:])
		}
		// Result already reverses the workbench fields via its packet DNS witness.
		switch item.typ {
		case reflect.TypeOf(tracequery.WindowStats{}), reflect.TypeOf(tracequery.ChainResult{}), reflect.TypeOf(tracequery.WakeupEdgeCensusPair{}):
			previous := schemaBeforeWorkbenchFrames(t, item.typ, schema)
			sum := sha256.Sum256([]byte(previous))
			got = hex.EncodeToString(sum[:])
		}
		if item.typ == reflect.TypeOf(tracequery.PerfQualitySummary{}) {
			previous := perfQualitySchemaBeforeFrameStatuses(t, schema)
			sum := sha256.Sum256([]byte(previous))
			got = hex.EncodeToString(sum[:])
		}
		if item.typ == reflect.TypeOf(tracequery.RootCauseRankItem{}) {
			// HMC377: the later reviewed own-work fields are stripped first.
			previous := rankItemSchemaBeforeOwnWorkPricing(t, item.typ, schema)
			sum := sha256.Sum256([]byte(previous))
			got = hex.EncodeToString(sum[:])
		}
		want := nonEventPrioritySchemaPins[item.typ]
		if got != want {
			t.Errorf("%s schema drift: got=%s want=%s\ncurrent_schema=%s", item.name, got, want, schema)
		}
	}
}

func TestProcessProfileResultSchemaAddsOnlyOptionalProfile(t *testing.T) {
	_, schema := detailSchemaFingerprint(reflect.TypeOf(tracequery.Result{}))
	schema = resultSchemaBeforeResourceStack(t, schema)
	schema = resultSchemaBeforeCPUStateFrequency(t, schema)
	const added = "ProcessProfile|*tracequery.ProcessProfile|process_profile,omitempty"
	var previous []string
	count := 0
	for _, field := range strings.Split(schema, ";") {
		if field == added {
			count++
			continue
		}
		previous = append(previous, field)
	}
	sum := sha256.Sum256([]byte(strings.Join(previous, ";")))
	if count != 1 || hex.EncodeToString(sum[:]) != "7ac039b25fffee37930ecb705d752687c43de96f9c4b9bf56a65d6e26736ad19" {
		t.Fatal("profile addition changed an unrelated result field")
	}
}

// Keep the earlier source-inventory evolution witness unchanged: first remove
// only this separately pinned later addition, never another field or JSON tag.
func nonEventSchemaBeforeIOValueCaliber(t *testing.T, typ reflect.Type, schema string) string {
	t.Helper()
	if typ != reflect.TypeOf(tracequery.RootCauseRankItem{}) {
		return schema
	}
	// HMC377: the later reviewed own-work fields are stripped first.
	schema = rankItemSchemaBeforeOwnWorkPricing(t, typ, schema)
	const added = "IOValueCaliber|string|io_value_caliber,omitempty"
	var previous []string
	addedCount := 0
	for _, field := range strings.Split(schema, ";") {
		if field == added {
			addedCount++
			continue
		}
		previous = append(previous, field)
	}
	if addedCount != 1 {
		t.Fatalf("expected exactly one IO value-caliber field, got %d", addedCount)
	}
	return strings.Join(previous, ";")
}

func TestNonEventRootCauseSchemaAddsOnlyIOValueCaliber(t *testing.T) {
	typ := reflect.TypeOf(tracequery.RootCauseRankItem{})
	_, full := detailSchemaFingerprint(typ)
	// HMC377: the later reviewed own-work fields are stripped first.
	schema := rankItemSchemaBeforeOwnWorkPricing(t, typ, full)
	currentSum := sha256.Sum256([]byte(schema))
	current := hex.EncodeToString(currentSum[:])
	const want = "bad0b686f07912dee16bb40b67241e6812a67264c71517295bad537f9d72196f"
	if current != want {
		t.Fatalf("IO value-caliber schema drift: got=%s want=%s\ncurrent_schema=%s", current, want, schema)
	}
	previous := nonEventSchemaBeforeIOValueCaliber(t, typ, full)
	sum := sha256.Sum256([]byte(previous))
	const beforeIOCaliber = "2427fa750275e117d254e44e6c2a366ec690905148a2d7228b4d851e9a075c9e"
	if got := hex.EncodeToString(sum[:]); got != beforeIOCaliber {
		t.Fatalf("non-IO-caliber schema also changed: got=%s want=%s", got, beforeIOCaliber)
	}
	if policySkipsDetailField(&nonEventDetailPolicy, typ, "IOValueCaliber") {
		t.Fatal("IO value caliber cannot silently enter the detail skip policy")
	}
}

// B1638b2b evolution witness: removing ONLY the new optional source inventory
// must reproduce each complete pre-change schema fingerprint. This does not
// re-pin unrelated Result/bundle schemas or erase any earlier field checks.
// The later IO-value-caliber addition is independently validated above.
func TestB1638B2BNonEventSchemaAddsOnlyMeasurementSources(t *testing.T) {
	const added = "MeasurementSources|*types.TraceSchedulerMeasurementSources|measurement_sources,omitempty"
	for _, tc := range []struct {
		typ      reflect.Type
		previous string
	}{
		{reflect.TypeOf(tracequery.RootCauseRankItem{}), "3bd7bacec7fe6ec7c920d37502e26ac00bedcca29b2924791cfe57381095e1ca"},
		{reflect.TypeOf(tracequery.WakeupCausalImpact{}), "80099ccf4d9991e13197eef080b29209bd485c61ea92ceaef50d9fe115b0814c"},
		{reflect.TypeOf(tracequery.WakeupCausalAggregate{}), "8a216d586b360dd4661e85e12f6de1f68c5959b432c7af1fa1c08eadda1105df"},
	} {
		t.Run(tc.typ.Name(), func(t *testing.T) {
			current, schema := detailSchemaFingerprint(tc.typ)
			schema = nonEventSchemaBeforeIOValueCaliber(t, tc.typ, schema)
			var previous []string
			addedCount := 0
			for _, field := range strings.Split(schema, ";") {
				if field == added {
					addedCount++
					continue
				}
				previous = append(previous, field)
			}
			if addedCount != 1 {
				t.Fatalf("expected exactly one typed source-pointer addition, got %d", addedCount)
			}
			sum := sha256.Sum256([]byte(strings.Join(previous, ";")))
			if got := hex.EncodeToString(sum[:]); got != tc.previous {
				t.Fatalf("non-source schema also changed: got=%s want=%s", got, tc.previous)
			}
			if policySkipsDetailField(&nonEventDetailPolicy, tc.typ, "MeasurementSources") {
				t.Fatal("new source inventory cannot silently enter the detail skip policy")
			}
			t.Logf("only-added=%s current=%s previous=%s preserved_fields=%d", added, current, tc.previous, len(previous))
		})
	}
}

func TestRenderEventSearchCoverageIsKeyFirstAndFixedPoint(t *testing.T) {
	step := &Step{View: "event_search", effMaxLines: 4}
	res := &tracequery.Result{
		View:      "event_search",
		TimeStart: 6793224.900123,
		TimeEnd:   6793225.100000,
		EventSearchCoverage: &tracequery.EventSearchCoverage{
			ScopeKind: tracequery.EventSearchScopeSelectedWindow, ScopeTimeStart: 6793222.031,
			ScopeTimeEnd: 6793225.37, ScopeTimestampRows: 3, ScopeComplete: true,
			MatchedTimeStart: 6793224.900123, MatchedTimeEnd: 6793225.1,
			MatchedTotal: 2, Emitted: 2, EnumerationComplete: true,
		},
		Events: []tracequery.EventView{{Event: tracequery.Event{Line: 2, Ts: 6793224.900123, Type: tracequery.EventSchedSwitch}}},
	}
	body := renderStepBody(step, stepOutcome{result: res})
	report := strings.Join(body.lines, "\n")
	for _, want := range []string{
		"coverage={scope=selected_window",
		"observed_ts=6793222.031000..6793225.370000",
		"matched_ts=6793224.900123..6793225.100000",
		"matched_total=2 engine_emitted=2 enumeration_complete=true",
	} {
		if !strings.Contains(report, want) {
			t.Fatalf("event-search coverage missing %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "e+06") || strings.Contains(report, "e+0") || strings.Contains(report, "明细 event_search_coverage") {
		t.Fatalf("coverage leaked scientific notation or duplicate detail:\n%s", report)
	}
}

type reflectTypeName struct {
	name string
	typ  reflect.Type
}
