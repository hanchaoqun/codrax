package tool

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanchaoqun/codrax/internal/tracecatalog"
	"github.com/hanchaoqun/codrax/internal/types"
)

func TestHMC422PacketCatalogScope(t *testing.T) {
	path := hmc306PublicPCAP(t)
	for _, tc := range []struct{ view, extra string }{
		{"packet_inventory", `"time_start":0`},
		{"packet_flows", `"limit":65`},
		{"packet_dns", `"line_end":1`},
		{"packet_tcp_handshakes", `"pid":7`},
		{"packet_tcp_overlaps", `"line_start":1`},
		{"packet_tcp_first_byte", `"packet_target_ip":"192.0.2.1"`},
		{"packet_tcp_throughput", `"packet_target_ip":"192.0.2.1"`},
	} {
		t.Run(tc.view, func(t *testing.T) {
			bus, _ := catalogPublicFixture(t)
			bus.RepoRoot = filepath.Dir(path)
			bad := json.RawMessage(`{"view":"` + tc.view + `",` + tc.extra + `}`)
			direct, err := (&TraceQuery{}).Execute(bus, bad)
			if err != nil || direct.Success || direct.Repair == nil || direct.Repair.Code != "packet_inventory_selection_invalid" {
				t.Fatal("expected packet selection repair", err, direct.Summary)
			}
			discover, err := (&TraceCatalog{}).Execute(bus, []byte(`{"queries":[`+string(bad)+`]}`))
			if err != nil || discover.Success || len(bus.Mutable.TraceCatalogs()) != 0 || discover.Summary != direct.Summary {
				t.Errorf("discover did not reject %s like trace_query: success=%t err=%v", bad, discover.Success, err)
			}

			// Seed a historical plan independently of discovery's current validator.
			old, err := tracecatalog.Discover(t.Context(), bus.RepoRoot, tracecatalog.DiscoverOptions{})
			if err != nil || len(old.Snapshot().Artifacts) != 1 {
				t.Fatal("capture not discovered", err)
			}
			object := tracecatalog.Object{Kind: "capture", ID: "all"}
			if tc.view == "packet_tcp_handshakes" {
				object = tracecatalog.Object{Kind: "thread", ID: "7"}
			}
			_, err = old.RegisterPlannedQuery(t.Context(), tracecatalog.Plan{ArtifactID: old.Snapshot().Artifacts[0].ID, Object: object, View: tc.view, Parameters: bad})
			if err != nil {
				t.Fatal(err)
			}
			checkpoint, err := saveTraceCatalog(bus, old)
			if err != nil {
				t.Fatal(err)
			}
			bus.Mutable = types.NewMutableState("resume")
			bus.UserPinnedFiles = []string{checkpoint}
			raw, _ := json.Marshal(map[string]any{"action": "resume", "root": bus.RepoRoot, "snapshot_path": checkpoint})
			resume, err := (&TraceCatalog{}).Execute(bus, raw)
			if err != nil || resume.Success || len(bus.Mutable.TraceCatalogs()) != 0 || !strings.Contains(resume.Summary, direct.Summary) {
				t.Errorf("resume did not reject %s like trace_query: success=%t err=%v", bad, resume.Success, err)
			}
		})
	}
}

func TestHMC422PacketRetention(t *testing.T) {
	bus, _ := catalogPublicFixture(t)
	bus.RepoRoot = filepath.Dir(hmc306PublicPCAP(t))
	out, err := (&TraceCatalog{}).Execute(bus, []byte(`{"queries":[{"view":"packet_inventory","limit":1},{"view":"packet_flows","limit":1},{"view":"packet_dns"},{"view":"packet_tcp_handshakes","limit":64}]}`))
	if err != nil || !out.Success {
		t.Fatal(err, out.Summary)
	}
	next, c, _ := resumePublic246(t, bus, bus.Mutable.TraceCatalogs()[0])
	if len(c.Snapshot().Queries) != 4 {
		t.Fatal("valid unfiltered plans lost")
	}
	for _, q := range c.Snapshot().Queries {
		r, err := (&TraceQuery{}).Execute(next, refPublic246(c, q))
		if err != nil || !r.Success || len(r.Observations) != 1 {
			t.Fatal(q.View, err, r.Summary)
		}
		p, ok := types.DecodeRuntimeMeasurementPublication(r.Observations[0])
		if !ok || len(p.Tables) == 0 {
			t.Fatal("missing publication", q.View)
		}
		s := p.Tables[0]
		for _, term := range []string{"查询保留", "答文", "原始抓包"} {
			if !strings.Contains(r.Summary, term) || !strings.Contains(strings.Join(s.Notes, " "), term) {
				t.Errorf("%s: missing %s boundary in preview or summary", q.View, term)
			}
		}
		switch q.View {
		case "packet_flows":
			if len(s.Columns) < 6 || len(s.Rows) != 1 || len(s.Rows[0]) < 6 || len(p.Tables) < 2 || strings.Join(s.Columns[4:6], "|") != "查询保留组合数|查询省略组合数" || strings.Join(s.Rows[0][3:6], "|") != "2|1|1" || len(p.Tables[1].Rows) != 2 {
				t.Errorf("group count confused with directional rows: %v", s.Columns)
			}
		case "packet_tcp_handshakes":
			if len(s.Columns) != 4 || strings.Join(s.Columns[2:], "|") != "查询保留握手数|查询省略握手数" || !strings.Contains(r.Summary, "客户端") || !strings.Contains(r.Summary, "链路") {
				t.Errorf("handshake retention or capture-time scope missing: %v", s.Columns)
			}
		}
	}
}
