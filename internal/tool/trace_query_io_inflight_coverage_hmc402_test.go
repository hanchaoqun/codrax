package tool

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/types"
)

// One fixture, four groups, one block pairing cohort. The public roster
// alone must expose its actual exclusions even if no child is selected.
func TestHMC402PairingCoveragePublic(t *testing.T) {
	body, err := os.ReadFile("../../eval/fixtures/hmosperf_io_inflight/events.systrace")
	if err != nil {
		t.Fatal(err)
	}
	bus, result, _ := ioActivityPublicQuery(t, string(body), map[string]any{"time_start": 1, "time_end": 1.010})
	contract := types.BuildAnswerSemanticViewForBusContext(bus).RuntimeMeasurementContract
	const want = "块层全族配对（部分可用，不限于单设备或窗内发起）：已配对 8，未配对发起 1、完成 0，配对歧义 1 组，抑制配对 2 次，拒收 0 行，来源未明 0。采集完整性未知。"
	var summaries, roster, distribution int
	for _, obs := range result.Observations {
		if obs.Predicate != "io_inflight" && obs.Predicate != types.RuntimeIOInFlightGroupsPredicate {
			continue
		}
		for _, table := range contract.Choices() {
			if table.ObservationID != obs.ID {
				continue
			}
			notes := strings.Join(table.Notes, "\n")
			if strings.Count(notes, "全族配对") != 1 {
				t.Errorf("%s/%s lacks unique block-family exclusions", obs.Predicate, table.View)
			}
			if obs.Predicate == "io_inflight" {
				if !slices.Contains(table.Notes, want) {
					t.Errorf("missing child disclosure: %s", table.View)
				}
				if table.View == types.RuntimeMeasurementSummary {
					summaries++
				}
				continue
			}
			if table.View == types.RuntimeMeasurementDistribution {
				distribution++
				if len(table.Notes) != 9 || !strings.HasSuffix(table.Notes[8], want) {
					t.Errorf("endpoint table needs the same coverage in the existing inference boundary")
				}
				if table.MemberSet != nil || len(table.RowAnnotations()) != 5 || !strings.Contains(table.Notes[len(table.Notes)-1], "不代表设备排队") {
					t.Fatal("coverage displaced row notes, gained membership or displaced inference limits")
				}
			} else if table.View == types.RuntimeMeasurementMembers {
				roster++
				if len(table.Notes) != 4 || !strings.HasSuffix(table.Notes[2], want) {
					t.Errorf("group census needs the same coverage in the existing inference boundary")
				}
				if table.MemberSet == nil || !table.MemberSet.Complete || len(table.RowDetails()) != 4 ||
					!slices.Equal(table.Rows[0][8:], []string{"4", "6", "3"}) {
					t.Fatal("family coverage changed the census, pairs or started populations")
				}
			}
		}
	}
	if summaries != 4 || roster != 1 || distribution != 1 {
		t.Fatalf("missing bound tables: %d %d %d", summaries, roster, distribution)
	}
}

func TestHMC402PairingCoverageScope(t *testing.T) {
	block := tracequery.IOInFlightPairingCoverage{Family: "block", Status: tracequery.IOInFlightCoveragePartial, AcceptedPairCount: 9, UnpairedDoneCount: 2}
	storage := tracequery.IOInFlightPairingCoverage{Family: "storage", Status: tracequery.IOInFlightCoverageUnavailable, RejectedEndpointRows: 3, UnresolvedSources: 1}
	stats := &tracequery.IOInFlightStats{LineStart: 1, GroupCount: 5, OmittedGroups: 2, Coverage: []tracequery.IOInFlightPairingCoverage{block, storage}}
	for _, layer := range []string{"block", "mmc", "scsi"} {
		stats.Groups = append(stats.Groups, tracequery.IOInFlightGroup{SourcePath: "one", Layer: layer, IssueCount: 2})
	}
	ref := types.ObservationSourceRef{Kind: types.ObservationSourceRuntimeArtifact, Path: "one", PayloadRef: "payload", QueryScopeID: "scope"}
	checked := 0
	for _, r := range traceQueryTypedIOInFlightObservations(stats, ref, "scope", "") {
		if r.Predicate != "io_inflight" && r.Predicate != types.RuntimeIOInFlightGroupsPredicate {
			continue
		}
		p, ok := types.DecodeRuntimeMeasurementPublication(r)
		if !ok {
			t.Fatal("missing typed publication")
		}
		notes := strings.Join(p.Tables[0].Notes, "\n")
		all := r.Predicate == types.RuntimeIOInFlightGroupsPredicate
		checked++
		wantNotes := 1
		if all {
			wantNotes = 2
		}
		if strings.Count(notes, "全族配对") != wantNotes || strings.Contains(notes, "已配对 9，未配对发起 0、完成 2") != (all || r.Subject == "block") ||
			strings.Contains(notes, "不可用") != (all || r.Subject != "block") || strings.Contains(notes, "拒收 3 行，来源未明 1") != (all || r.Subject != "block") {
			t.Fatalf("wrong coverage scope for %q: %s", r.Subject, notes)
		}
	}
	if checked != 4 {
		t.Fatal("missing child or roster")
	}
	stats.Groups[1].SourcePath = "two"
	if _, ok := traceQueryIOInFlightGroupRoster(stats, ref, "scope", "", []string{"a", "b", "c"}); ok {
		t.Fatal("mixed sources gained a single-file census from shared coverage")
	}
	stats.Coverage = []tracequery.IOInFlightPairingCoverage{{Family: "block"}}
	if note := ioInFlightCoverageNote(stats, stats.Groups...); !strings.Contains(note, "未知") || strings.Contains(note, "0") {
		t.Fatal("missing status became measured counters", note)
	}
	if note := ioInFlightCoverageNote(stats, stats.Groups[1]); note != "" {
		t.Fatal("missing storage diagnostics borrowed block coverage", note)
	}
	stats.Coverage[0].Status = tracequery.IOInFlightCoverageAvailable
	if note := ioInFlightCoverageNote(stats, stats.Groups...); !strings.Contains(note, "配对歧义 0 组") || !strings.Contains(note, "采集完整性未知") {
		t.Fatal("known zero replaced by missing or capture guarantee", note)
	}
}
