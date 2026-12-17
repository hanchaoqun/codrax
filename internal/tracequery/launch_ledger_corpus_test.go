package tracequery

import (
	"bufio"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// HMC-04.3 X2 / X3: the launch ledger built from real captures equals an
// independent census. The census (a separate program that never imports this
// package) reads the raw ftrace text itself and writes one fact line per
// instance, endpoint and relation; the expectations below are copied from
// its output, never from the engine. Capture paths come from environment
// variables only; no capture byte is embedded in the repository.

// launchLedgerCensusFacts renders a ledger in the census fact grammar.
func launchLedgerCensusFacts(l *launchLedger) []string {
	ref := map[string]string{}
	pkgOf := func(inst launchInstance) string { return "launch(" + inst.Package + ")" }
	for _, inst := range l.Instances {
		switch inst.Kind {
		case launchProtocolSystemLaunch:
			ref[inst.ID] = pkgOf(inst)
		case launchProtocolDesktopScene:
			ref[inst.ID] = "desktop(" + inst.Package + ")"
		case launchProtocolNativeAbility:
			ref[inst.ID] = fmt.Sprintf("ability(%d#%d)", inst.Generation.HostTGID, inst.Ordinal)
		case launchProtocolContainerProcess:
			ref[inst.ID] = fmt.Sprintf("process(%d)", inst.Generation.HostTGID)
		case launchProtocolContainerApp:
			ref[inst.ID] = fmt.Sprintf("activity(%d#%d)", inst.Generation.HostTGID, inst.Ordinal)
		case launchProtocolNativeExtension:
			ref[inst.ID] = fmt.Sprintf("extension(%d#%d)", inst.Generation.HostTGID, inst.Ordinal)
		}
	}
	gens := map[launchGenerationKey]launchProcessGeneration{}
	for _, g := range l.Generations {
		gens[g.Key] = g
	}
	line := func(p *launchPoint) int {
		if p == nil {
			return 0
		}
		return p.Line
	}
	completion := func(c string) string {
		switch c {
		case launchCompletionEndOnlyInCapture, launchCompletionBeginBeforeCapture:
			return "end_only"
		}
		return c
	}
	endpoint := func(inst launchInstance, kind string) []string {
		var out []string
		for _, ep := range inst.Endpoints {
			if ep.Kind == kind {
				out = append(out, fmt.Sprintf("endpoint %s %s %s %d", ref[inst.ID], kind, ep.Status, line(ep.At)))
			}
		}
		return out
	}
	// generation: the instance's process generation start, its
	// specialization and the generation's derived intervals (B2/N8).
	generation := func(inst launchInstance) []string {
		g := gens[inst.Generation]
		out := []string{fmt.Sprintf("generation %s start_kind=%s start=%d creator=%d specialization=%d",
			ref[inst.ID], g.StartKind, line(g.Start), g.CreatorTID, line(g.Specialization))}
		for _, d := range g.DerivedIntervals {
			out = append(out, fmt.Sprintf("interval %s %s %s begin=%d end=%d", ref[inst.ID], d.ID, d.Status, line(d.Begin), line(d.End)))
		}
		return out
	}
	derived := func(inst launchInstance) []string {
		var out []string
		for _, d := range inst.DerivedPhases {
			out = append(out, fmt.Sprintf("derived %s %s %s begin=%d end=%d", ref[inst.ID], d.ID, d.Status, line(d.Begin), line(d.End)))
		}
		return out
	}
	var out []string
	for _, inst := range l.Instances {
		a := inst.Anchor
		switch inst.Kind {
		case launchProtocolSystemLaunch:
			out = append(out, fmt.Sprintf("instance container_system_launch host=%d payload=%d name=%q cookie=%q begin=%d end=%d completion=%s",
				inst.Generation.HostTGID, inst.PayloadPID, inst.Name, inst.Cookie, line(a.Begin), line(a.End), completion(a.Completion)))
			rt := inst.ReportedType
			if rt == "" {
				rt = "-"
			}
			out = append(out, fmt.Sprintf("reported_type %s %s", ref[inst.ID], rt))
			out = append(out, fmt.Sprintf("vendor_cold_app_start %s %s", ref[inst.ID], inst.VendorColdAppStart))
			out = append(out, endpoint(inst, launchEndpointSystemLaunchComplete)...)
		case launchProtocolDesktopScene:
			out = append(out, fmt.Sprintf("instance desktop_scene host=%d payload=%d name=%q cookie=%q begin=%d end=%d completion=%s",
				inst.Generation.HostTGID, inst.PayloadPID, inst.Name, inst.Cookie, line(a.Begin), line(a.End), completion(a.Completion)))
		case launchProtocolNativeAbility:
			end := 0
			if a.Completion == launchCompletionClosed {
				end = line(a.End)
			}
			out = append(out, fmt.Sprintf("instance native_ability host=%d ordinal=%d begin=%d end=%d bundle=%s", inst.Generation.HostTGID, inst.Ordinal, line(a.Begin), end, inst.Bundle))
			out = append(out, endpoint(inst, launchEndpointNativeWindowFirstDraw)...)
			out = append(out, endpoint(inst, launchEndpointSystemFirstFrame)...)
			out = append(out, generation(inst)...)
			out = append(out, derived(inst)...)
		case launchProtocolNativeExtension:
			out = append(out, fmt.Sprintf("instance native_extension host=%d ordinal=%d begin=%d", inst.Generation.HostTGID, inst.Ordinal, line(a.Begin)))
			out = append(out, generation(inst)...)
		case launchProtocolContainerProcess:
			out = append(out, fmt.Sprintf("instance container_process host=%d ordinal=%d begin=%d pre_activity_frames=%d", inst.Generation.HostTGID, inst.Ordinal, line(a.Begin), inst.PreActivityFrames))
			out = append(out, generation(inst)...)
		case launchProtocolContainerApp:
			class := inst.Class
			if class == "" {
				class = "-"
			}
			out = append(out, fmt.Sprintf("instance container_activity host=%d ordinal=%d begin=%d class=%s", inst.Generation.HostTGID, inst.Ordinal, line(a.Begin), class))
			out = append(out, endpoint(inst, launchEndpointAppFirstFrame)...)
			out = append(out, endpoint(inst, launchEndpointAppFirstContentDraw)...)
			out = append(out, endpoint(inst, launchEndpointInteractive)...)
		}
	}
	for _, r := range l.Unattributed {
		if r.Token == launchTokRSFirstFrame {
			out = append(out, fmt.Sprintf("unattributed %s %d", r.Token, r.firstPoint().Line))
		}
	}
	for _, r := range l.Relations {
		from, to := ref[r.From], ref[r.To]
		if to == "" {
			to = r.To
		}
		out = append(out, fmt.Sprintf("relation %s %s %s", r.Basis, from, to))
	}
	sort.Strings(out)
	return out
}

func launchCorpusVerifyFile(t *testing.T, path string, size int64, sha string) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	closeErr := f.Close()
	if err != nil || closeErr != nil || n != size || fmt.Sprintf("%x", h.Sum(nil)) != sha {
		t.Fatalf("registered capture mismatch: bytes=%d sha=%x read=%v close=%v", n, h.Sum(nil), err, closeErr)
	}
}

