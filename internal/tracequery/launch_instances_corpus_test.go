package tracequery

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// HMC-04.3 slice 5 X3 through the public entry: the launch_instances view on
// the 75-capture corpus reproduces the independent census facts. The view is
// read only through StreamLaunchInstances: one whole-capture query gives the
// per-process roster, then one query per process lists its instances; the
// union of what the public view shows is compared with the census, so a
// capped, dropped or re-labelled public fact fails here.

func launchPublicCensusFacts(views []LaunchInstancesResult) []string {
	instances := map[string]LaunchInstanceView{}
	gens := map[string]LaunchGenerationView{}
	relations := map[string]LaunchRelationView{}
	unattributed := map[string]LaunchRecordView{}
	var order []string
	for _, p := range views {
		for _, inst := range p.Instances {
			if _, ok := instances[inst.ID]; !ok {
				order = append(order, inst.ID)
			}
			instances[inst.ID] = inst
		}
		for _, g := range p.Generations {
			gens[fmt.Sprintf("%d/%d", g.HostPID, g.ProcessGeneration)] = g
		}
		for _, r := range p.Relations {
			relations[r.Relation+"\x00"+r.From+"\x00"+r.To] = r
		}
		for _, r := range p.Unattributed {
			unattributed[fmt.Sprintf("%s/%d", r.Record, launchPublicFirstLine(r))] = r
		}
	}
	ref := map[string]string{}
	for _, inst := range instances {
		switch inst.Kind {
		case string(launchProtocolSystemLaunch):
			ref[inst.ID] = "launch(" + inst.Package + ")"
		case string(launchProtocolDesktopScene):
			ref[inst.ID] = "desktop(" + inst.Package + ")"
		case string(launchProtocolNativeAbility):
			ref[inst.ID] = fmt.Sprintf("ability(%d#%d)", inst.HostPID, inst.Ordinal)
		case string(launchProtocolContainerProcess):
			ref[inst.ID] = fmt.Sprintf("process(%d)", inst.HostPID)
		case string(launchProtocolContainerApp):
			ref[inst.ID] = fmt.Sprintf("activity(%d#%d)", inst.HostPID, inst.Ordinal)
		case string(launchProtocolNativeExtension):
			ref[inst.ID] = fmt.Sprintf("extension(%d#%d)", inst.HostPID, inst.Ordinal)
		}
	}
	line := func(p *LaunchPointView) int {
		if p == nil {
			return 0
		}
		return p.Line
	}
	completion := func(c string) string {
		switch c {
		case launchCompletionEndOnlyInCapture, launchCompletionBeginBeforeCapture:
			return "end_only"
		case "open":
			return launchCompletionOpenAtCaptureEnd
		}
		return c
	}
	endpoint := func(inst LaunchInstanceView, kind string) []string {
		var out []string
		for _, ep := range inst.Endpoints {
			if ep.Kind == kind {
				out = append(out, fmt.Sprintf("endpoint %s %s %s %d", ref[inst.ID], kind, ep.Status, line(ep.At)))
			}
		}
		return out
	}
	generation := func(inst LaunchInstanceView) []string {
		g := gens[fmt.Sprintf("%d/%d", inst.HostPID, inst.ProcessGeneration)]
		out := []string{fmt.Sprintf("generation %s start_kind=%s start=%d creator=%d specialization=%d", ref[inst.ID], g.StartKind, line(g.Start), g.CreatorTID, line(g.Specialization))}
		for _, d := range g.Intervals {
			out = append(out, fmt.Sprintf("interval %s %s %s begin=%d end=%d", ref[inst.ID], d.Phase, d.Status, line(d.Begin), line(d.End)))
		}
		return out
	}
	derived := func(inst LaunchInstanceView) []string {
		var out []string
		for _, d := range inst.DerivedPhases {
			out = append(out, fmt.Sprintf("derived %s %s %s begin=%d end=%d", ref[inst.ID], d.Phase, d.Status, line(d.Begin), line(d.End)))
		}
		return out
	}
	var out []string
	for _, id := range order {
		inst := instances[id]
		a := inst.Anchor
		switch inst.Kind {
		case string(launchProtocolSystemLaunch):
			out = append(out, fmt.Sprintf("instance container_system_launch host=%d payload=%d name=%q cookie=%q begin=%d end=%d completion=%s",
				inst.HostPID, inst.PayloadPID, inst.Name, inst.Cookie, line(a.Begin), line(a.End), completion(a.Completion)))
			rt := inst.ReportedType
			if rt == "" {
				rt = "-"
			}
			// The census grammar states the vendor record by the ledger's
			// completion; the view publishes "open" for open_at_capture_end.
			vendor := inst.VendorColdAppStart
			if vendor == "open" {
				vendor = launchCompletionOpenAtCaptureEnd
			}
			out = append(out, fmt.Sprintf("reported_type %s %s", ref[inst.ID], rt), fmt.Sprintf("vendor_cold_app_start %s %s", ref[inst.ID], vendor))
			out = append(out, endpoint(inst, launchEndpointSystemLaunchComplete)...)
		case string(launchProtocolDesktopScene):
			out = append(out, fmt.Sprintf("instance desktop_scene host=%d payload=%d name=%q cookie=%q begin=%d end=%d completion=%s",
				inst.HostPID, inst.PayloadPID, inst.Name, inst.Cookie, line(a.Begin), line(a.End), completion(a.Completion)))
		case string(launchProtocolNativeAbility):
			end := 0
			if a.Completion == launchCompletionClosed {
				end = line(a.End)
			}
			out = append(out, fmt.Sprintf("instance native_ability host=%d ordinal=%d begin=%d end=%d bundle=%s", inst.HostPID, inst.Ordinal, line(a.Begin), end, inst.Bundle))
			out = append(out, endpoint(inst, launchEndpointNativeWindowFirstDraw)...)
			out = append(out, endpoint(inst, launchEndpointSystemFirstFrame)...)
			out = append(out, generation(inst)...)
			out = append(out, derived(inst)...)
		case string(launchProtocolNativeExtension):
			out = append(out, fmt.Sprintf("instance native_extension host=%d ordinal=%d begin=%d", inst.HostPID, inst.Ordinal, line(a.Begin)))
			out = append(out, generation(inst)...)
		case string(launchProtocolContainerProcess):
			out = append(out, fmt.Sprintf("instance container_process host=%d ordinal=%d begin=%d pre_activity_frames=%d", inst.HostPID, inst.Ordinal, line(a.Begin), inst.PreActivityFrameCallbacks))
			out = append(out, generation(inst)...)
		case string(launchProtocolContainerApp):
			class := inst.Class
			if class == "" {
				class = "-"
			}
			out = append(out, fmt.Sprintf("instance container_activity host=%d ordinal=%d begin=%d class=%s", inst.HostPID, inst.Ordinal, line(a.Begin), class))
			out = append(out, endpoint(inst, launchEndpointAppFirstFrame)...)
			out = append(out, endpoint(inst, launchEndpointAppFirstContentDraw)...)
			out = append(out, endpoint(inst, launchEndpointInteractive)...)
		}
	}
	rsText := ""
	for _, tok := range launchTokenTableV1 {
		if tok.ID == launchTokRSFirstFrame {
			rsText = tok.Text
		}
	}
	for _, r := range unattributed {
		if r.Record == rsText {
			out = append(out, fmt.Sprintf("unattributed %s %d", launchTokRSFirstFrame, launchPublicFirstLine(r)))
		}
	}
	for _, r := range relations {
		from, to := ref[r.From], ref[r.To]
		if to == "" {
			to = r.To
		}
		out = append(out, fmt.Sprintf("relation %s %s %s", r.Relation, from, to))
	}
	sort.Strings(out)
	return out
}

