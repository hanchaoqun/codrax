package tool

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

func collectWorkbenchPairedDifferences(ctx context.Context, req *types.WorkbenchFrameRequest, result *types.WorkbenchFrameResult) error {
	if result.Comparison != "attribution_allowed" {
		return nil
	}
	// A complete standard ledger can rule out any positive state before
	// loading the heavier marker, lock, and filesystem witnesses.
	fullyMeasured, needsWitnesses := true, false
	for metric := range workbenchStateNames {
		delta, ok := result.Deltas[metric]
		if !ok || (delta.BaselineStatus != "measured" && delta.BaselineStatus != "measured_zero") {
			fullyMeasured = false
			break
		}
		needsWitnesses = needsWitnesses || delta.DeltaNS > 0 && (metric != "main.runnable" || result.PairedPriority == nil)
	}
	if fullyMeasured && !needsWitnesses {
		return nil
	}
	target := workbenchPairTarget(req)
	var evidence [2]*types.WorkbenchFramePairedEvidence
	for i, side := range []*types.WorkbenchFrameSide{target, req.Baseline} {
		start, end := float64(side.Window.StartNS)/1e9, float64(side.Window.EndNS)/1e9
		p := traceQueryParams{View: "frame_root_cause_bundle", PID: FlexInt(side.Frame.TID),
			TimeStart: traceSecondFromAutoWindow(start), TimeEnd: traceSecondFromAutoWindow(end)}
		opts := traceQueryWindowedIndexOptions(p, start, end)

		idx, err := traceQueryBuildWindowedIndex(ctx, side.Path, p, start, end, opts)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			result.Missing["paired_differences"] = fmt.Sprintf("index_unavailable: %v", err)
			return nil
		}
		threshold := int64(0)
		if i == 0 && req.JankFramePeriodMS > 0 && req.JankFramePeriodMS < float64(math.MaxInt64/1e6) {
			threshold = int64(math.Round(req.JankFramePeriodMS * 1e6))
		}
		evidence[i] = tracequery.MeasureWorkbenchPairedEvidence(ctx, idx, side, threshold)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if evidence[i] == nil {
			result.Missing["paired_differences"] = "scheduler_coverage_incomplete"
			return nil
		}
	}
	result.PairedDifferences = selectWorkbenchPairedDifferences(evidence[0], evidence[1], req.Baseline, result.PairedPriority != nil)
	return nil
}

func selectWorkbenchPairedDifferences(target, baseline *types.WorkbenchFramePairedEvidence, baselineSide *types.WorkbenchFrameSide, prioritySelected bool) []types.WorkbenchFrameDifference {
	// Each state selects one witness. Compare only state lanes that increased
	// and keep their impact bounded to the positive measured state delta.
	states := []struct {
		state      string
		mechanisms []string
	}{
		{"running", []string{"cpu_supply", "function_load"}},
		{"runnable", []string{"cpu_scheduling_delay"}},
		{"sleep", []string{"lock_contention", "sleep_dependency"}},
		{"d", []string{"d_wait"}},
		{"io", []string{"io_blocking"}},
	}
	matches := func(family, mechanism string) bool {
		return family == mechanism || family == "sleep_dependency" && mechanism == "synchronous_wait"
	}
	var out []types.WorkbenchFrameDifference
	for _, choice := range states {
		delta := target.States[choice.state] - baseline.States[choice.state]
		if delta <= 0 || choice.state == "runnable" && prioritySelected {
			continue
		}
		for _, family := range choice.mechanisms {
			var best *types.WorkbenchFrameDifference
			for _, row := range target.Contributions {
				if !matches(family, row.Mechanism) {
					continue
				}
				base := types.WorkbenchFramePairedContribution{
					Identity: row.Identity, Source: baselineSide.Path, Window: baselineSide.Window.WorkbenchFrameRange,
				}
				// CPU supply is the target-only deadline counterfactual. A
				// baseline frequency measurement must not gate its admission.
				if family != "cpu_supply" {
					for _, b := range baseline.Contributions {
						if matches(family, b.Mechanism) && b.Identity == row.Identity {
							if base.TID == 0 {
								base.TID = b.TID
							}
							base.AmountNS += b.AmountNS
							base.Lines = append(base.Lines, b.Lines...)
						}
					}
				}
				increase := row.AmountNS - base.AmountNS
				if increase <= 0 || best != nil && best.ContributionNS >= increase {
					continue
				}
				status, kind := "measured", "measured_delta"
				if base.TID == 0 {
					status = "no_matching_witness"
				}
				if family == "cpu_supply" {
					status, kind = "not_applicable", "counterfactual_estimate"
				}
				mechanism := row.Mechanism
				if mechanism == "d_wait" {
					mechanism = "lock_contention"
				}
				best = &types.WorkbenchFrameDifference{Mechanism: mechanism, State: choice.state,
					Target: row, Baseline: base, BaselineStatus: status, StateDeltaNS: delta,
					ContributionNS: increase, ImpactNS: min(delta, increase), ImpactKind: kind}
			}
			if best != nil {
				out = append(out, *best)
				break
			}
		}
	}
	slices.SortStableFunc(out, func(a, b types.WorkbenchFrameDifference) int {
		return cmp.Compare(b.StateDeltaNS, a.StateDeltaNS)
	})
	return out
}