func launchFactsDiff(got, want []string) string {
	g, w := map[string]int{}, map[string]int{}
	for _, s := range got {
		g[s]++
	}
	for _, s := range want {
		w[s]++
	}
	var b strings.Builder
	for _, s := range want {
		if g[s] < w[s] {
			fmt.Fprintf(&b, "  missing: %s\n", s)
			g[s]++
		}
	}
	g = map[string]int{}
	for _, s := range got {
		g[s]++
	}
	for _, s := range got {
		if w[s] < g[s] {
			fmt.Fprintf(&b, "  extra:   %s\n", s)
			w[s]++
		}
	}
	return b.String()
}

// TestHMC043X2LaunchLedgerMatchesIndependentCensus pins two registered
// non-evaluation container cold-start captures (one reported cold, one
// reported warm) to the independent census: every instance key, endpoint
// instant and relation basis.
func TestHMC043X2LaunchLedgerMatchesIndependentCensus(t *testing.T) {
	cases := []struct {
		name string
		env  string
		size int64
		sha  string
		want []string
	}{
		{
			name: "container_cold_reported_cold",
			env:  "CODRAX_HMC043_X2_DOUYIN_LITE_TRACE",
			size: 226926240,
			sha:  "5c53b28063940e8b42b7b98b1ca6d735c41c50a838ab241e850a3a93e7d63da2",
			want: []string{
				`derived ability(11681#1) app_ability_load witnessed begin=113960 end=188619`,
				`derived ability(11681#1) business_init end_not_witnessed begin=188619 end=0`,
				`derived ability(11681#1) page_load not_witnessed begin=0 end=0`,
				`derived ability(11681#1) page_refresh not_witnessed begin=0 end=0`,
				`derived ability(11681#1) process_create witnessed begin=78081 end=113960`,
				`derived ability(9324#1) app_ability_load begin_not_witnessed begin=0 end=73071`,
				`derived ability(9324#1) business_init witnessed begin=73071 end=84924`,
				`derived ability(9324#1) page_load witnessed begin=84924 end=122365`,
				`derived ability(9324#1) page_refresh end_not_witnessed begin=122365 end=0`,
				`derived ability(9324#1) process_create not_witnessed begin=0 end=0`,
				`endpoint ability(11681#1) native_window_first_draw_callback not_witnessed 0`,
				`endpoint ability(11681#1) system_first_frame_report not_witnessed 0`,
				`endpoint ability(9324#1) native_window_first_draw_callback witnessed 120401`,
				`endpoint ability(9324#1) system_first_frame_report witnessed 123671`,
				`endpoint activity(11786#1) app_first_content_draw witnessed 294438`,
				`endpoint activity(11786#1) app_first_frame_callback witnessed 244071`,
				`endpoint activity(11786#1) interactive not_witnessed 0`,
				`endpoint launch(com.ss.android.ugc.aweme.lite) system_reported_launch_complete witnessed 306598`,
				`generation ability(11681#1) start_kind=pool_specialized start=78081 creator=0 specialization=78081`,
				`generation ability(9324#1) start_kind=existed_before_capture start=0 creator=0 specialization=0`,
				`generation extension(11481#1) start_kind=existed_before_capture start=0 creator=0 specialization=0`,
				`generation extension(11681#1) start_kind=pool_specialized start=78081 creator=0 specialization=78081`,
				`generation extension(7039#1) start_kind=existed_before_capture start=0 creator=0 specialization=0`,
				`generation process(11786) start_kind=created_in_capture start=50251 creator=7722 specialization=0`,
				`generation process(12174) start_kind=created_in_capture start=333955 creator=7722 specialization=0`,
				`instance container_activity host=11786 ordinal=1 begin=214695 class=com.ss.android.ugc.aweme.splash.SplashActivity`,
				`instance container_process host=11786 ordinal=1 begin=62066 pre_activity_frames=0`,
				`instance container_process host=12174 ordinal=1 begin=351928 pre_activity_frames=2`,
				`instance container_system_launch host=8826 payload=406 name="launching: com.ss.android.ugc.aweme.lite" cookie="-1271535617" begin=44162 end=306598 completion=closed`,
				`instance desktop_scene host=3750 payload=3750 name="H:LAUNCHER_APP_LAUNCH_FROM_ICON" cookie="0" begin=50637 end=148162 completion=closed`,
				`instance desktop_scene host=3750 payload=3750 name="H:[Window]startSceneFromIcon bundleName:com.ss.android.ugc.aweme.lite" cookie="10378" begin=26052 end=58806 completion=closed`,
				`instance native_ability host=11681 ordinal=1 begin=145295 end=188619 bundle=com.huawei.hmos.location`,
				`instance native_ability host=9324 ordinal=1 begin=67509 end=73071 bundle=com.huawei.shell_assistant`,
				`instance native_extension host=11481 ordinal=1 begin=1103985`,
				`instance native_extension host=11681 ordinal=1 begin=191658`,
				`instance native_extension host=7039 ordinal=1 begin=6794`,
				`interval ability(11681#1) fork_to_specialization begin_not_witnessed begin=0 end=78081`,
				`interval extension(11681#1) fork_to_specialization begin_not_witnessed begin=0 end=78081`,
				`relation exact_package_token desktop(com.ss.android.ugc.aweme.lite) launch(com.ss.android.ugc.aweme.lite)`,
				`relation same_process_generation activity(11786#1) process(11786)`,
				`relation self_reported_package launch(com.ss.android.ugc.aweme.lite) process(11786)`,
				`relation time_overlap_only ability(11681#1) launch(com.ss.android.ugc.aweme.lite)`,
				`relation time_overlap_only ability(9324#1) launch(com.ss.android.ugc.aweme.lite)`,
				`reported_type launch(com.ss.android.ugc.aweme.lite) cold`,
				`vendor_cold_app_start launch(com.ss.android.ugc.aweme.lite) open_at_capture_end`,
			},
		},
		{
			name: "container_cold_restart_reported_warm",
			env:  "CODRAX_HMC043_X2_NETEASE_MUSIC_TRACE",
			size: 125840583,
			sha:  "a9276a5f1032ac6cc985c29dc57ad06b511d7f459d39cbec9de4c2ae510d7564",
			want: []string{
				`derived ability(11356#1) app_ability_load witnessed begin=99268 end=156998`,
				`derived ability(11356#1) business_init end_not_witnessed begin=156998 end=0`,
				`derived ability(11356#1) page_load not_witnessed begin=0 end=0`,
				`derived ability(11356#1) page_refresh not_witnessed begin=0 end=0`,
				`derived ability(11356#1) process_create witnessed begin=55263 end=99268`,
				`derived ability(11499#1) app_ability_load witnessed begin=816576 end=822029`,
				`derived ability(11499#1) business_init end_not_witnessed begin=822029 end=0`,
				`derived ability(11499#1) page_load not_witnessed begin=0 end=0`,
				`derived ability(11499#1) page_refresh not_witnessed begin=0 end=0`,
				`derived ability(11499#1) process_create witnessed begin=815334 end=816576`,
				`derived ability(8037#1) app_ability_load begin_not_witnessed begin=0 end=46428`,
				`derived ability(8037#1) business_init witnessed begin=46428 end=58203`,
				`derived ability(8037#1) page_load witnessed begin=58203 end=92515`,
				`derived ability(8037#1) page_refresh end_not_witnessed begin=92515 end=0`,
				`derived ability(8037#1) process_create not_witnessed begin=0 end=0`,
				`endpoint ability(11356#1) native_window_first_draw_callback not_witnessed 0`,
				`endpoint ability(11356#1) system_first_frame_report not_witnessed 0`,
				`endpoint ability(11499#1) native_window_first_draw_callback not_witnessed 0`,
				`endpoint ability(11499#1) system_first_frame_report not_witnessed 0`,
				`endpoint ability(8037#1) native_window_first_draw_callback witnessed 90649`,
				`endpoint ability(8037#1) system_first_frame_report witnessed 92761`,
				`endpoint activity(11459#1) app_first_content_draw witnessed 223500`,
				`endpoint activity(11459#1) app_first_frame_callback witnessed 214253`,
				`endpoint activity(11459#1) interactive not_witnessed 0`,
				`endpoint launch(com.netease.cloudmusic) system_reported_launch_complete witnessed 227788`,
				`generation ability(11356#1) start_kind=pool_specialized start=55263 creator=0 specialization=55263`,
				`generation ability(11499#1) start_kind=created_in_capture start=60360 creator=511 specialization=815334`,
				`generation ability(8037#1) start_kind=existed_before_capture start=0 creator=0 specialization=0`,
				`generation extension(11159#1) start_kind=existed_before_capture start=0 creator=0 specialization=0`,
				`generation extension(11356#1) start_kind=pool_specialized start=55263 creator=0 specialization=55263`,
				`generation extension(11499#1) start_kind=created_in_capture start=60360 creator=511 specialization=815334`,
				`generation process(11459) start_kind=created_in_capture start=28340 creator=7164 specialization=0`,
				`generation process(11842) start_kind=created_in_capture start=254553 creator=7164 specialization=0`,
				`generation process(12177) start_kind=created_in_capture start=489632 creator=8371 specialization=0`,
				`instance container_activity host=11459 ordinal=1 begin=195016 class=com.netease.cloudmusic.activity.IconChangeDefaultAlias`,
				`instance container_process host=11459 ordinal=1 begin=39952 pre_activity_frames=1`,
				`instance container_process host=11842 ordinal=1 begin=269587 pre_activity_frames=2`,
				`instance container_process host=12177 ordinal=1 begin=491500 pre_activity_frames=0`,
				`instance container_system_launch host=7657 payload=421 name="launching: com.netease.cloudmusic" cookie="-1597229257" begin=31925 end=227788 completion=closed`,
				`instance desktop_scene host=3681 payload=3681 name="H:LAUNCHER_APP_LAUNCH_FROM_ICON" cookie="0" begin=37577 end=117020 completion=closed`,
				`instance desktop_scene host=3681 payload=3681 name="H:[Window]startSceneFromIcon bundleName:com.netease.cloudmusic" cookie="10360" begin=18198 end=52421 completion=closed`,
				`instance native_ability host=11356 ordinal=1 begin=110831 end=156998 bundle=com.huawei.hmos.location`,
				`instance native_ability host=11499 ordinal=1 begin=820495 end=822029 bundle=com.huawei.hmos.aidataservice`,
				`instance native_ability host=8037 ordinal=1 begin=44105 end=46428 bundle=com.huawei.shell_assistant`,
				`instance native_extension host=11159 ordinal=1 begin=695312`,
				`instance native_extension host=11356 ordinal=1 begin=158603`,
				`instance native_extension host=11499 ordinal=1 begin=822032`,
				`interval ability(11356#1) fork_to_specialization begin_not_witnessed begin=0 end=55263`,
				`interval ability(11499#1) fork_to_specialization witnessed begin=60360 end=815334`,
				`interval extension(11356#1) fork_to_specialization begin_not_witnessed begin=0 end=55263`,
				`interval extension(11499#1) fork_to_specialization witnessed begin=60360 end=815334`,
				`relation exact_package_token desktop(com.netease.cloudmusic) launch(com.netease.cloudmusic)`,
				`relation same_process_generation activity(11459#1) process(11459)`,
				`relation self_reported_package launch(com.netease.cloudmusic) process(11459)`,
				`relation time_overlap_only ability(11356#1) launch(com.netease.cloudmusic)`,
				`relation time_overlap_only ability(8037#1) launch(com.netease.cloudmusic)`,
				`reported_type launch(com.netease.cloudmusic) warm`,
				`vendor_cold_app_start launch(com.netease.cloudmusic) closed`,
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := os.Getenv(c.env)
			if path == "" {
				t.Skipf("set %s to the registered capture", c.env)
			}
			launchCorpusVerifyFile(t, path, c.size, c.sha)
			l, err := buildLaunchLedger(context.Background(), path, TraceFlavorAuto)
			if err != nil {
				t.Fatal(err)
			}
			if !l.Complete || l.TokenTableVersion != launchTokenTableVersion {
				t.Fatalf("ledger complete=%v version=%s caveats=%v", l.Complete, l.TokenTableVersion, l.Caveats)
			}
			want := append([]string(nil), c.want...)
			sort.Strings(want)
			got := launchLedgerCensusFacts(l)
			if d := launchFactsDiff(got, want); d != "" {
				t.Fatalf("ledger differs from the independent census:\n%s", d)
			}
			// The launched container process: created in capture, one
			// namespace pid by the unique leader emission pair.
			for _, g := range l.Generations {
				for _, inst := range l.Instances {
					if inst.Kind == launchProtocolContainerApp && inst.Generation == g.Key {
						if g.StartKind != launchStartCreatedInCapture || g.NamespaceBasis != launchNamespaceUnique || g.NamespacePID <= 0 || g.NamespacePID == g.Key.HostTGID {
							t.Fatalf("launched process generation %+v start=%s ns=%s/%d", g.Key, g.StartKind, g.NamespaceBasis, g.NamespacePID)
						}
					}
				}
			}
		})
	}
}

