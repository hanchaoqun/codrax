package tool

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracequery"
	"github.com/hanchaoqun/codrax/internal/tracewire"
	"github.com/hanchaoqun/codrax/internal/types"
)

// Exercise a closed DB from a real producer through the public named-path
// entry. Raw source rows (not the normalization output) supply frame identities
// and weights. No external converter, file beside the source, or LLM is used.
func TestRealExistingSamplingDBIndependentFieldBudgets(t *testing.T) {
	path := os.Getenv("CODRAX_TEST_EXISTING_SAMPLING_DB")
	if path == "" {
		t.Skip("set CODRAX_TEST_EXISTING_SAMPLING_DB to the original hiperf_sampling_001/trace.db")
	}
	checkOriginalSidecars := func() {
		t.Helper()
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			if _, e := os.Lstat(path + suffix); !os.IsNotExist(e) {
				t.Fatalf("source has an adjacent sidecar or inspection failed (%s): %v", suffix, e)
			}
		}
	}
	checkOriginalSidecars()
	orig, err := os.ReadFile(path)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(orig)) != "a0afc65c24d2316b202b5c59259bf9f6a96ce5180fbdec33b771d47b449a3ba8" {
		t.Fatalf("unreadable or wrong source: %v", err)
	}
	t.Cleanup(func() {
		checkOriginalSidecars()
		after, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(after, orig) {
			t.Fatalf("original changed: %v", e)
		}
	})
	dir := t.TempDir()
	src := filepath.Join(dir, "sampling.db")
	if err := os.WriteFile(src, orig, 0400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		after, err := os.ReadFile(src)
		files, e := os.ReadDir(dir)
		if err != nil || e != nil || !bytes.Equal(orig, after) || len(files) != 1 || files[0].Name() != "sampling.db" {
			t.Fatalf("input or its neighbor set changed: %v / %v", err, e)
		}
	})
	t.Setenv("CODRAX_TRACE_STREAMER", filepath.Join(dir, "no-converter"))
	u := url.URL{Scheme: "file", Path: src, RawQuery: "mode=ro&immutable=1"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, q := range []string{"PRAGMA query_only=ON", "PRAGMA temp_store=MEMORY"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	bus, _, _ := hmc17NamedPathContext(t)
	t.Run("named-and-withheld-share-one-denominator", func(t *testing.T) {
		const lo, hi = 125380000, 126429000
		var n, total, unavailable, named int64
		if err := db.QueryRow("SELECT count(*),sum(event_count),sum(CASE WHEN id=13970 THEN event_count ELSE 0 END),sum(CASE WHEN id=13985 THEN event_count ELSE 0 END) FROM perf_sample WHERE timestamp_trace>=? AND timestamp_trace<? AND thread_id=40924 AND event_type_id=0", lo, hi).Scan(&n, &total, &unavailable, &named); err != nil || n != 2 || total != 3721634 || unavailable != 1868452 || named != 1853182 {
			t.Fatalf("raw mixed window: %v; n=%d total=%d unavailable=%d named=%d", err, n, total, unavailable, named)
		}
		// The original thread + perf_thread tables also carry this TID.
		// Query its exact selected cohort, not every CPU in the window.
		params := map[string]any{"source": "path", "path": src, "view": "perf_stats", "time_start": float64(lo) / 1e9, "time_end": float64(hi) / 1e9, "pid": 40924}
		p := hmc17NamedPayload(t, hmc17NamedQuery(t, bus, params)).PerfStats
		if p == nil || p.SampleCount != 2 || p.TotalPeriod != total || len(p.TopSymbols) != 1 || p.TopSymbols[0].Symbol != "hmfs_read" || p.TopSymbols[0].Period != named || math.Abs(p.TopSymbols[0].Percent-100*float64(named)/float64(total)) > 1e-8 {
			t.Fatalf("mixed denominator or named symbol wrong: %+v", p)
		}
		t.Logf("mixed SQL records 13970/13985: %d samples, weight %d; only hmfs_read %d (%.9f%%)", n, total, named, p.TopSymbols[0].Percent)
	})
	for _, tc := range []struct {
		name           string
		id, start, end int64
		mode           string
	}{
		{"unaffected-neighbor", 12649, 3043000, 3045000, "short"},
		{"full-stack-no-flat", 12648, 3037000, 3040000, "flat-over"},
		{"withheld-leaf", 13970, 125380000, 125384000, "leaf-over"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var id, chain, wt, n int64
			if err := db.QueryRow("SELECT count(*),max(id),max(callchain_id),sum(event_count) FROM perf_sample WHERE timestamp_trace>=? AND timestamp_trace<?", tc.start, tc.end).Scan(&n, &id, &chain, &wt); err != nil || n != 1 || id != tc.id {
				t.Fatalf("raw window n=%d,id=%d: %v", n, id, err)
			}
			rows, err := db.Query("SELECT c.id,c.depth,c.ip,coalesce(d.data,f.symbol,''),coalesce(f.path,'') FROM perf_callchain c LEFT JOIN data_dict d ON d.id=c.name LEFT JOIN perf_files f ON f.file_id=c.file_id AND f.serial_id=c.symbol_id WHERE c.callchain_id=? ORDER BY c.depth", chain)
			if err != nil {
				t.Fatal(err)
			}
			var frames []tracewire.PerfFrame
			for rows.Next() {
				var rid, depth, ip int64
				var sym, dso string
				if err := rows.Scan(&rid, &depth, &ip, &sym, &dso); err != nil {
					t.Fatal(err)
				}
				ipstr := fmt.Sprintf("0x%x", uint64(ip))
				if sym == "" {
					sym = ipstr
				}
				frames = append(frames, tracewire.PerfFrame{Symbol: sym, DSO: dso, IP: ipstr, SourceDepth: depth, SourceRef: fmt.Sprintf("perf_callchain:%d/callchain:%d", rid, chain)})
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			rows.Close()
			query := func(view, root string, depth int) types.ToolResult {
				params := map[string]any{"source": "path", "path": src, "view": view, "time_start": float64(tc.start) / 1e9, "time_end": float64(tc.end) / 1e9}
				if view == "perf_sampling_tree" {
					params["sampling_depth"] = depth
					params["limit"] = 200
					if root != "" {
						params["sampling_root"] = root
					}
				}
				return hmc17NamedQuery(t, bus, params)
			}
			firstTree := query("perf_sampling_tree", "", 120)
			tree := hmc17NamedPayload(t, firstTree).PerfSamplingTree
			if tree == nil || tree.Status != "available" || tree.SampleCount != 1 || len(tree.Cohorts) != 1 {
				t.Fatalf("tree population: %+v", tree)
			}
			c := tree.Cohorts[0]
			if c.TotalWeight != wt || c.SampleCount != 1 || c.TotalWeight != c.StackWeight+c.UnavailableWeight {
				t.Fatalf("weight=%d tree=%+v", wt, c)
			}
			p := hmc17NamedPayload(t, query("perf_stats", "", 0)).PerfStats
			if p == nil || p.SampleCount != 1 || p.TotalPeriod != wt || len(p.Cohorts) != 1 || p.Cohorts[0].Quality == nil {
				t.Fatalf("stats count/weight: %+v", p)
			}
			if tc.mode == "leaf-over" {
				if len(frames[len(frames)-1].Symbol) <= tracewire.MaxPerfMetadataBytes || c.UnavailableSampleCount != 1 || c.UnavailableWeight != wt || c.UnavailableReasons["frame_budget_or_metadata_unavailable"] != 1 || len(c.Nodes) != 0 || len(p.TopSymbols) != 0 || len(p.Cohorts[0].TopSymbols) != 0 {
					t.Fatalf("unavailable leaf became a named hotspot or stack: tree=%+v symbols=%+v", c, p.TopSymbols)
				}
				marked := false
				for _, v := range p.Cohorts[0].Quality.SymbolizationStatuses {
					if v.Value == string(tracewire.PerfSymbolizationLeafOverBudget) && v.SampleCount == 1 && v.Period == wt {
						marked = true
					}
				}
				if !marked {
					t.Fatal("withheld leaf missing from weighted quality inventory")
				}
				labels := make([]string, 0, len(frames))
				for _, f := range frames {
					labels = append(labels, strings.Join(strings.Fields(strings.ReplaceAll(f.Symbol, "|", "/")), " "))
				}
				display := strings.Join(labels, ";")
				if len(display) != 1372 || len(p.TopCallchains) != 1 || p.TopCallchains[0].Callchain != display || p.TopCallchains[0].CallchainIdentity == nil || p.TopCallchains[0].CallchainIdentity.Form != "opaque_flat_label" || p.TopCallchains[0].CallchainIdentity.Reason != "frame_budget_or_metadata_unavailable" || p.Cohorts[0].Quality.CallchainKnownCount != 0 || p.Cohorts[0].Quality.CallchainUnknownCount != 1 {
					t.Fatal("lost legal opaque display or promoted it to a verified path")
				}
				t.Logf("raw sample %d: count=1 weight=%d unavailable=%d; no named symbol hotspot", id, wt, c.UnavailableWeight)
				return
			}
			if len(p.TopSymbols) != 1 || p.TopSymbols[0].Symbol != frames[len(frames)-1].Symbol || p.TopSymbols[0].Period != wt {
				t.Fatalf("wrong recorded leaf: %+v", p.TopSymbols)
			}
			if p.Cohorts[0].Quality.CallchainKnownCount != 1 || len(p.TopCallchains) != 1 || p.TopCallchains[0].CallchainIdentity == nil || p.TopCallchains[0].CallchainIdentity.Form != "exact_frames" {
				t.Fatal("lost exact callchain identity")
			}
			if tc.mode == "flat-over" && (len(frames) != 83 || p.TopCallchains[0].Callchain != "") {
				t.Fatal("oversized display was published or changed source frame count")
			}
			if tc.mode == "short" && p.TopCallchains[0].Callchain == "" {
				t.Fatal("legal legacy callchain was withheld")
			}
			if c.NodeCount != len(frames) || c.StackWeight != wt || c.StackSampleCount != 1 || c.UnavailableSampleCount != 0 {
				t.Fatalf("incomplete stack: want %d, nodes %d", len(frames), c.NodeCount)
			}
			nodes := map[int64]tracequery.PerfSamplingNode{}
			collect := func(c tracequery.PerfSamplingCohort) {
				for _, node := range c.Nodes {
					if len(node.References) != 1 {
						t.Fatal("expected single original reference")
					}
					nodes[node.References[0].SourceDepth] = node
				}
			}
			// Independently verify the bounded observation and its published
			// root-expansion operation, not only the unsliced native payload.
			display := func(result types.ToolResult) tracequery.PerfSamplingCohort {
				for _, o := range result.Observations {
					if x, ok := DecodeTracePerfSamplingTree(o); ok && len(x.Cohorts) == 1 {
						z := x.Cohorts[0]
						if z.ID != c.ID || z.TotalWeight != wt || z.SampleCount != 1 || z.NodeCount != len(frames) || z.OmittedNodes != z.NodeCount-len(z.Nodes) {
							t.Fatal("display changed population or lost omissions")
						}
						return z
					}
				}
				t.Fatal("missing projected sampling tree")
				return tracequery.PerfSamplingCohort{}
			}
			part := display(firstTree)
			firstShown := len(part.Nodes)
			for {
				prev := len(nodes)
				collect(part)
				if len(nodes) == len(frames) {
					break
				}
				if len(nodes) <= prev || len(part.Nodes) == 0 {
					t.Fatal("display expansion made no progress")
				}
				part = display(query("perf_sampling_tree", part.Nodes[len(part.Nodes)-1].ID, 32))
			}
			pipes := 0
			for i, f := range frames {
				node, ok := nodes[f.SourceDepth]
				if !ok || node.Symbol != f.Symbol || node.DSO != f.DSO || node.IP != f.IP || node.References[0].SourceRef != f.SourceRef || node.InclusiveWeight != wt {
					t.Fatalf("depth %d: exact identity, reference or weight changed", i)
				}
				if i > 0 && node.ParentID != nodes[f.SourceDepth-1].ID {
					t.Fatalf("wrong parent at %d", i)
				}
				if (i == len(frames)-1) != (node.SelfWeight == wt) {
					t.Fatalf("wrong self at %d", i)
				}
				if strings.Contains(f.Symbol, "|") {
					pipes++
				}
			}
			if tc.mode == "flat-over" && pipes != 13 {
				t.Fatalf("expected 13 original pipe-bearing frames; got %d", pipes)
			}
			t.Logf("raw sample %d: count=1 weight=%d verified frames=%d (%d first display); exact pipe symbols=%d", id, wt, len(nodes), firstShown, pipes)
		})
	}
}