func launchPublicFirstLine(r LaunchRecordView) int {
	if r.Begin != nil {
		return r.Begin.Line
	}
	if r.End != nil {
		return r.End.Line
	}
	return 0
}

func TestHMC043X3LaunchInstancesViewCorpusCensus(t *testing.T) {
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
	ctx := context.Background()
	totalFacts, queries := 0, 0
	for _, c := range captures {
		path := filepath.Join(root, c.rel)
		whole, err := StreamLaunchInstances(ctx, path, Query{View: ViewLaunchInstances})
		if err != nil || whole.LaunchInstances == nil {
			t.Fatalf("%s: %v", c.rel, err)
		}
		roster := *whole.LaunchInstances
		if roster.Counts.OmittedHosts != 0 || roster.Counts.WindowInstances != roster.Counts.CaptureInstances {
			t.Fatalf("%s: whole-capture roster incomplete %+v", c.rel, roster.Counts)
		}
		views := []LaunchInstancesResult{roster}
		queries++
		for _, h := range roster.Hosts {
			r, err := StreamLaunchInstances(ctx, path, Query{View: ViewLaunchInstances, PID: h.HostPID})
			if err != nil || r.LaunchInstances == nil {
				t.Fatalf("%s pid=%d: %v", c.rel, h.HostPID, err)
			}
			p := *r.LaunchInstances
			own := 0
			for _, inst := range p.Instances {
				if inst.ListedBy == "target_process" {
					own++
				}
			}
			if own != h.Instances || p.Counts.OmittedInstances != 0 || p.Counts.OmittedRelations != 0 || p.Counts.OmittedUnattributed != 0 {
				t.Fatalf("%s pid=%d: own=%d roster=%d counts %+v", c.rel, h.HostPID, own, h.Instances, p.Counts)
			}
			for _, inst := range p.Instances {
				if inst.OmittedEndpoints != 0 {
					t.Fatalf("%s pid=%d: %s omitted endpoints", c.rel, h.HostPID, inst.ID)
				}
			}
			views = append(views, p)
			queries++
		}
		for _, p := range views {
			if problems := launchPublicWordProblems(p); len(problems) > 0 {
				t.Errorf("%s pid=%d: published words outside the vocabulary or internal names: %v", c.rel, p.TargetPID, problems)
			}
		}
		want := append([]string(nil), c.facts...)
		sort.Strings(want)
		got := launchPublicCensusFacts(views)
		if d := launchFactsDiff(got, want); d != "" {
			t.Errorf("%s: public view differs from the census:\n%s", c.rel, d)
		}
		totalFacts += len(got)
	}
	t.Logf("captures=%d public queries=%d facts=%d", len(captures), queries, totalFacts)
}