// TestHMC043X3LaunchLedgerCorpusCensus is the opt-in 75-capture lane: every
// capture's ledger equals its census fact lines, and the corpus totals equal
// the census totals. CODRAX_HMC043_X3_CORPUS_ROOT is the capture root and
// CODRAX_HMC043_X3_CENSUS_FACTS the census fact file ("# <relative path>"
// headers followed by that capture's fact lines).
func TestHMC043X3LaunchLedgerCorpusCensus(t *testing.T) {
	root, factsPath := os.Getenv("CODRAX_HMC043_X3_CORPUS_ROOT"), os.Getenv("CODRAX_HMC043_X3_CENSUS_FACTS")
	if root == "" || factsPath == "" {
		t.Skip("set CODRAX_HMC043_X3_CORPUS_ROOT and CODRAX_HMC043_X3_CENSUS_FACTS for the 75-capture lane")
	}
	f, err := os.Open(factsPath)
	if err != nil {
		t.Fatal(err)
	}
	type capture struct {
		rel   string
		facts []string
	}
	var captures []*capture
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		s := sc.Text()
		if strings.HasPrefix(s, "# ") {
			captures = append(captures, &capture{rel: strings.TrimPrefix(s, "# ")})
			continue
		}
		if s != "" && len(captures) > 0 {
			captures[len(captures)-1].facts = append(captures[len(captures)-1].facts, s)
		}
	}
	f.Close()
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(captures) != 75 {
		t.Fatalf("census captures=%d want 75", len(captures))
	}
	totals := map[string]int{}
	mismatched := 0
	for _, c := range captures {
		l, err := buildLaunchLedger(context.Background(), filepath.Join(root, c.rel), TraceFlavorAuto)
		if err != nil {
			t.Fatalf("%s: %v", c.rel, err)
		}
		want := append([]string(nil), c.facts...)
		sort.Strings(want)
		got := launchLedgerCensusFacts(l)
		if d := launchFactsDiff(got, want); d != "" {
			mismatched++
			t.Errorf("%s differs from the census:\n%s", c.rel, d)
		}
		for _, s := range got {
			fields := strings.Fields(s)
			switch {
			case fields[0] == "instance":
				totals[fields[1]]++
			case fields[0] == "endpoint":
				totals[fields[2]+"/"+fields[3]]++
			case fields[0] == "relation":
				totals["relation/"+fields[1]]++
			case fields[0] == "vendor_cold_app_start":
				totals["vendor_cold_app_start/"+fields[2]]++
			case fields[0] == "reported_type":
				totals["reported_type/"+fields[2]]++
			}
		}
		// The launched app process is the target of the self-reported
		// package relation.
		for _, r := range l.Relations {
			if r.Basis != launchRelationSelfReported {
				continue
			}
			for _, inst := range l.Instances {
				if inst.ID != r.To {
					continue
				}
				totals["launched_process_pre_activity_frames"] += inst.PreActivityFrames
				if inst.PreActivityFrames > 0 {
					totals["launched_process_with_pre_activity_frames"]++
				}
				for _, g := range l.Generations {
					if g.Key == inst.Generation {
						if g.NamespaceBasis == launchNamespaceUnique && g.NamespacePID != g.Key.HostTGID {
							totals["launched_process_namespace_unique"]++
						}
						if g.StartKind == launchStartCreatedInCapture {
							totals["launched_process_created_in_capture"]++
						}
					}
				}
			}
		}
		for _, r := range l.Unattributed {
			if r.Token == launchTokRSFirstFrame {
				totals["render_service_first_frame_reports"]++
			}
		}
		reports := map[int]bool{}
		for _, inst := range l.Instances {
			for _, ep := range inst.Endpoints {
				if ep.Kind == launchEndpointSystemFirstFrame && ep.Witness != nil {
					reports[ep.Witness.firstPoint().Line] = true
				}
			}
		}
		totals["render_service_first_frame_reports"] += len(reports)
		t.Logf("%s instances=%d generations=%d relations=%d", c.rel, len(l.Instances), len(l.Generations), len(l.Relations))
	}
	keys := make([]string, 0, len(totals))
	for k := range totals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t.Logf("total %s = %d", k, totals[k])
	}
	// Corpus totals of the independent census (design §2 / R-391 X3).
	for k, want := range map[string]int{
		"container_system_launch":                   75,
		"relation/self_reported_package":            75,
		"container_activity":                        90,
		"relation/same_process_generation":          90,
		"app_first_content_draw/witnessed":          75,
		"app_first_content_draw/not_witnessed":      15,
		"vendor_cold_app_start/open_at_capture_end": 22,
		"system_reported_launch_complete/witnessed": 75,
		"interactive/witnessed":                     0,
		"relation/exact_package_token":              75,
		"reported_type/cold":                        22,
		"reported_type/warm":                        53,
		"launched_process_pre_activity_frames":      30,
		"launched_process_with_pre_activity_frames": 30,
		"launched_process_namespace_unique":         75,
		"launched_process_created_in_capture":       75,
		"render_service_first_frame_reports":        75,
	} {
		if totals[k] != want {
			t.Errorf("corpus total %s=%d want %d", k, totals[k], want)
		}
	}
	if mismatched > 0 {
		t.Fatalf("%d of %d captures differ from the census", mismatched, len(captures))
	}
}
